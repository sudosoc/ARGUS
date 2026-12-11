// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package engine

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/insights"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
)

// fake is a scripted module.
type fake struct {
	name string
	can  func(models.Target) bool
	run  func(t models.Target, emit func(models.Finding))

	mu   sync.Mutex
	seen []models.Target
}

func (f *fake) Name() string                { return f.name }
func (f *fake) Description() string         { return "fake " + f.name }
func (f *fake) CanRun(t models.Target) bool { return f.can(t) }
func (f *fake) Scan(_ context.Context, t models.Target, _ scanner.Deps, emit func(models.Finding)) error {
	f.mu.Lock()
	f.seen = append(f.seen, t)
	f.mu.Unlock()
	if f.run != nil {
		f.run(t, emit)
	}
	return nil
}

func newEngine(t *testing.T, cfg Config) (*Engine, *fake, *fake) {
	t.Helper()
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(cfg, c)
	social := &fake{name: "social", can: func(t models.Target) bool { return t.Username != "" },
		run: func(_ models.Target, emit func(models.Finding)) {
			emit(models.Finding{Source: "profile", Status: models.StatusFound, Confidence: 0.9, Entities: []models.Entity{
				{Type: models.EntEmail, Value: "found@corp.example", Strong: true},
				{Type: models.EntDomain, Value: "weak.example", Strong: false},
				{Type: models.EntEmail, Value: "Found@Corp.example", Strong: true}, // duplicate, different case
			}})
		}}
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }}
	e.Register(social)
	e.Register(foot)
	return e, social, foot
}

func TestPivotFollowsOnlyStrongEntities(t *testing.T) {
	e, _, foot := newEngine(t, Config{Pivot: true})
	rep, err := e.Run(context.Background(), models.Target{Username: "someone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 1 || foot.seen[0].Email != "found@corp.example" {
		t.Fatalf("footprint should run exactly once on the strong, de-duplicated email; ran on %+v", foot.seen)
	}
	var via string
	for _, m := range rep.Modules {
		if m.Name == "footprint" {
			via = m.Via
		}
	}
	if via != "email:found@corp.example" {
		t.Errorf("pivot run must record where it came from, got %q", via)
	}
	if len(rep.Entities) != 2 { // the e-mail (merged duplicates) and the weak domain
		t.Errorf("entities = %+v", rep.Entities)
	}
}

func TestPivotDisabledAndRestricted(t *testing.T) {
	e, _, foot := newEngine(t, Config{Pivot: false})
	if _, err := e.Run(context.Background(), models.Target{Username: "someone"}); err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 0 {
		t.Fatal("pivot disabled but footprint ran")
	}

	e, _, foot = newEngine(t, Config{Pivot: true, Modules: []string{"social"}})
	if _, err := e.Run(context.Background(), models.Target{Username: "someone"}); err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 0 {
		t.Fatal("-modules social must also restrict pivot runs")
	}
}

func TestPivotDoesNotRepeatSuppliedIdentifiers(t *testing.T) {
	e, _, foot := newEngine(t, Config{Pivot: true})
	if _, err := e.Run(context.Background(), models.Target{Username: "someone", Email: "found@corp.example"}); err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 1 { // only the primary run; the entity equals the supplied e-mail
		t.Fatalf("footprint ran %d times", len(foot.seen))
	}
}

func TestEnrichNormalisesAndValidates(t *testing.T) {
	tg := models.Target{Domain: "HTTPS://WWW.Example.com/path?x=1", IP: " [2001:db8::1] ", Email: "Jane.Doe+tag@Corp.Example.org", Company: "  Acme   Inc "}
	if err := Enrich(&tg, false, 5); err != nil {
		t.Fatal(err)
	}
	if tg.Domain != "www.example.com" || tg.IP != "2001:db8::1" || tg.Company != "Acme Inc" || tg.Email != "jane.doe+tag@corp.example.org" {
		t.Fatalf("%+v", tg)
	}
	if len(tg.Aliases) < 1 || tg.Aliases[0] != "jane.doe" {
		t.Errorf("aliases %v", tg.Aliases)
	}
	for _, bad := range []models.Target{{Domain: "not a domain"}, {IP: "999.1.1.1"}, {Email: "nope"}} {
		if err := Enrich(&bad, false, 5); err == nil {
			t.Errorf("expected error for %+v", bad)
		}
	}
	// A custom-domain e-mail contributes its domain; a free-mail one does not.
	a := models.Target{Email: "x@corp.example.org"}
	_ = Enrich(&a, false, 5)
	b := models.Target{Email: "x@gmail.com"}
	_ = Enrich(&b, false, 5)
	if a.Domain != "corp.example.org" || b.Domain != "" {
		t.Errorf("derived domains: %q %q", a.Domain, b.Domain)
	}
}

func TestEnrichNewInputs(t *testing.T) {
	// A pasted profile link becomes a username, not a domain to investigate.
	a := models.Target{Domain: "https://twitter.com/SomeUser"}
	if err := Enrich(&a, false, 5); err != nil || a.Username != "SomeUser" || a.Domain != "" {
		t.Fatalf("profile URL: %+v err=%v", a, err)
	}
	b := models.Target{Username: "main", Domain: "https://github.com/other-handle/"}
	_ = Enrich(&b, false, 5)
	if b.Username != "main" || len(b.Aliases) != 1 || b.Aliases[0] != "other-handle" || b.Domain != "" {
		t.Fatalf("second profile should become an alias: %+v", b)
	}
	c := models.Target{Alias: "Dark Knight", ASN: "13335", Wallet: "0x00000000219ab540356cBB839Cbe05303d7705Fa"}
	if err := Enrich(&c, false, 8); err != nil {
		t.Fatal(err)
	}
	if c.ASN != "AS13335" {
		t.Errorf("asn %q", c.ASN)
	}
	want := map[string]bool{"darkknight": true, "dark.knight": true, "dark_knight": true, "dark-knight": true}
	for _, al := range c.Aliases {
		delete(want, al)
	}
	if len(want) != 0 {
		t.Errorf("alias variants missing %v (have %v)", want, c.Aliases)
	}
	for _, bad := range []models.Target{{ASN: "AS12x"}, {Wallet: "not-a-wallet"}} {
		if err := Enrich(&bad, false, 5); err == nil {
			t.Errorf("expected error for %+v", bad)
		}
	}
	if (models.Target{Location: "Cairo"}).IsEmpty() == false {
		t.Error("location alone must not count as input")
	}
}

// portrait draws a synthetic "photo" (gradient + dark oval) at any size.
func portrait(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(40 + (y*180)/h)
			dx, dy := float64(x-w/2)/float64(w/3), float64(y-h/2)/float64(h/3)
			if dx*dx+dy*dy < 1 {
				v = 30
			}
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func TestPhotoStageGroupsSamePictureAcrossSources(t *testing.T) {
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)

	mux := http.NewServeMux()
	serve := func(path string, img image.Image, jpg bool) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			if jpg {
				w.Header().Set("Content-Type", "image/jpeg")
				_ = jpeg.Encode(w, img, &jpeg.Options{Quality: 75})
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_ = png.Encode(w, img)
		})
	}
	other := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			other.Set(x, y, color.RGBA{uint8(x), uint8(255 - x), uint8(y), 255})
		}
	}
	serve("/github.png", portrait(460, 460), false)
	serve("/gitlab.jpg", portrait(120, 120), true) // same picture, smaller, re-encoded
	serve("/steam.png", other, false)              // a different picture
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Workers: 4}, c)
	var got []models.Finding
	var mu sync.Mutex
	e.OnFinding = func(f models.Finding) { mu.Lock(); got = append(got, f); mu.Unlock() }
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" },
		run: func(_ models.Target, emit func(models.Finding)) {
			// Different host names so the two copies count as independent sites.
			local := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
			emit(models.Finding{Source: "GitHub profile", Status: models.StatusFound, Confidence: 0.9, Details: map[string]string{"avatar": srv.URL + "/github.png"}})
			emit(models.Finding{Source: "GitLab profile", Status: models.StatusFound, Confidence: 0.9, Details: map[string]string{"avatar": local + "/gitlab.jpg"}})
			emit(models.Finding{Source: "Steam profile", Status: models.StatusFound, Confidence: 0.9, Details: map[string]string{"avatar": srv.URL + "/steam.png"}})
		}})

	rep, err := e.Run(context.Background(), models.Target{Username: "someone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Photos) != 3 {
		t.Fatalf("photos = %+v", rep.Photos)
	}
	grouped := 0
	for _, p := range rep.Photos {
		if p.Group > 0 {
			grouped++
			if strings.Contains(p.URL, "steam") {
				t.Errorf("the different picture must not be grouped: %+v", p)
			}
		}
		if p.SHA256 == "" || p.Width == 0 {
			t.Errorf("photo not analysed: %+v", p)
		}
	}
	if grouped != 2 {
		t.Fatalf("expected the two copies grouped, got %d: %+v", grouped, rep.Photos)
	}
	var group *models.Finding
	for i := range rep.Findings {
		if rep.Findings[i].Module == "photos" {
			group = &rep.Findings[i]
		}
	}
	if group == nil || !strings.Contains(group.Source, "2 sources") || group.Confidence < 0.8 {
		t.Fatalf("missing 'same picture' finding: %+v", group)
	}
	if len(got) == 0 {
		t.Error("the group finding must also be streamed to OnFinding")
	}
}

