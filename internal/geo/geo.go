// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package geo turns scattered location clues into one assessed answer: it
// geocodes free-text places, groups evidence that points to the same place,
// scores each group, and estimates a timezone from activity hours.
//
// Only coarse, publicly self-declared or technical signals are used (a profile's
// "location" field, IP geolocation, phone number region, EXIF GPS in a public
// picture, activity hours). Nothing here looks for a street address.
package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// Place is a geocoded location.
type Place struct {
	Lat, Lon    float64
	Display     string
	City        string
	Region      string
	Country     string
	CountryCode string
	Precision   string // city | region | country
}

// Geocoder resolves text to coordinates with OpenStreetMap Nominatim (public,
// keyless; limited to one request per second, so lookups are serialised and
// cached for the run).
type Geocoder struct {
	c      *httpx.Client
	failed int // look-ups that got no usable answer from the service (network error or a status other than 200)
	mu     sync.Mutex
	last   time.Time
	cache  map[string]*Place
}

func NewGeocoder(c *httpx.Client) *Geocoder { return &Geocoder{c: c, cache: map[string]*Place{}} }

var (
	junkPlace = regexp.MustCompile(`(?i)^(remote|worldwide|earth|the internet|internet|everywhere|anywhere|global|planet earth|home|n/?a|none|unknown|\?+|-+|mars|moon|localhost|the cloud|cloud|online|earth\W*)$`)
	latLon    = regexp.MustCompile(`^\s*(-?\d{1,2}\.\d+)\s*[,; ]\s*(-?\d{1,3}\.\d+)\s*$`)
	emojiRE   = regexp.MustCompile(`[\x{1F000}-\x{1FFFF}\x{2600}-\x{27BF}\x{FE0F}]`)
)

// Clean strips emoji and decoration from a place string; "" means unusable. "Remote | Cairo" gives "Cairo": the first part
// that is a place wins, not the first part.
func Clean(s string) string {
	s = emojiRE.ReplaceAllString(s, "")
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '|' || r == '•' }) {
		part = strings.Join(strings.Fields(strings.Trim(part, " \t|•·–—-~*")), " ")
		if len(part) < 2 || len(part) > 120 || junkPlace.MatchString(part) {
			continue
		}
		return part
	}
	return ""
}

// Geocode resolves q. ok is false when nothing plausible was found.
func (g *Geocoder) Geocode(ctx context.Context, q string) (*Place, bool) {
	q = Clean(q)
	if q == "" {
		return nil, false
	}
	key := strings.ToLower(q)
	g.mu.Lock()
	if p, ok := g.cache[key]; ok {
		g.mu.Unlock()
		return p, p != nil
	}
	// serialise: Nominatim allows 1 request/second
	if d := time.Until(g.last.Add(1100 * time.Millisecond)); d > 0 {
		select {
		case <-ctx.Done():
			g.mu.Unlock()
			return nil, false
		case <-time.After(d):
		}
	}
	g.last = time.Now()
	g.mu.Unlock()

	var u string
	if m := latLon.FindStringSubmatch(q); m != nil {
		u = "https://nominatim.openstreetmap.org/reverse?format=jsonv2&addressdetails=1&accept-language=en&zoom=10&lat=" + m[1] + "&lon=" + m[2]
	} else {
		u = "https://nominatim.openstreetmap.org/search?format=jsonv2&addressdetails=1&limit=1&accept-language=en&q=" + url.QueryEscape(q)
	}
	resp, err := g.c.Do(ctx, httpx.Request{URL: u, Timeout: 20 * time.Second,
		Headers: map[string]string{"User-Agent": "argus/1.0 (+https://github.com/sudosoc/argus)", "Accept": "application/json"}})
	var p *Place
	if err == nil && resp.StatusCode == 200 {
		p = parseNominatim(resp.Body)
	} else {
		g.mu.Lock()
		g.failed++
		g.mu.Unlock()
	}
	if err == nil && resp.StatusCode != 429 {
		g.mu.Lock()
		g.cache[key] = p
		g.mu.Unlock()
	}
	return p, p != nil
}

