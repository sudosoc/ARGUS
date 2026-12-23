// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/geo"
	"github.com/sudosoc/argus/internal/models"
)

const maxGeocodes = 60

type rawGeo struct {
	label   string
	kind    string
	sources []string
	weight  float64
	place   *geo.Place // set when coordinates are already known
}

// locationStage gathers every location clue in the report (the best-matching
// person's profile locations, IP geolocation, phone region, company
// addresses, EXIF GPS in published pictures, activity hours), geocodes them,
// clusters those that agree, scores each cluster and reports the best-supported
// place together with any conflict. It never searches for street addresses.
func (e *Engine) locationStage(ctx context.Context, rep *models.Report) {
	var raws []rawGeo
	add := func(r rawGeo) {
		for i := range raws {
			if strings.EqualFold(raws[i].label, r.label) && raws[i].kind == r.kind {
				for _, s := range r.sources {
					raws[i].sources = addUnique(raws[i].sources, s)
				}
				return
			}
		}
		raws = append(raws, r)
	}

	var notes []string
	// platforms whose account belongs to the best-matching person: only their
	// activity may inform the timezone (a handle can be someone else's elsewhere)
	owned := map[string]bool{}
	haveID := false
	// 1) the best-matching person's own locations
	for _, id := range rep.Identities {
		if id.Weak {
			continue
		}
		haveID = true
		for _, r := range id.Records {
			owned[strings.ToLower(r.Platform)] = true
		}
		for _, f := range id.Locations {
			w := geo.Weight("self-declared")
			if f.Confirmed {
				w = 0.88
			} else if !f.Self {
				w = 0.5 // stated by a third-party record only (may be a birthplace or an old address)
			}
			add(rawGeo{label: f.Value, kind: "self-declared", sources: f.Sources, weight: w})
		}
		// places mentioned in the bio ("based in Lyon"): weaker than a location field
		for _, p := range geo.PlacesInText(id.Bio) {
			add(rawGeo{label: p, kind: "self-declared", sources: []string{"bio text"}, weight: 0.45})
		}
		for _, r := range bioPlaces(rep, id) {
			add(r)
		}
		if !id.Primary {
			notes = append(notes, "No single person is a confirmed match; locations are those of the best candidate ("+id.Label+").")
		}
		break
	}

	// 2) technical and registry signals tied to the inputs
	var hours [24]int
	var grid [7][24]int
	var tzSources []string
	events := 0
	var firstEv, lastEv time.Time // the span the activity samples cover, across the sources
	activeDays := 0               // distinct active days (the largest of the sources: the same days cannot be told apart across them)
	for _, f := range rep.Hits() {
		d := f.Details
		switch {
		case f.Module == "ip" && f.Category == "geo":
			if d["cdn"] != "" || d["hosting"] != "" || f.Via != "" {
				continue // a CDN edge, a data centre, or the server of a domain that was only found: the place is the provider's, not the person's
			}
			var parts []string
			for _, k := range []string{"city", "region", "country"} {
				if d[k] != "" {
					parts = append(parts, d[k])
				}
			}
			r := rawGeo{label: strings.Join(parts, ", "), kind: "ip", sources: []string{"ip: " + f.Source}, weight: geo.Weight("ip")}
			if ll := strings.Split(d["coordinates"], ","); len(ll) == 2 {
				la, e1 := strconv.ParseFloat(strings.TrimSpace(ll[0]), 64)
				lo, e2 := strconv.ParseFloat(strings.TrimSpace(ll[1]), 64)
				if e1 == nil && e2 == nil {
					r.place = &geo.Place{Lat: la, Lon: lo, City: d["city"], Region: d["region"], Country: d["country"], Precision: "city"}
				}
			}
			if r.label != "" {
				add(r)
			}
		case f.Module == "phone" && f.Category == "phone":
			if a := d["area / location"]; a != "" {
				add(rawGeo{label: a + " (" + d["region (ISO)"] + ")", kind: "phone", sources: []string{"phone number allocation"}, weight: geo.Weight("phone")})
			} else if iso := d["region (ISO)"]; iso != "" {
				add(rawGeo{label: iso, kind: "phone", sources: []string{"phone number allocation"}, weight: 0.2})
			}
		case f.Module == "company":
			for _, en := range f.Entities {
				if en.Type == models.EntLocation && en.Value != "" {
					add(rawGeo{label: en.Value, kind: "organisation", sources: []string{"company registry: " + f.Source}, weight: geo.Weight("organisation")})
				}
			}
		case f.Module == "activity":
			if f.Via != "" {
				continue // a handle that was only discovered, not supplied
			}
			if haveID && !owned[strings.ToLower(d["source"])] {
				continue // account not tied to the matched person
			}
			if hs := strings.Split(d["hours_utc"], ","); len(hs) == 24 {
				for i, h := range hs {
					n, _ := strconv.Atoi(h)
					hours[i] += n
					events += n
				}
				if wk := strings.Split(d["week_utc"], ","); len(wk) == 168 {
					for i, v := range wk {
						n, _ := strconv.Atoi(v)
						grid[i/24][i%24] += n
					}
				}
				tzSources = append(tzSources, d["source"]+" ("+d["handle"]+")")
				if t, err := time.Parse("2006-01-02", d["first event"]); err == nil && (firstEv.IsZero() || t.Before(firstEv)) {
					firstEv = t
				}
				if t, err := time.Parse("2006-01-02", d["last event"]); err == nil && t.After(lastEv) {
					lastEv = t
				}
				if n, err := strconv.Atoi(d["active days"]); err == nil && n > activeDays {
					activeDays = n
				}
			}
		}
	}

	// commit author dates carry the author's local UTC offset: a direct time zone clue for the account's own commits
	var commitD map[string]string
	for _, f := range rep.Hits() {
		d := f.Details
		if f.Module != "devtrace" || d["dominant offset"] == "" || f.Via != "" || (haveID && !owned["github"]) {
			continue
		}
		commitD = d
		break
	}

	// 3) GPS in published pictures. A picture found only by web image search
	// is not evidence about the subject.
	for _, p := range rep.Photos {
		if p.GPS == "" {
			continue
		}
		own := false
		for _, s := range p.Sources {
			if !strings.HasPrefix(s, "images:") {
				own = true
			}
		}
		if own {
			r := rawGeo{label: p.GPS, kind: "exif", sources: append([]string{"EXIF GPS in " + shortURL(p.URL)}, p.Sources...), weight: geo.Weight("exif")}
			if onlyUploads(p.Sources) { // the operator's own file: its coordinates stay on this machine, no place name is looked up
				var la, lo float64
				if _, err := fmt.Sscanf(strings.ReplaceAll(p.GPS, " ", ""), "%f,%f", &la, &lo); err == nil {
					r.place = &geo.Place{Lat: la, Lon: lo, Precision: "exact"}
				}
			}
			add(r)
		}
	}

	if len(raws) == 0 && events == 0 && commitD == nil && strings.TrimSpace(rep.Target.Location) == "" {
		return
	}

	gc := geo.NewGeocoder(e.http)
	var points []models.GeoPoint
	lookups, skippedGeo := 0, 0
	for _, r := range raws {
		p := r.place
		if p == nil {
			if lookups >= maxGeocodes || ctx.Err() != nil {
				skippedGeo++
				continue
			}
			lookups++
			q, ok := gc.Geocode(ctx, r.label)
			if la, lo, isGPS := geo.ParseLatLon(r.label); isGPS {
				// the picture's own coordinates stay: the look-up only names the place, it must not move the point to a city centre
				np := geo.Place{Lat: la, Lon: lo}
				if ok {
					np = *q
					np.Lat, np.Lon = la, lo
				}
				p, ok = &np, true
			} else {
				p = q
			}
			if !ok {
				continue
			}
		}
		pt := models.GeoPoint{Label: r.label, Kind: r.kind, Sources: r.sources, Lat: p.Lat, Lon: p.Lon, Place: p.Display,
			City: p.City, Region: p.Region, Country: p.Country, CountryCode: p.CountryCode, Precision: p.Precision, Weight: r.weight}
		if r.kind == "exif" {
			pt.Precision = "exact"
		}
		// coarse evidence says less: a bare country narrows little
		switch pt.Precision {
		case "country":
			pt.Weight *= 0.6
		case "region":
			pt.Weight *= 0.85
		}
		points = append(points, pt)
	}

	var givenPlace *geo.Place
	if g := strings.TrimSpace(rep.Target.Location); g != "" && ctx.Err() == nil {
		givenPlace, _ = gc.Geocode(ctx, g)
	}
	sum := geo.Analyse(points, rep.Target.Location, givenPlace)
	sum.Notes = notes
	if n := gc.Failed(); n > 0 {
		sum.Notes = append(sum.Notes, fmt.Sprintf("%d place look-up(s) got no answer from the geocoder (refused, rate limited or unreachable), so some place clues are missing.", n))
	}
	if skippedGeo > 0 {
		sum.Notes = append(sum.Notes, fmt.Sprintf("%d place clue(s) were not looked up (the limit is %d lookups per run or the run was stopped), so the places above may be incomplete.", skippedGeo, maxGeocodes))
	}

	// timezone from activity hours, checked against the leading place
	sample := geo.Sample{Events: events, ActiveDays: activeDays}
	if !firstEv.IsZero() && !lastEv.Before(firstEv) {
		sample.SpanDays = int(lastEv.Sub(firstEv).Hours()/24) + 1
	}
	if why := sample.TZReason(); events > 0 && why != "" {
		// A dense week or two is not a daily rhythm: no timezone and no "office hours" claim is made from it.
		sum.TZNote = why
		sum.Notes = append(sum.Notes, "Activity hours were not used: "+why+".")
	} else if rng, ok := geo.InferRange(hours); ok {
		off := rng.Offset
		conf := rng.Confidence * sample.Scale()
		tz := &models.TZEstimate{Offset: off, Label: geo.OffsetLabel(off), Lo: rng.Lo, Hi: rng.Hi, Range: rng.Label(),
			QuietUTC: fmt.Sprintf("%02d:00-%02d:00", rng.QuietFrom, rng.QuietTo), Confidence: math.Round(conf*100) / 100, Events: events,
			ActiveDays: sample.ActiveDays, SpanDays: sample.SpanDays, Hours: hours, Grid: grid, Regions: rng.Regions(), Sources: tzSources}
		sum.TZ = tz
		if !widthOK(rng) {
			tz.Wide, tz.Narrow = true, narrowTZ
			sum.Notes = append(sum.Notes, fmt.Sprintf("The quietest hours are %s UTC. That fits every offset from %s, depending on when the person sleeps; activity hours alone cannot tell them apart, so no single time zone is stated. What would narrow it: %s.", tz.QuietUTC, tz.Range, narrowTZ))
		} else {
			sum.Notes = append(sum.Notes, fmt.Sprintf("The quietest hours are %s UTC. That fits %s depending on when the person sleeps (%s if asleep around 03:30 local); activity hours alone cannot tell them apart.", tz.QuietUTC, tz.Range, tz.Label))
		}
		if len(sum.Clusters) > 0 {
			top := sum.Clusters[0]
			expected := top.Lon / 15
			if rng.Contains(expected) {
				tz.Fit = "consistent with " + top.Label
				sum.Notes = append(sum.Notes, fmt.Sprintf("Activity hours (%s) are consistent with %s.", tz.Range, top.Label))
				// A wide range fits a third of the world: it adds no point to the evidence map, only the note above.
				if !tz.Wide {
					points = append(points, models.GeoPoint{Label: "activity pattern " + tz.Label, Kind: "activity", Sources: tzSources,
						Lat: top.Lat, Lon: top.Lon, Country: top.Country, CountryCode: top.CountryCode, Precision: "country", Weight: geo.Weight("activity") * conf / 0.5})
					g2 := geo.Analyse(points, rep.Target.Location, givenPlace)
					g2.Notes, g2.TZ = sum.Notes, tz
					sum = g2
				}
			} else {
				tz.Fit = "does not fit " + top.Label
				sum.Notes = append(sum.Notes, fmt.Sprintf("Activity hours suggest %s, which does not fit %s; the person may be elsewhere, travelling, or the handles may belong to someone else.", tz.Range, top.Label))
			}
		}
	} else if events > 0 {
		sum.Notes = append(sum.Notes, fmt.Sprintf("%d public events were seen but their hours show no clear quiet period, so no timezone was inferred.", events))
	}
	if commitD != nil {
		if commitTZ := commitClock(commitD, sum.TZ); commitTZ != nil {
			if sum.TZ == nil { // no activity range to compare with: the place evidence is the only check
				switch {
				case len(sum.Clusters) > 0 && commitTZ.Point && clockGap(commitTZ.Offset, sum.Clusters[0].Lon/15) <= 3:
					commitTZ.Fit = "consistent with " + sum.Clusters[0].Label
				case len(sum.Clusters) > 0 && commitTZ.Point:
					commitTZ.Fit = "does not match " + sum.Clusters[0].Label
					commitTZ.Confidence = math.Min(commitTZ.Confidence, 0.15)
				}
			}
			commitTZ.Confidence = math.Round(commitTZ.Confidence*100) / 100
			sum.CommitTZ = commitTZ
			if commitTZ.Point {
				sum.Notes = append(sum.Notes, fmt.Sprintf("Commit author dates record %s (%d commits, %.0f%% of them, %d distinct offset(s), confidence %.0f%%). That is the clock setting of the author's machine on those days: a time zone clue, not an address.", commitTZ.Label, commitTZ.Commits, commitTZ.Share*100, commitTZ.Distinct, commitTZ.Confidence*100))
			}
			if commitTZ.Conflict != "" {
				sum.Notes = append(sum.Notes, commitTZ.Conflict)
			}
		}
	}
	if len(sum.Points) == 0 && sum.TZ == nil && sum.TZNote == "" && sum.CommitTZ == nil {
		return
	}
	rep.Geo = sum

	d := map[string]string{"evidence points": fmt.Sprint(len(sum.Points))}
	if sum.Consensus != "" {
		d["most likely location"] = sum.Consensus
	}
	if sum.Conflict != "" {
		d["conflict"] = sum.Conflict
	}
	if sum.TZ != nil {
		if sum.TZ.Wide {
			// the range is too wide to name one offset: the finding carries the range, never its midpoint
			d["timezone range"] = sum.TZ.Range
			d["timezone note"] = "activity hours fit every offset in the range; no single time zone is stated. What would narrow it: " + sum.TZ.Narrow
		} else {
			d["timezone"] = sum.TZ.Label
		}
	}
	if sum.GivenFit != "" && sum.GivenFit != "unknown" {
		d["vs the location you gave"] = sum.GivenFit
	}
	f := models.Finding{Module: "geo", Source: "Location analysis", Category: "location", Status: models.StatusFound, Details: d, Timestamp: time.Now().UTC()}
	if len(sum.Clusters) > 0 {
		f.Confidence = sum.Clusters[0].Score
		f.Entities = []models.Entity{{Type: models.EntLocation, Value: sum.Clusters[0].Label}}
	} else {
		f.Confidence = 0.3
	}
	rep.Findings = append(rep.Findings, f)
	if e.OnFinding != nil {
		e.OnFinding(f)
	}
}

func addUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func shortURL(u string) string {
	if len(u) > 70 {
		return u[:70] + "…"
	}
	return u
}

// parseOffset reads "UTC+02:00" or "UTC-03:30" as hours.
func parseOffset(s string) (float64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "UTC")
	if len(s) != 6 || (s[0] != '+' && s[0] != '-') || s[3] != ':' {
		return 0, false
	}
	h, e1 := strconv.Atoi(s[1:3])
	m, e2 := strconv.Atoi(s[4:6])
	if e1 != nil || e2 != nil || h > 14 || m > 59 {
		return 0, false
	}
	v := float64(h) + float64(m)/60
	if s[0] == '-' {
		v = -v
	}
	return v, true
}

// bioPlaces names the places stated in the bio of every account of one person: "based in Lyon" on a Telegram or GitHub bio counts like the merged bio.
func bioPlaces(rep *models.Report, id models.Identity) []rawGeo {
	own := map[string]bool{}
	for _, r := range id.Records {
		own[r.Source] = true
	}
	var out []rawGeo
	for _, f := range rep.Findings {
		if f.Record == nil || f.Record.Bio == "" || !own[f.Module+": "+f.Source] {
			continue
		}
		for _, p := range geo.PlacesInText(f.Record.Bio) {
			out = append(out, rawGeo{label: p, kind: "self-declared", sources: []string{"bio on " + f.Record.Platform}, weight: 0.45})
		}
	}
	return out
}

// onlyUploads reports whether every source of a picture is a file the operator supplied.
func onlyUploads(sources []string) bool {
	if len(sources) == 0 {
		return false
	}
	for _, s := range sources {
		if !strings.HasPrefix(s, "uploads") && !strings.HasPrefix(s, "upload") {
			return false
		}
	}
	return true
}

// clockGap is the distance in hours between two UTC offsets, around the date line (UTC+13 and UTC-11 are one hour apart);
// summer time moves a place two or three hours from longitude/15, so three hours is the tolerance.
func clockGap(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 24)
	return math.Min(d, 24-d)
}