func TestAddImageEntitiesFiltersLogos(t *testing.T) {
	f := models.Finding{Module: "social", Details: map[string]string{"avatar": "https://site.test/assets/logo-wide.png"}}
	addImageEntities(&f)
	if len(f.Entities) != 0 {
		t.Fatalf("site logo accepted: %+v", f.Entities)
	}
	f = models.Finding{Module: "social", Details: map[string]string{"avatar": "https://cdn.test/avatars/u/123.jpg"}}
	addImageEntities(&f)
	if len(f.Entities) != 1 || f.Entities[0].Type != models.EntImage {
		t.Fatalf("avatar-like URL rejected: %+v", f.Entities)
	}
	f = models.Finding{Module: "profiles", Details: map[string]string{"avatar": "https://x.test/p/9.png"}}
	addImageEntities(&f)
	if len(f.Entities) != 1 {
		t.Fatalf("profile enrichers are trusted: %+v", f.Entities)
	}
}

func TestSiteKeyAndPlaceholderFilter(t *testing.T) {
	for in, want := range map[string]string{
		"https://avatars.akamai.steamstatic.com/x.jpg": "steamstatic.com",
		"https://avatars.fastly.steamstatic.com/x.jpg": "steamstatic.com",
		"https://www.gravatar.com/avatar/abc":          "gravatar.com",
		"https://cdn.example.co.uk/a.png":              "example.co.uk",
		"http://127.0.0.1:8080/a.png":                  "127.0.0.1",
		"https://localhost/a.png":                      "localhost",
	} {
		if got := siteKey(in); got != want {
			t.Errorf("siteKey(%s) = %s, want %s", in, got, want)
		}
	}
	for _, bad := range []string{"https://mastodon.social/avatars/original/missing.png", "https://userpic.codeforces.org/no-title.jpg",
		"https://abs.twimg.com/sticky/default_profile_images/default_profile_400x400.png", "https://wykop.pl/static/img/open-graph/profile.png"} {
		f := models.Finding{Module: "profiles", Details: map[string]string{"avatar": bad}}
		addImageEntities(&f)
		if len(f.Entities) != 0 {
			t.Errorf("placeholder accepted: %s", bad)
		}
	}
}