// Failed counts the look-ups the service did not answer (network error, refusal, rate limit), so a caller can say that clues were lost.
func (g *Geocoder) Failed() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.failed
}

// ParseLatLon reads "29.9583,31.0120" style coordinates.
func ParseLatLon(s string) (lat, lon float64, ok bool) {
	m := latLon.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	la, e1 := strconv.ParseFloat(m[1], 64)
	lo, e2 := strconv.ParseFloat(m[2], 64)
	return la, lo, e1 == nil && e2 == nil
}

func parseNominatim(body []byte) *Place {
	type rec struct {
		Lat         string            `json:"lat"`
		Lon         string            `json:"lon"`
		Display     string            `json:"display_name"`
		AddressType string            `json:"addresstype"`
		Importance  float64           `json:"importance"`
		Address     map[string]string `json:"address"`
	}
	var one rec
	var many []rec
	if json.Unmarshal(body, &many) != nil || len(many) == 0 {
		if json.Unmarshal(body, &one) != nil || one.Lat == "" {
			return nil
		}
		many = []rec{one}
	}
	r := many[0]
	lat, e1 := strconv.ParseFloat(r.Lat, 64)
	lon, e2 := strconv.ParseFloat(r.Lon, 64)
	if e1 != nil || e2 != nil {
		return nil
	}
	a := r.Address
	p := &Place{Lat: lat, Lon: lon, Display: r.Display, Country: a["country"], CountryCode: strings.ToUpper(a["country_code"]), Region: firstOf(a, "state", "region", "province", "county")}
	p.City = firstOf(a, "city", "town", "village", "municipality", "hamlet", "suburb")
	switch r.AddressType {
	case "country":
		p.Precision = "country"
	case "state", "region", "province", "county", "state_district", "territory":
		p.Precision = "region"
	case "continent", "ocean", "sea", "shop", "amenity", "office", "tourism", "building", "leisure", "craft", "historic", "highway", "railway", "aeroway", "man_made":
		return nil // a business, a landmark or a continent is not where a person lives
	default:
		p.Precision = "city"
	}
	return p
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if m[k] != "" {
			return m[k]
		}
	}
	return ""
}

// Haversine returns the great-circle distance in kilometres.
func Haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// Weight of each kind of evidence: how much it says about where the person
// is, on its own.
var kindWeight = map[string]float64{
	"self-declared": 0.7,  // the person's own profile says so
	"exif":          0.8,  // GPS inside a picture they published
	"organisation":  0.4,  // employer / company registry address
	"ip":            0.3,  // IP geolocation (often the ISP's city)
	"phone":         0.3,  // number allocation region
	"activity":      0.35, // timezone from activity hours
}

// Weight returns the base trust for an evidence kind.
func Weight(kind string) float64 {
	if w, ok := kindWeight[kind]; ok {
		return w
	}
	return 0.2
}

