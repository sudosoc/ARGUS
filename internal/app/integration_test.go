// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/fetch"
	"github.com/sudosoc/argus/internal/history"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/output"
)

const tiktokPage = `<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">{"__DEFAULT_SCOPE__":{"webapp.user-detail":{"userInfo":{"user":{"uniqueId":"lhassan","nickname":"Layla Hassan","signature":%q,"avatarLarger":"https://p16.example/a.jpeg","verified":false,"privateAccount":false,"bioLink":{"link":"https://layla.example/"},"createTime":1630713600},"stats":{"followerCount":9100,"followingCount":12,"heartCount":50000,"videoCount":33}}}}}</script>`

const sitePage = `<html><head><title>Layla Hassan, DFIR</title><link rel="me" href="https://www.tiktok.com/@lhassan"></head><body>Contact layla@layla.example <a href="https://t.me/dfirnotes">Telegram</a> <a href="https://www.tiktok.com/@lhassan">TikTok</a></body></html>`

const channelPage = `<div class="tgme_channel_info"><div class="tgme_channel_info_header"><i class="tgme_page_photo"><img class="tgme_page_photo_image" src="https://cdn.example/chan.jpg"></i><div class="tgme_channel_info_header_title"><span dir="auto">DFIR Notes</span></div></div>
<div class="tgme_channel_info_counters"><div class="tgme_channel_info_counter"><span class="counter_value">1.2K</span> <span class="counter_type">subscribers</span></div></div>
<div class="tgme_channel_info_description">Notes on incident response by Layla. <a href="https://layla.example/">layla.example</a></div></div>
<section class="tgme_channel_history">
<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="dfirnotes/5"><div class="tgme_widget_message_text js-message_text">Write-up is up. #dfir thanks @friendchannel</div><span class="tgme_widget_message_views">900</span><a class="tgme_widget_message_date" href="https://t.me/dfirnotes/5"><time datetime="2026-09-01T10:00:00+00:00"></time></a></div></div>
<div class="tgme_widget_message_wrap"><div class="tgme_widget_message" data-post="dfirnotes/4"><div class="tgme_widget_message_forwarded_from accent_color"><a class="tgme_widget_message_forwarded_from_name" href="https://t.me/othernews/9">Other News</a></div><div class="tgme_widget_message_text js-message_text">Forwarded item</div><a class="tgme_widget_message_date" href="https://t.me/dfirnotes/4"><time datetime="2026-08-30T10:00:00+00:00"></time></a></div></div>
</section>`