// The accuracy bug this guards against: following another person's e-mail just
// because they share the handle.
func TestPivotsOnlyFollowTheBestMatchingIdentity(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }}
	prof := func(src, name, loc, email string) models.Finding {
		d := map[string]string{"handle": "torvalds", "public email": email}
		if name != "" {
			d["name"] = name
		}
		if loc != "" {
			d["location"] = loc
		}
		return models.Finding{Source: src, Category: "profile", Status: models.StatusFound, Confidence: 0.9, Details: d,
			Entities: []models.Entity{{Type: models.EntEmail, Value: email, Strong: true}}}
	}
	mk := func() *Engine {
		e := New(Config{Pivot: true}, c)
		e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" },
			run: func(_ models.Target, emit func(models.Finding)) {
				emit(prof("GitHub profile", "Linus Torvalds", "Portland, OR", "linus@real.example"))
				emit(prof("npm maintainer", "", "", "stranger@gmail.com"))
			}})
		return e
	}

	// handle alone: two different people share it -> follow neither
	e := mk()
	e.Register(foot)
	if _, err := e.Run(context.Background(), models.Target{Username: "torvalds"}); err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 0 {
		t.Fatalf("ambiguous handle: no identity-derived lead may be followed, ran on %+v", foot.seen)
	}

	// name + place + handle: one clear winner -> follow only its e-mail
	foot.seen = nil
	e = mk()
	e.Register(foot)
	if _, err := e.Run(context.Background(), models.Target{Username: "torvalds", FullName: "Linus Torvalds", Location: "Portland"}); err != nil {
		t.Fatal(err)
	}
	if len(foot.seen) != 1 || foot.seen[0].Email != "linus@real.example" {
		t.Fatalf("only the best-matching person's e-mail may be followed, got %+v", foot.seen)
	}
}

func TestCloneAndTimeline(t *testing.T) {
	bio := "Security engineer and open source maintainer building privacy tools for journalists."
	rep := &models.Report{Findings: []models.Finding{
		{Module: "people", Source: "a", Status: models.StatusFound, Record: &models.Record{Platform: "GitHub", Name: "Jane Roe", Bio: bio}, Details: map[string]string{"created": "2015-03-02T10:00:00Z"}},
		{Module: "people", Source: "b", Status: models.StatusFound, Record: &models.Record{Platform: "Gitlab", Name: "Mark Smith", Bio: bio}},
	}}
	e := &Engine{}
	e.cloneStage(rep)
	found := false
	for _, f := range rep.Findings {
		if f.Category == "integrity" {
			found = true
		}
	}
	if !found {
		t.Fatal("copied bio under different names not flagged")
	}
	e.timelineStage(rep)
	if len(rep.Timeline) != 1 || rep.Timeline[0].Date != "2015-03-02" {
		t.Fatalf("timeline: %+v", rep.Timeline)
	}
}

func TestLocalVariants(t *testing.T) {
	got := localVariants("vindiesel2791978")
	if len(got) != 2 || got[1] != "vindiesel" {
		t.Fatalf("got %v", got)
	}
	got = localVariants("john.doe")
	found := map[string]bool{}
	for _, g := range got {
		found[g] = true
	}
	if !found["johndoe"] || !found["john_doe"] {
		t.Fatalf("got %v", got)
	}
}