// Analyse clusters points and fills the summary's clusters, consensus and
// conflict. given is the location the operator supplied (may be empty).
func Analyse(points []models.GeoPoint, given string, givenPlace *Place) *models.GeoSummary {
	s := &models.GeoSummary{Points: points, Given: given}
	type cl struct {
		models.GeoCluster
		w []float64
	}
	var cls []*cl
	attach := func(i int, p models.GeoPoint) {
		for _, c := range cls {
			ok := false
			switch p.Precision {
			case "country":
				ok = c.CountryCode != "" && c.CountryCode == p.CountryCode
			case "region":
				ok = c.CountryCode == p.CountryCode && Haversine(c.Lat, c.Lon, p.Lat, p.Lon) < 400
			default:
				ok = Haversine(c.Lat, c.Lon, p.Lat, p.Lon) < 120
			}
			if ok {
				c.Points = append(c.Points, i)
				c.w = append(c.w, p.Weight)
				c.Kinds = addUniq(c.Kinds, p.Kind)
				return
			}
		}
		lbl := p.City
		if lbl == "" {
			lbl = util.FirstNonEmpty(p.Region, p.Country, p.Label)
		}
		if p.City != "" && p.Country != "" {
			lbl += ", " + p.Country
		} else if p.City == "" && p.Region != "" && p.Country != "" {
			lbl = p.Region + ", " + p.Country
		}
		cls = append(cls, &cl{GeoCluster: models.GeoCluster{Label: lbl, Lat: p.Lat, Lon: p.Lon, Country: p.Country, CountryCode: p.CountryCode,
			Points: []int{i}, Kinds: []string{p.Kind}}, w: []float64{p.Weight}})
	}
	// precise points first so coarse ones attach to them
	order := make([]int, len(points))
	for i := range order {
		order[i] = i
	}
	rank := map[string]int{"exact": 0, "city": 1, "region": 2, "country": 3}
	sort.SliceStable(order, func(a, b int) bool { return rank[points[order[a]].Precision] < rank[points[order[b]].Precision] })
	for _, i := range order {
		attach(i, points[i])
	}
	for _, c := range cls {
		miss := 1.0
		for _, w := range c.w {
			miss *= 1 - w
		}
		c.Score = math.Round((1-miss)*100) / 100
		s.Clusters = append(s.Clusters, c.GeoCluster)
	}
	sort.SliceStable(s.Clusters, func(i, j int) bool { return s.Clusters[i].Score > s.Clusters[j].Score })
	if len(s.Clusters) == 0 {
		s.GivenFit = "unknown"
		return s
	}
	top := s.Clusters[0]
	s.Consensus = fmt.Sprintf("%s (%.0f%%)", top.Label, top.Score*100)
	if len(s.Clusters) > 1 {
		sec := s.Clusters[1]
		if sec.Score >= 0.5*top.Score && sec.CountryCode != "" && top.CountryCode != "" && sec.CountryCode != top.CountryCode { // two places with no known country are no proof of a conflict
			s.Conflict = fmt.Sprintf("Evidence disagrees: %s (%.0f%%) vs %s (%.0f%%). The person may have moved, travel, or these may be different people.", top.Label, top.Score*100, sec.Label, sec.Score*100)
		}
	}
	s.GivenFit = "unknown"
	if givenPlace != nil {
		s.GivenFit = "differs"
		for _, c := range s.Clusters {
			sameCountry := givenPlace.CountryCode != "" && givenPlace.CountryCode == c.CountryCode
			coarse := true // a cluster made only of country-level evidence says "somewhere in that country"
			for _, i := range c.Points {
				coarse = coarse && points[i].Precision == "country"
			}
			if (givenPlace.Precision == "country" && sameCountry) || (coarse && sameCountry) ||
				(givenPlace.Precision == "region" && sameCountry && Haversine(givenPlace.Lat, givenPlace.Lon, c.Lat, c.Lon) < 400) ||
				Haversine(givenPlace.Lat, givenPlace.Lon, c.Lat, c.Lon) < 150 {
				s.GivenFit = "agrees"
				break
			}
		}
	}
	return s
}