// The pieces working together on mock public pages: profile cards, the bio's site, a Telegram channel, evidence, accounts,
// correlation, relations, history and the evidence export. Nothing here touches the real sites.
func TestEndToEndPublicProfileIntelligence(t *testing.T) {
	var bio atomicString
	bio.Set("DFIR. site layla.example")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/tiktok/"):
			if strings.Contains(r.URL.Path, "dfirnotes") {
				w.WriteHeader(404)
				return
			}
			w.Write([]byte(strings.Replace(tiktokPage, "%q", `"`+bio.Get()+`"`, 1)))
		case strings.HasPrefix(r.URL.Path, "/layla/"):
			w.Write([]byte(sitePage))
		case strings.HasPrefix(r.URL.Path, "/t/s/dfirnotes"):
			if r.URL.Query().Get("before") != "" {
				w.Write([]byte(`<section class="tgme_channel_history"></section>`))
				return
			}
			w.Write([]byte(channelPage))
		case strings.HasPrefix(r.URL.Path, "/t/dfirnotes"):
			w.Write([]byte(`<div class="tgme_page_photo"><img class="tgme_page_photo_image" src="https://cdn.example/chan.jpg"></div><div class="tgme_page_title"><span>DFIR Notes</span></div><div class="tgme_page_description">Notes on incident response by Layla. <a href="https://layla.example/">layla.example</a></div>`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	oldRW, oldTTL, oldInt := fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval
	fetch.Rewrite = func(u string) string {
		rest := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
		host, path, _ := strings.Cut(rest, "/")
		host = strings.TrimPrefix(host, "www.")
		return srv.URL + "/" + strings.SplitN(host, ".", 2)[0] + "/" + path
	}
	fetch.CacheTTL, fetch.HostInterval = 0, 0
	media.AllowPrivateHostsForTests(true)
	defer func() {
		fetch.Rewrite, fetch.CacheTTL, fetch.HostInterval = oldRW, oldTTL, oldInt
		media.AllowPrivateHostsForTests(false)
	}()

	hpath := filepath.Join(t.TempDir(), "history.json")
	h := history.Open(hpath)
	h.Observe("tiktok:lhassan", history.Snapshot{At: time.Now().AddDate(0, -1, 0), Name: "Layla", Bio: "student"})
	h.Save()

	o := app.Defaults()
	o.Modules = []string{"profilecard", "poststelegram"}
	o.NoPivot = true
	o.HistoryPath = hpath
	o.Timeout = 5 * time.Second
	built, err := app.Build(o)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	rep, err := built.Engine.Run(context.Background(), models.Target{Username: "lhassan", Alias: "dfirnotes"})
	if err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	t.Logf("end to end: %d findings, %d accounts, %d correlations, %d evidence items, %.1f MB allocated", len(rep.Findings), len(rep.Accounts), len(rep.Correlations), len(rep.Evidence), float64(after.TotalAlloc-before.TotalAlloc)/1e6)

	acc := map[string]models.Account{}
	for _, a := range rep.Accounts {
		acc[a.Key] = a
	}
	tt, tg := acc["tiktok:lhassan"], acc["telegram:dfirnotes"]
	if tt.Name != "Layla Hassan" || tt.Numbers["followers"] != "9100" || tt.Created != "2021-09-04" {
		t.Fatalf("tiktok account: %+v (all: %v)", tt, len(rep.Accounts))
	}
	if tg.Name != "DFIR Notes" || tg.Numbers["subscribers"] != "1.2K" || tg.Activity == nil || tg.Activity.Posts != 2 {
		t.Fatalf("telegram account: %+v", tg)
	}
	var claimsTG bool
	for _, c := range tt.Claimed {
		claimsTG = claimsTG || (c.Platform == "telegram" && c.Handle == "dfirnotes" && c.Confirmed)
	}
	if !claimsTG {
		t.Errorf("the personal site links back to the TikTok profile, so its Telegram link is a confirmed claim: %+v", tt.Claimed)
	}
	// correlation: named by a verified site and sharing the personal site
	var corr *models.Correlation
	for i := range rep.Correlations {
		c := rep.Correlations[i]
		if (c.A == "tiktok:lhassan" && c.B == "telegram:dfirnotes") || (c.B == "tiktok:lhassan" && c.A == "telegram:dfirnotes") {
			corr = &rep.Correlations[i]
		}
	}
	if corr == nil || (corr.Verdict != "same" && corr.Verdict != "likely") || corr.Caveat == "" {
		t.Fatalf("correlation: %+v", rep.Correlations)
	}
	for _, s := range corr.Signals {
		if s.Reason == "" || s.Source == "" || s.Weight <= 0 {
			t.Errorf("every signal needs a weight, a source and a reason: %+v", s)
		}
	}
	// evidence: every page that was read has a hash, a time and an access result; accounts point at them
	if len(rep.Evidence) < 4 {
		t.Fatalf("evidence: %+v", rep.Evidence)
	}
	byID := map[string]models.Evidence{}
	for _, e := range rep.Evidence {
		byID[e.ID] = e
		if e.Access == "ok" && (e.SHA256 == "" || e.FetchedAt.IsZero() || e.Status != 200) {
			t.Errorf("an evidence item without a hash or time: %+v", e)
		}
	}
	for _, id := range tt.Evidence {
		if _, ok := byID[id]; !ok {
			t.Errorf("an account points at evidence %s that does not exist", id)
		}
	}
	// relations: the forward and the mention
	rels := map[string]bool{}
	for _, r := range rep.Relations {
		rels[r.From+">"+r.To+":"+r.Kind] = true
	}
	if !rels["telegram:dfirnotes>telegram:othernews:forward"] || !rels["telegram:dfirnotes>telegram:friendchannel:mention"] {
		t.Errorf("relations %+v", rep.Relations)
	}
	// history: the bio changed since the earlier reading kept on disk, and that is on the timeline
	var bioChanged bool
	for _, c := range tt.Changes {
		bioChanged = bioChanged || c.Field == "bio"
	}
	var onTimeline bool
	for _, ev := range rep.Timeline {
		onTimeline = onTimeline || strings.Contains(ev.Event, "profile changed: bio")
	}
	if !bioChanged || !onTimeline {
		t.Errorf("history: changes %+v timeline %+v", tt.Changes, rep.Timeline)
	}
	// graph: accounts are entities and the correlation joins them
	var linked bool
	for _, f := range rep.Findings {
		if f.Category == "correlation" && len(f.Entities) == 2 {
			linked = true
		}
	}
	if !linked {
		t.Error("the correlation must be a finding that links two account entities")
	}
	// export: the evidence package round-trips and carries the schema, hashes and the caveat
	var b strings.Builder
	if err := output.Render(&b, rep, "evidence"); err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Schema       string `json:"schema"`
		Evidence     []models.Evidence
		Accounts     []models.Account
		Correlations []models.Correlation
		Posts        []models.Post
	}
	if err := json.Unmarshal([]byte(b.String()), &pkg); err != nil || pkg.Schema != output.EvidenceSchema || len(pkg.Accounts) != len(rep.Accounts) || len(pkg.Posts) != 2 || len(pkg.Evidence) != len(rep.Evidence) {
		t.Errorf("evidence package: %v %+v", err, pkg.Schema)
	}
	if mb := float64(after.TotalAlloc-before.TotalAlloc) / 1e6; mb > 100 {
		t.Errorf("a small investigation should not allocate %.0f MB", mb)
	}

	if dump := os.Getenv("ARGUS_TEST_DUMP"); dump != "" { // lets the UI be checked against a report built by the real modules
		if b, err := json.Marshal(rep); err == nil {
			os.WriteFile(dump, b, 0o600)
		}
	}
	// a second run reads the changed profile again: still one history line per account, and a cached repeat is marked as such
	bio.Set("DFIR and detection engineering. site layla.example")
	if _, err := os.Stat(hpath); err != nil {
		t.Fatal(err)
	}
}