func TestToolRunsAreStoredWholeAndNotCounted(t *testing.T) {
	long := strings.Repeat("line of tool output\n", 5000)
	eng := New(Config{Workers: 2, Modules: []string{"fake"}}, nil)
	eng.Register(fakeToolRunModule{out: long})
	rep, err := eng.Run(context.Background(), models.Target{Username: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.ToolRuns) != 1 || rep.ToolRuns[0].Output != long || rep.ToolRuns[0].Tool != "faketool" || rep.ToolRuns[0].Command != "faketool -x" {
		t.Fatalf("raw output must be kept in full: %+v", rep.ToolRuns)
	}
	for _, f := range rep.Findings {
		if f.Category == "toolrun" {
			t.Error("raw output must not appear as a finding")
		}
	}
	for _, m := range rep.Modules {
		if m.Name == "fake" && (m.Checked != 1 || m.Found != 1) {
			t.Errorf("the raw record must not be counted as a check or a hit: %+v", m)
		}
	}
}

type fakeToolRunModule struct{ out string }

func (fakeToolRunModule) Name() string              { return "fake" }
func (fakeToolRunModule) Description() string       { return "" }
func (fakeToolRunModule) CanRun(models.Target) bool { return true }
func (m fakeToolRunModule) Scan(_ context.Context, _ models.Target, _ scanner.Deps, emit func(models.Finding)) error {
	emit(models.Finding{Source: "faketool", Category: "toolrun", Status: models.StatusFound,
		Details: map[string]string{"command": "faketool -x", "output": m.out, "bytes": "100000"}})
	emit(models.Finding{Source: "real", Category: "x", Status: models.StatusFound})
	return nil
}

// Every collector must run at the same time (none waits for another), and the live state must say
// what each one is doing and when it ends.
func TestCollectorsRunInParallelAndReportLiveState(t *testing.T) {
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	e := New(Config{Workers: 4}, c)
	const n = 6
	var started sync.WaitGroup
	started.Add(n)
	release := make(chan struct{})
	for i := 0; i < n; i++ {
		name := string(rune('a' + i))
		e.Register(&fake{name: name, can: func(models.Target) bool { return true },
			run: func(_ models.Target, emit func(models.Finding)) {
				started.Done()
				<-release // returns only once all the others have started too
				emit(models.Finding{Source: "site-" + name, Status: models.StatusNotFound})
			}})
	}
	var mu sync.Mutex
	last := map[string]ModuleLive{}
	running := map[string]bool{}
	peak := 0
	e.OnModule = func(l ModuleLive) {
		mu.Lock()
		defer mu.Unlock()
		last[l.Name] = l
		running[l.Name] = l.State == "running"
		cnt := 0
		for _, r := range running {
			if r {
				cnt++
			}
		}
		if cnt > peak {
			peak = cnt
		}
	}
	go func() { started.Wait(); close(release) }()
	if _, err := e.Run(context.Background(), models.Target{Username: "someone"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if peak != n {
		t.Fatalf("only %d of %d collectors were running at once", peak, n)
	}
	for name, l := range last {
		if l.State != "done" || l.Checked != 1 || l.Ended.IsZero() {
			t.Errorf("%s: final live state %+v", name, l)
		}
	}
	if len(last) != n {
		t.Fatalf("live state for %d collectors, want %d", len(last), n)
	}
}

type optFake struct{ *fake }

func (optFake) OptIn() bool { return true }

// Opt-in collectors (those that copy content) run only when named, and the posts they copy are moved
// into the report once.
func TestOptInCollectorsRunOnlyWhenNamedAndPostsAreCollected(t *testing.T) {
	c, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mk := func() *Engine {
		e := New(Config{}, c)
		e.Register(&fake{name: "social", can: func(models.Target) bool { return true }})
		e.Register(optFake{&fake{name: "postsx", can: func(models.Target) bool { return true },
			run: func(_ models.Target, emit func(models.Finding)) {
				p := models.Post{Platform: "Mastodon", Handle: "a", ID: "1", Kind: "post", Text: "hello", Time: "2026-01-01T00:00:00Z"}
				emit(models.Finding{Source: "Mastodon public posts", Status: models.StatusFound, Posts: []models.Post{p, p},
					PostSource: &models.PostSource{Platform: "Mastodon", Handle: "a", Count: 1}})
				emit(models.Finding{Source: "Reddit public posts", Status: models.StatusNotFound,
					PostSource: &models.PostSource{Platform: "Reddit", Handle: "a", Note: "not shown"}})
			}}})
		return e
	}
	rep, err := mk().Run(context.Background(), models.Target{Username: "a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rep.Modules {
		if m.Name == "postsx" {
			t.Fatal("an opt-in collector ran without being named")
		}
	}
	e := mk()
	e.cfg.Modules = []string{"social", "postsx"}
	rep, err = e.Run(context.Background(), models.Target{Username: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Posts) != 1 || rep.Posts[0].Text != "hello" {
		t.Fatalf("posts should be collected once: %+v", rep.Posts)
	}
	if len(rep.PostSources) != 2 {
		t.Fatalf("both sources (even the one with nothing) must be recorded: %+v", rep.PostSources)
	}
	for _, f := range rep.Findings {
		if len(f.Posts) != 0 {
			t.Error("posts must not be stored twice")
		}
	}
}

// An enricher runs only when the module it belongs to ran, and its findings join the report as a visible module run.
func TestEnricherRunsOnlyWithItsModule(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	mk := func(withModule bool) *Engine {
		e := New(Config{}, c)
		if withModule {
			e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }})
		}
		e.Register(&fake{name: "social", can: func(models.Target) bool { return true }})
		e.AddEnricher(Enricher{Module: "cards", Run: func(_ context.Context, _ *httpx.Client, rep *models.Report, emit func(models.Finding)) {
			emit(models.Finding{Source: "Extra profile card", Status: models.StatusFound, Details: map[string]string{"n": "1"}})
		}})
		return e
	}
	rep, err := mk(true).Run(context.Background(), models.Target{Username: "a"})
	if err != nil {
		t.Fatal(err)
	}
	var run, found bool
	for _, m := range rep.Modules {
		run = run || (m.Name == "cards (enrich)" && m.Found == 1)
	}
	for _, f := range rep.Findings {
		found = found || (f.Source == "Extra profile card" && f.Module == "cards")
	}
	if !run || !found {
		t.Errorf("enrichment missing: modules=%+v", rep.Modules)
	}
	rep, _ = mk(false).Run(context.Background(), models.Target{Username: "a"})
	for _, f := range rep.Findings {
		if f.Source == "Extra profile card" {
			t.Error("the enricher ran although its module did not")
		}
	}
}

// Evidence moves to the report with ids, accounts are built, and a changed profile shows on the timeline.
func TestEvidenceAccountsAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	h := history.Open(path)
	h.Observe("instagram:lhassan", history.Snapshot{At: time.Now().AddDate(0, -1, 0), Name: "Layla", Bio: "student"})
	h.Save()
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{HistoryPath: path}, c)
	ev := models.Evidence{Kind: "page", URL: "https://www.instagram.com/lhassan/", FetchedAt: time.Now().UTC(), Status: 200, Access: "ok", SHA256: "abc", Bytes: 10, Module: "cards"}
	e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }, run: func(_ models.Target, emit func(models.Finding)) {
		rec := &models.Record{Platform: "Instagram", URL: ev.URL, Name: "Layla Hassan", Bio: "Security engineer", Usernames: []string{"instagram:lhassan"}}
		emit(models.Finding{Source: "Instagram profile card", Status: models.StatusFound, Record: rec, Evidence: []models.Evidence{ev}})
		emit(models.Finding{Source: "Instagram profile card (again)", Status: models.StatusFound, Record: rec, Evidence: []models.Evidence{ev}}) // the same read twice
	}})
	rep, err := e.Run(context.Background(), models.Target{Username: "lhassan"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Evidence) != 1 || rep.Evidence[0].ID != "e1" || rep.Evidence[0].SHA256 != "abc" {
		t.Fatalf("one evidence item expected: %+v", rep.Evidence)
	}
	for _, f := range rep.Findings {
		if f.Record != nil && (len(f.EvidenceIDs) != 1 || f.EvidenceIDs[0] != "e1" || f.Evidence != nil) {
			t.Errorf("findings keep ids only: %+v", f)
		}
	}
	if len(rep.Accounts) != 1 || rep.Accounts[0].Key != "instagram:lhassan" || len(rep.Accounts[0].Evidence) != 1 {
		t.Fatalf("accounts: %+v", rep.Accounts)
	}
	fields := map[string]bool{}
	for _, c := range rep.Accounts[0].Changes {
		fields[c.Field] = true
	}
	if !fields["name"] || !fields["bio"] {
		t.Errorf("changes %+v", rep.Accounts[0].Changes)
	}
	var onTimeline bool
	for _, ev := range rep.Timeline {
		onTimeline = onTimeline || strings.Contains(ev.Event, "profile changed: bio")
	}
	if !onTimeline {
		t.Errorf("timeline %+v", rep.Timeline)
	}
	// the history file now holds this reading
	if _, n := history.Open(path).Observe("instagram:lhassan", history.Snapshot{At: time.Now().Add(48 * time.Hour), Name: "Layla Hassan", Bio: "Security engineer"}); n != 2 {
		t.Errorf("the reading should be kept: %d", n)
	}
}