func addUniq(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// ------------------------------------------------------------- timezone

// InferOffset estimates the UTC offset from a 24-bucket UTC activity
// histogram. People are least active while asleep, so the quietest 7-hour
// window is assumed to be centred on about 03:30 local time. Returns ok=false
// when there are too few events or no clear quiet window.
func InferOffset(hours [24]int) (offset float64, confidence float64, ok bool) {
	total := 0
	for _, h := range hours {
		total += h
	}
	if total < 40 {
		return 0, 0, false
	}
	const win = 7
	sums := make([]int, 24)
	best := math.MaxInt
	for s := 0; s < 24; s++ {
		for k := 0; k < win; k++ {
			sums[s] += hours[(s+k)%24]
		}
		if sums[s] < best {
			best = sums[s]
		}
	}
	// when several windows tie (a long silent stretch), centre on all of them
	var sx, sy float64
	for s := 0; s < 24; s++ {
		if sums[s] == best {
			ang := 2 * math.Pi * float64(s) / 24
			sx += math.Cos(ang)
			sy += math.Sin(ang)
		}
	}
	bestStart := math.Atan2(sy, sx) * 24 / (2 * math.Pi)
	if bestStart < 0 {
		bestStart += 24
	}
	mean := float64(total) * win / 24
	if mean == 0 {
		return 0, 0, false
	}
	contrast := 1 - float64(best)/mean // 1 = totally silent window, 0 = flat
	if contrast < 0.45 {
		return 0, contrast / 2, false
	}
	centre := bestStart + float64(win)/2 // UTC hour (centre of the quiet window)
	off := 3.5 - centre
	for off < -12 {
		off += 24
	}
	for off > 14 {
		off -= 24
	}
	off = math.Round(off) // whole hours; half-hour zones cannot be told apart this way
	conf := math.Min(0.8, contrast*0.7*math.Min(1, float64(total)/200))
	return off, conf, true
}

// OffsetRange is a time zone estimate as a range: the offset if the person sleeps around 03:30 local, and the offsets that fit a
// later or earlier sleeper. One quiet window in UTC fits many time zones, because nobody can tell from the hours alone whether the
// person sleeps at 23:00 or at 05:00 (programmers and shift workers often sleep from 04:00 to 12:00).
type OffsetRange struct {
	Offset     float64 // whole hours, assuming the quiet window is centred on 03:30 local
	Lo, Hi     float64 // whole hours: offsets that fit a sleep centred anywhere from 02:00 to 08:00 local
	Confidence float64 // in the central offset only; never above 0.5 because the sleep time is an assumption
	QuietFrom  int     // UTC hour the quietest window starts
	QuietTo    int     // UTC hour it ends
	Wrapped    bool    // cut at the date line: the true range is wider than Hi-Lo, so it is never a single offset
}

// Sleep centres (local hour) between which the range is computed.
const (
	sleepCentreEarly = 2.0
	sleepCentreLate  = 8.0
)

// InferRange is InferOffset with the uncertainty of the sleep assumption made visible.
func InferRange(hours [24]int) (OffsetRange, bool) {
	off, conf, ok := InferOffset(hours)
	if !ok {
		return OffsetRange{}, false
	}
	centre := 3.5 - off // UTC hour at the middle of the quiet window
	if off < -10 {
		off += 24 // UTC-12/-11 share a clock with +12/+13, where people actually live (New Zealand)
	}
	lo := math.Floor(off + sleepCentreEarly - 3.5)
	hi := math.Ceil(off + sleepCentreLate - 3.5)
	wrapped := lo < -12 || hi > 14 // cut at the date line: the true range is wider than Hi-Lo
	lo, hi = math.Max(lo, -12), math.Min(hi, 14)
	_ = centre
	start := int(math.Round(centre-3.5+24)) % 24
	return OffsetRange{Offset: off, Lo: math.Min(lo, off), Hi: math.Max(hi, off), Confidence: math.Min(conf, 0.5), Wrapped: wrapped,
		QuietFrom: start, QuietTo: (start + 7) % 24}, true
}

// Label formats the range: "UTC+02:00" when it is a single offset, else "UTC-03:00 to UTC+02:00".
func (r OffsetRange) Label() string {
	if r.Lo == r.Hi {
		return OffsetLabel(r.Lo)
	}
	return OffsetLabel(r.Lo) + " to " + OffsetLabel(r.Hi)
}

// Contains reports whether an offset (hours, may be fractional) is inside the range, give or take half an hour.
func (r OffsetRange) Contains(off float64) bool {
	for _, o := range []float64{off, off - 24, off + 24} { // UTC-11 and UTC+13 are the same clock
		if o >= r.Lo-0.5 && o <= r.Hi+0.5 {
			return true
		}
	}
	return false
}

// Regions lists the places whose offset lies in the range.
func (r OffsetRange) Regions() []string {
	var out []string
	for o := int(r.Lo); o <= int(r.Hi); o++ {
		out = append(out, offsetRegions[o]...)
	}
	return out
}

// Sample says how much activity an estimate rests on. A dense week is not a pattern: people sleep, work and rest in cycles
// that need weeks to show, so every claim about hours or weekdays is made only from a sample that spans enough time.
type Sample struct{ Events, ActiveDays, SpanDays int }

// Minimum samples. They are deliberately strict: a wrong timezone or a wrong "works office hours" is worse than none.
const (
	MinTZEvents     = 80  // events behind a timezone estimate
	MinTZActiveDays = 10  // distinct days with activity
	MinTZSpanDays   = 21  // first to last event
	MinWeekEvents   = 100 // events behind a weekday statement ("silent at weekends")
	MinWeekSpanDays = 28  // four weekends
)

// TZReason is "" when the sample can support a timezone estimate, otherwise why it cannot.
func (s Sample) TZReason() string {
	if s.Events >= MinTZEvents && s.ActiveDays >= MinTZActiveDays && s.SpanDays >= MinTZSpanDays {
		return ""
	}
	return fmt.Sprintf("not enough data: %d public events on %d days over %d days; a timezone needs at least %d events on %d days over %d days",
		s.Events, s.ActiveDays, s.SpanDays, MinTZEvents, MinTZActiveDays, MinTZSpanDays)
}

// WeekReason is "" when the sample can support a statement about weekdays and weekends, otherwise why it cannot.
func (s Sample) WeekReason() string {
	if s.Events >= MinWeekEvents && s.SpanDays >= MinWeekSpanDays {
		return ""
	}
	return fmt.Sprintf("not enough data for a weekday pattern: %d events over %d days; at least %d events over %d days are needed", s.Events, s.SpanDays, MinWeekEvents, MinWeekSpanDays)
}

// Scale lowers a confidence for a sample that is long enough but still short: full weight needs two months.
func (s Sample) Scale() float64 { return math.Min(1, math.Max(0.3, float64(s.SpanDays)/60)) }

// OffsetLabel formats +2 as "UTC+02:00".
func OffsetLabel(off float64) string {
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	h := int(off)
	m := int(math.Round((off - float64(h)) * 60))
	if m == 60 {
		h, m = h+1, 0
	}
	return fmt.Sprintf("UTC%s%02d:%02d", sign, h, m)
}

var offsetRegions = map[int][]string{
	-8: {"US/Canada Pacific (Los Angeles, Vancouver)"}, -7: {"US Mountain (Denver, Phoenix)"}, -6: {"US Central (Chicago), Mexico City"},
	-5: {"US Eastern (New York, Toronto), Colombia, Peru"}, -4: {"Atlantic Canada, Venezuela, Chile"}, -3: {"Brazil (Sao Paulo), Argentina"},
	0: {"UK, Ireland, Portugal, Ghana"}, 1: {"Central Europe (Paris, Berlin, Rome), Nigeria, Algeria"},
	2: {"Egypt, Greece, Finland, Ukraine, Israel, South Africa"}, 3: {"Saudi Arabia, Iraq, Turkey, Moscow, Kenya"},
	4: {"UAE, Oman, Azerbaijan"}, 5: {"Pakistan, Uzbekistan"}, 6: {"Bangladesh, Kazakhstan"}, 7: {"Thailand, Vietnam, Indonesia (Jakarta)"},
	8: {"China, Singapore, Malaysia, Philippines, Perth"}, 9: {"Japan, South Korea"}, 10: {"Australia East (Sydney, Melbourne)"}, 12: {"New Zealand"},
}

// OffsetRegions lists places that observe the given whole-hour offset.
func OffsetRegions(off float64) []string { return offsetRegions[int(off)] }

const (
	placeWord = `(?:(?:St|Ste|Mt|Ft)\.|\p{Lu}[\p{L}\p{M}'’-]+|(?:\p{Lu}\.){2,})`
	placeLink = `(?:(?:de|del|da|do|dos|la|es|am|of|al|el|upon|sur) )?`
	arWord    = `[\p{Arabic}\p{M}]+`
)

var placeCue = regexp.MustCompile(`(?:\b(?i:based in|based out of|living in|lives in|live in|located in|resident in|resides in|currently in|moved to|from)\s*:?\s+|📍\s*:?\s*)(?:[Tt]he )?(` + placeWord + `(?:,? ` + placeLink + placeWord + `){0,3})`)

// placeCueAr: "مقيم في القاهرة", "📍 القاهرة، مصر": one word, a second only with the article ("شرم الشيخ"), then an optional ", country".
var placeCueAr = regexp.MustCompile(`(?:(?:^|[^\p{L}])(?:[أا]?مقيم|مقيمة|[أا]قيم|[أا]عيش|ساكن|ساكنة|عايش|عايشة)\s+(?:في|ب)\s*|📍\s*:?\s*)(` + arWord + `(?: ال` + arWord + `)?(?:\s*[،,]\s*` + arWord + `(?: ال` + arWord + `)?)?)`)

// PlacesInText pulls place names that follow a location cue ("based in
// Cairo, Egypt", "lives in Lyon") out of free text such as a bio or CV
// summary. Results are candidates for geocoding, not facts.
func PlacesInText(text string) []string {
	var out []string
	seen := map[string]bool{}
	var matches [][]string
	for _, ix := range placeCue.FindAllStringSubmatchIndex(text, -1) {
		if strings.EqualFold(strings.TrimSpace(text[ix[0]:ix[0]+4]), "from") && notAPlaceBefore(text[:ix[0]]) {
			continue // "Graduated from Harvard", "Quotes from Steve Jobs"
		}
		matches = append(matches, []string{text[ix[0]:ix[1]], text[ix[2]:ix[3]]})
	}
	matches = append(matches, placeCueAr.FindAllStringSubmatch(text, -1)...)
	for _, m := range matches {
		p := strings.Trim(m[1], " ,.،")
		// drop trailing words that are clearly not part of a place
		for _, stop := range []string{" And", " Where", " With", " Working", " Building", " Enthusiast", " Developer"} {
			// only a whole word ends the place: " And" must not cut "Saint Andrews" or "Cairo Andalusia"
			for from := 0; from < len(p); {
				i := strings.Index(p[from:], stop)
				if i < 0 {
					break
				}
				i += from
				end := i + len(stop)
				if i > 0 && (end == len(p) || !unicode.IsLetter(rune(p[end]))) {
					p = p[:i]
					break
				}
				from = i + 1
			}
		}
		if institution.MatchString(p) {
			continue
		}
		if k := strings.ToLower(p); len(p) >= 2 && !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

var institution = regexp.MustCompile(`(?i)\b(university|college|institute|school|academy)\b`)

// notAPlaceBefore reports whether the word before "from" shows it does not introduce a home place.
func notAPlaceBefore(before string) bool {
	f := strings.Fields(strings.ToLower(before))
	if len(f) == 0 {
		return false
	}
	switch strings.Trim(f[len(f)-1], ".,;:") {
	case "graduated", "graduate", "degree", "quotes", "quote", "news", "learned", "learnt", "inspired", "tips", "lessons", "stories", "retired", "fired", "dropout":
		return true
	}
	return false
}