// Two accounts that name each other are correlated, with weights, sources and a caveat, and appear as linked entities.
func TestCorrelationStage(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	ev := func(u string) []models.Evidence {
		return []models.Evidence{{Kind: "page", URL: u, FetchedAt: time.Now().UTC(), Status: 200, Access: "ok", SHA256: u, Module: "cards"}}
	}
	e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }, run: func(_ models.Target, emit func(models.Finding)) {
		emit(models.Finding{Source: "Instagram profile card", Status: models.StatusFound, Evidence: ev("https://www.instagram.com/lhassan/"),
			Record: &models.Record{Platform: "Instagram", URL: "https://www.instagram.com/lhassan/", Name: "Layla Hassan", Bio: "github: layla-h", Usernames: []string{"instagram:lhassan"}}})
		emit(models.Finding{Source: "GitHub profile card", Status: models.StatusFound, Evidence: ev("https://github.com/layla-h"),
			Record: &models.Record{Platform: "GitHub", URL: "https://github.com/layla-h", Name: "Layla H", Bio: "also on instagram: lhassan", Usernames: []string{"github:layla-h"}}})
		emit(models.Finding{Source: "Reddit profile card", Status: models.StatusFound, Evidence: ev("https://www.reddit.com/user/zed"),
			Record: &models.Record{Platform: "Reddit", URL: "https://www.reddit.com/user/zed", Name: "Zed Nobody", Usernames: []string{"reddit:zed"}}})
	}})
	rep, err := e.Run(context.Background(), models.Target{Username: "lhassan"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Accounts) != 3 || len(rep.Correlations) != 1 {
		t.Fatalf("accounts %d correlations %+v", len(rep.Accounts), rep.Correlations)
	}
	c0 := rep.Correlations[0]
	if c0.Verdict != "same" || c0.Caveat == "" || len(c0.Signals) == 0 || c0.Signals[0].Source == "" || c0.Signals[0].Reason == "" {
		t.Errorf("%+v", c0)
	}
	var corr, ents bool
	for _, f := range rep.Findings {
		if f.Category == "correlation" {
			corr = len(f.Entities) == 2 && f.Entities[0].Type == models.EntAccount && strings.Contains(f.Details["note"], "not proof")
		}
	}
	for _, en := range rep.Entities {
		ents = ents || (en.Type == models.EntAccount && en.Value == "github:layla-h")
	}
	if !corr || !ents {
		t.Errorf("the correlation must be a finding with account entities (%v) that reach the entity list (%v)", corr, ents)
	}
}

// The access result of a page that gave no finding (an error, a sign-in page) is still evidence, with an id.
func TestEvidenceOfUnkeptFindingsIsKept(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }, run: func(_ models.Target, emit func(models.Finding)) {
		emit(models.Finding{Source: "Facebook profile card", Status: models.StatusError, Details: map[string]string{"error": "sign-in page"},
			Evidence: []models.Evidence{{Kind: "page", URL: "https://www.facebook.com/x", FetchedAt: time.Now().UTC(), Status: 200, Access: "sign_in", SHA256: "h1"}}})
		emit(models.Finding{Source: "Medium profile card", Status: models.StatusNotFound,
			Evidence: []models.Evidence{{Kind: "page", URL: "https://medium.com/@x", FetchedAt: time.Now().UTC(), Status: 404, Access: "not_found"}}})
	}})
	rep, err := e.Run(context.Background(), models.Target{Username: "x"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ev := range rep.Evidence {
		if ev.ID == "" {
			t.Errorf("an evidence item without an id: %+v", ev)
		}
		got[ev.URL] = ev.Access
	}
	if got["https://www.facebook.com/x"] != "sign_in" || got["https://medium.com/@x"] != "not_found" {
		t.Errorf("%+v", rep.Evidence)
	}
}

func TestEmailPatternStageReportsThePatternOnly(t *testing.T) {
	rep := &models.Report{Target: models.Target{FullName: "Nour Khaled", Domain: "acme.example"},
		Entities: []models.Entity{{Type: models.EntEmail, Value: "layla.hassan@acme.example"}, {Type: models.EntEmail, Value: "omar.said@acme.example"}, {Type: models.EntName, Value: "Layla Hassan"}, {Type: models.EntName, Value: "Omar Said"}}}
	New(Config{}, nil).emailPatternStage(rep)
	if len(rep.Findings) != 1 || rep.Findings[0].Details["pattern"] != "first.last@acme.example" || !strings.Contains(rep.Findings[0].Details["address to check for Nour Khaled"], "nour.khaled@acme.example (derived, not verified)") {
		t.Fatalf("%+v", rep.Findings)
	}
	rep2 := &models.Report{Target: models.Target{Domain: "acme.example"}, Entities: []models.Entity{{Type: models.EntEmail, Value: "info@acme.example"}}}
	New(Config{}, nil).emailPatternStage(rep2)
	if len(rep2.Findings) != 0 {
		t.Fatal("no known names: nothing to report")
	}
}

func TestWeakSeed(t *testing.T) {
	cases := []struct {
		t    models.Target
		want bool
	}{
		{models.Target{Username: "Seif"}, true},
		{models.Target{Username: "username"}, true},
		{models.Target{Username: "seif", FullName: "Seif Alsayed"}, false},
		{models.Target{Username: "seif", Email: "a@b.org"}, false},
		{models.Target{Username: "somerareuser2210"}, false},
		{models.Target{Domain: "example.org"}, false},
	}
	for _, c := range cases {
		if got := weakSeed(c.t); got != c.want {
			t.Errorf("weakSeed(%+v) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestHandleDomain(t *testing.T) {
	tg := models.Target{Username: "sudosoc", Alias: "seif.s"}
	for d, want := range map[string]bool{
		"sudosoc.com": true, "www.sudosoc.com": true, "sudosoc.co.uk": true, "sudosoc-labs.io": true, "mail.sudosoc.com": true,
		"gmail.com": false, "example.org": false, "soc.com": false, "sudo.com": false, "notsudosoc.com": true, "seif.com": false, "x": false,
	} {
		if got := handleDomain(d, tg); got != want {
			t.Errorf("handleDomain(%q) = %v, want %v", d, got, want)
		}
	}
	if handleDomain("abc.com", models.Target{Username: "abc"}) {
		t.Error("a 3-letter handle is too short to tie a domain to it")
	}
}

// P4: ceo@sudosoc.com was found (not confirmed) next to several candidates, and the domain sudosoc.com was never checked
// because nothing is followed while the candidates are ambiguous. A domain named after the handle is followed as a lead; the
// people-derived leads stay held back and are offered.
func TestHandleNamedDomainIsFollowedAsALeadWhileAmbiguous(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	mk := func(src, name, email string, strong bool) models.Finding {
		d := map[string]string{"handle": "sudosoc", "public email": email, "name": name}
		return models.Finding{Source: src, Category: "profile", Status: models.StatusFound, Confidence: 0.9, Details: d,
			Entities: []models.Entity{{Type: models.EntEmail, Value: email, Strong: strong}}}
	}
	dom := &fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" },
		run: func(t models.Target, emit func(models.Finding)) {
			emit(models.Finding{Source: "WHOIS / RDAP", Category: "domain", Status: models.StatusFound, Confidence: 0.9, Details: map[string]string{"domain": t.Domain}})
		}}
	foot := &fake{name: "footprint", can: func(t models.Target) bool { return t.Email != "" }}
	e := New(Config{Pivot: true}, c)
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" },
		run: func(_ models.Target, emit func(models.Finding)) {
			emit(mk("GitHub profile", "Seif Alsayed", "ceo@sudosoc.com", false)) // not confirmed, but its domain is the handle
			emit(mk("npm maintainer", "Sam Other", "sam@other.example", true))
			emit(mk("Docker Hub profile", "Pat Third", "pat@third.example", true))
		}})
	e.Register(dom)
	e.Register(foot)
	rep, err := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(dom.seen) != 1 || dom.seen[0].Domain != "sudosoc.com" {
		t.Fatalf("the domain named after the handle must be checked once: %+v", dom.seen)
	}
	if len(foot.seen) != 0 {
		t.Fatalf("e-mails of ambiguous candidates must not be followed: %+v", foot.seen)
	}
	var labelled bool
	for _, f := range rep.Findings {
		if f.Source == "WHOIS / RDAP" && strings.Contains(f.Details["lead"], "named after the handle") && f.Via == "domain:sudosoc.com" {
			labelled = true
		}
	}
	if !labelled {
		t.Error("what the lead produced must be labelled as a lead")
	}
	var offered bool
	for _, s := range rep.Skipped {
		offered = offered || (strings.HasPrefix(s, "pivot: offered") && strings.Contains(s, "sam@other.example"))
	}
	if !offered {
		t.Errorf("the held-back leads are offered to the operator: %v", rep.Skipped)
	}
}

// activityFinding builds an activity finding the way the collector does, from the days and hours it covers.
func activityFinding(days int, hours []int, last time.Time) models.Finding {
	var h [24]int
	var wk [168]int
	n := 0
	for d := 0; d < days; d++ {
		day := last.AddDate(0, 0, -d)
		for _, hr := range hours {
			h[hr]++
			wk[((int(day.Weekday())+6)%7)*24+hr]++
			n++
		}
	}
	join := func(v []int) string {
		s := make([]string, len(v))
		for i, x := range v {
			s[i] = strconv.Itoa(x)
		}
		return strings.Join(s, ",")
	}
	return models.Finding{Module: "activity", Source: "GitHub activity hours", Category: "activity", Status: models.StatusFound, Confidence: 0.5, Details: map[string]string{
		"handle": "bob", "source": "GitHub", "events": strconv.Itoa(n), "hours_utc": join(h[:]), "week_utc": join(wk[:]),
		"first event": last.AddDate(0, 0, -(days - 1)).Format("2006-01-02"), "last event": last.Format("2006-01-02"), "active days": strconv.Itoa(days)}}
}

// P5: a week of dense activity gave "UTC-10:00" and "silent at weekends". Neither may be claimed from it.
func TestShortActivityWindowGivesNoTimezone(t *testing.T) {
	last := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	rep := &models.Report{Target: models.Target{Username: "bob"}, Findings: []models.Finding{activityFinding(7, []int{8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}, last)}}
	(&Engine{}).locationStage(context.Background(), rep)
	if rep.Geo == nil || rep.Geo.TZ != nil {
		t.Fatalf("no timezone from 7 days: %+v", rep.Geo)
	}
	if !strings.Contains(rep.Geo.TZNote, "not enough data") || !strings.Contains(rep.Geo.TZNote, "77 public events on 7 days") {
		t.Errorf("the note states the sample: %q", rep.Geo.TZNote)
	}
}

func TestLongActivityWindowGivesTheRightOffsetAndAHonestSchedule(t *testing.T) {
	last := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	// awake 08:00-22:00 in Egypt (UTC+2) = 06:00-20:00 UTC, every day for 70 days
	var hrs []int
	for h := 6; h <= 20; h++ {
		hrs = append(hrs, h)
	}
	rep := &models.Report{Target: models.Target{Username: "bob"}, Findings: []models.Finding{activityFinding(70, hrs, last)}}
	(&Engine{}).locationStage(context.Background(), rep)
	tz := rep.Geo.TZ
	if tz == nil || tz.Label != "UTC+02:00" {
		t.Fatalf("UTC+2 expected: %+v", rep.Geo)
	}
	if tz.SpanDays != 70 || tz.ActiveDays != 70 || tz.Events != 70*15 || tz.Confidence <= 0 || tz.Confidence > 0.8 {
		t.Errorf("the estimate carries its sample: %+v", tz)
	}
	var s *models.Schedule
	if p := insights.Build(rep).Persona; p != nil {
		s = p.Schedule
	}
	if s == nil || strings.Contains(s.Pattern, "not judged") {
		t.Fatalf("70 days is enough for a weekday pattern: %+v", s)
	}
}

func TestOneAccountOnOneSiteIsCountedOnce(t *testing.T) {
	mk := func(name string, st models.Status, conf float64) models.Finding {
		return models.Finding{Module: "social", Source: name, Category: "social", Status: st, Confidence: conf,
			URL: "https://peoople.app/en/" + strings.ToLower(strings.Trim(name[strings.Index(name, "(")+1:], ")")) + "/sudosoc/", Details: map[string]string{"username": "sudosoc"}}
	}
	rep := &models.Report{Findings: []models.Finding{
		mk("Peoople (Star)", models.StatusUncertain, 0.3), mk("Peoople (Unicorn)", models.StatusFound, 0.6),
		mk("Peoople (Influencer)", models.StatusUncertain, 0.3), mk("Peoople (Creator)", models.StatusUncertain, 0.3),
		{Module: "social", Source: "GitHub", Status: models.StatusFound, URL: "https://github.com/sudosoc", Details: map[string]string{"username": "sudosoc"}},
	}}
	dedupeSiteFamilies(rep)
	if len(rep.Findings) != 2 {
		t.Fatalf("one Peoople profile and GitHub expected, got %d: %+v", len(rep.Findings), rep.Findings)
	}
	p := rep.Findings[0]
	if p.Source != "Peoople (Unicorn)" || !strings.Contains(p.Details["same profile as"], "Peoople (Star)") {
		t.Errorf("the best definition stays and names the others: %+v", p)
	}
	if len(rep.Hits()) != 2 {
		t.Errorf("every count sees the profile once: %d", len(rep.Hits()))
	}
}

// A domain lead whose collector was not chosen (goal "identify" has no domain collector, and the web UI always sends an
// explicit list) used to vanish without a trace. It is now offered, with the reason and the collector that would follow it.
func TestLeadWithAnUnchosenCollectorIsOfferedNotLost(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	dom := &fake{name: "domain", can: func(t models.Target) bool { return t.Domain != "" }}
	e := New(Config{Pivot: true, Modules: []string{"profiles"}}, c)
	e.Register(&fake{name: "profiles", can: func(t models.Target) bool { return t.Username != "" },
		run: func(_ models.Target, emit func(models.Finding)) {
			emit(models.Finding{Source: "GitHub profile", Category: "profile", Status: models.StatusFound, Confidence: 0.9,
				Details:  map[string]string{"handle": "sudosoc", "public email": "ceo@sudosoc.com", "name": "Seif Alsayed"},
				Entities: []models.Entity{{Type: models.EntEmail, Value: "ceo@sudosoc.com", Strong: false}}})
		}})
	e.Register(dom)
	rep, err := e.Run(context.Background(), models.Target{Username: "sudosoc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(dom.seen) != 0 {
		t.Fatal("a collector the operator did not choose must not run")
	}
	var found bool
	for _, o := range rep.Offers {
		if o.Type == "domain" && o.Value == "sudosoc.com" && o.Collector == "domain" && strings.Contains(o.Why, "not chosen") {
			found = true
		}
	}
	if !found {
		t.Errorf("the handle-named domain must be offered with its reason: %+v", rep.Offers)
	}
}

// A collector that states why it found nothing keeps that finding in the report; plain not-found results are dropped.
func TestWhyNotFindingIsKept(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	e.Register(&fake{name: "devtrace", can: func(models.Target) bool { return true },
		run: func(_ models.Target, emit func(models.Finding)) {
			emit(models.Finding{Source: "plain", Status: models.StatusNotFound})
			emit(models.Finding{Source: "GitHub commit time zone", Status: models.StatusNotFound, Details: map[string]string{"why not": "no pushes"}})
		}})
	rep, err := e.Run(context.Background(), models.Target{Username: "x"})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for _, f := range rep.Findings {
		if f.Source == "plain" {
			t.Error("a plain not_found finding was kept")
		}
		if f.Details["why not"] != "" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the reasoned finding was not kept (%d)", n)
	}
}

// poolFake is a module that works through the shared worker pool.
type poolFake struct {
	name string
	run  func(ctx context.Context, d scanner.Deps, emit func(models.Finding))
}

func (p *poolFake) Name() string              { return p.name }
func (p *poolFake) Description() string       { return "pool " + p.name }
func (p *poolFake) CanRun(models.Target) bool { return true }
func (p *poolFake) Scan(ctx context.Context, _ models.Target, d scanner.Deps, emit func(models.Finding)) error {
	p.run(ctx, d, emit)
	return nil
}

// A collector with thousands of tasks (the username scan) must not keep another collector's single task waiting behind its queue.
func TestACollectorWithManyTasksDoesNotStarveAnother(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{Workers: 4, QueueSize: 400}, c)
	e.Register(&poolFake{name: "flood", run: func(ctx context.Context, d scanner.Deps, emit func(models.Finding)) {
		var wg sync.WaitGroup
		for i := 0; i < 800; i++ {
			wg.Add(1)
			if err := d.Pool.Submit(ctx, func() { defer wg.Done(); time.Sleep(4 * time.Millisecond) }); err != nil {
				wg.Done()
			}
		}
		wg.Wait()
		emit(models.Finding{Source: "flood", Status: models.StatusNotFound})
	}})
	e.Register(&poolFake{name: "quick", run: func(ctx context.Context, d scanner.Deps, emit func(models.Finding)) {
		time.Sleep(100 * time.Millisecond) // the flood has filled its queue by now
		done := make(chan struct{})
		_ = d.Pool.Submit(ctx, func() { close(done) })
		<-done
		emit(models.Finding{Source: "quick", Status: models.StatusNotFound})
	}})
	var mu sync.Mutex
	var quickTook, floodTook time.Duration
	e.OnModule = func(l ModuleLive) {
		if l.State != "done" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch l.Name {
		case "quick":
			quickTook = l.Ended.Sub(l.Started)
		case "flood":
			floodTook = l.Ended.Sub(l.Started)
		}
	}
	if _, err := e.Run(context.Background(), models.Target{Username: "someone"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	// behind a FIFO queue of 400 the quick collector would wait about 400 x 4ms / 4 workers = 400ms after its own 100ms sleep
	if quickTook > 350*time.Millisecond || floodTook < 600*time.Millisecond {
		t.Errorf("quick took %s, flood took %s", quickTook, floodTook)
	}
}

// A Late enricher runs once the people are resolved, sees them, and its findings get evidence ids like the others.
func TestLateEnricherSeesThePeople(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }, run: func(_ models.Target, emit func(models.Finding)) {
		rec := &models.Record{Platform: "Instagram", URL: "https://www.instagram.com/lhassan/", Name: "Layla Hassan", Usernames: []string{"instagram:lhassan"}, Self: true}
		emit(models.Finding{Source: "Instagram profile card", Status: models.StatusFound, Record: rec})
	}})
	sawPeople := -1
	e.AddEnricher(Enricher{Module: "cards", Late: true, Run: func(_ context.Context, _ *httpx.Client, rep *models.Report, emit func(models.Finding)) {
		sawPeople = len(rep.Identities)
		emit(models.Finding{Source: "Old copy", Status: models.StatusFound, Evidence: []models.Evidence{{Kind: "page", URL: "https://web.archive.org/web/2019/x", Access: "ok", FetchedAt: time.Now().UTC()}}})
	}})
	rep, err := e.Run(context.Background(), models.Target{Username: "lhassan"})
	if err != nil {
		t.Fatal(err)
	}
	if sawPeople < 1 {
		t.Fatalf("the Late enricher must run after the people are resolved, saw %d", sawPeople)
	}
	var got *models.Finding
	for i := range rep.Findings {
		if rep.Findings[i].Source == "Old copy" {
			got = &rep.Findings[i]
		}
	}
	if got == nil || got.Module != "cards" || len(got.EvidenceIDs) == 0 {
		t.Fatalf("the late finding is kept with evidence ids: %+v", got)
	}
}

// Posts copied by a Late enricher join the case like the first pass's: the items once each and what was copied from each account.
func TestLatePostsJoinTheCase(t *testing.T) {
	c, _ := httpx.New(httpx.Options{})
	e := New(Config{}, c)
	first := models.Post{Platform: "GitHub", Handle: "lhassan", ID: "1", Time: "2026-11-01T10:00:00Z", Text: "typed account"}
	e.Register(&fake{name: "cards", can: func(models.Target) bool { return true }, run: func(_ models.Target, emit func(models.Finding)) {
		emit(models.Finding{Source: "GitHub public posts", Category: "posts", Status: models.StatusFound, Posts: []models.Post{first}, PostSource: &models.PostSource{Platform: "GitHub", Handle: "lhassan", Count: 1}})
	}})
	e.AddEnricher(Enricher{Module: "cards", Late: true, Run: func(_ context.Context, _ *httpx.Client, _ *models.Report, emit func(models.Finding)) {
		later := models.Post{Platform: "GitLab", Handle: "lhassan", ID: "2", Time: "2026-12-01T10:00:00Z", Text: "found account"}
		emit(models.Finding{Source: "GitLab public posts", Category: "posts", Status: models.StatusFound, Posts: []models.Post{later, first},
			PostSource: &models.PostSource{Platform: "GitLab", Handle: "lhassan", Count: 1, Followed: "https://gitlab.com/lhassan"}})
	}})
	rep, err := e.Run(context.Background(), models.Target{Username: "lhassan"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Posts) != 2 || rep.Posts[0].Platform != "GitLab" {
		t.Fatalf("the late items are added once and in time order: %+v", rep.Posts)
	}
	if len(rep.PostSources) != 2 || rep.PostSources[1].Followed == "" {
		t.Fatalf("what was copied from the found account is listed: %+v", rep.PostSources)
	}
}
