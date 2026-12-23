// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package social

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// Every site check reports when it started, how long it took and how it ended, for the run timeline; nothing extra is requested.
func TestScanReportsTheTimingOfEverySiteCheck(t *testing.T) {
	oldPause, oldSlow := retryPause, slowCheck
	retryPause, slowCheck = 0, 60*time.Millisecond
	defer func() { retryPause, slowCheck = oldPause, oldSlow }()
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/found/"):
			_, _ = w.Write([]byte("profile-of-user"))
		case strings.HasPrefix(r.URL.Path, "/slow/"):
			time.Sleep(90 * time.Millisecond)
			w.WriteHeader(404)
		case strings.HasPrefix(r.URL.Path, "/limited/"):
			w.WriteHeader(429)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	list := `[{"name":"Found","uri_check":"` + srv.URL + `/found/{account}","e_code":200,"e_string":"profile-of","m_code":404},
	 {"name":"Absent","uri_check":"` + srv.URL + `/absent/{account}","e_code":200,"m_code":404},
	 {"name":"Slow","uri_check":"` + srv.URL + `/slow/{account}","e_code":200,"m_code":404},
	 {"name":"Limited","uri_check":"` + srv.URL + `/limited/{account}","e_code":200,"m_code":404}]`
	path := filepath.Join(t.TempDir(), "sites.json")
	_ = os.WriteFile(path, []byte(list), 0o600)
	sm, err := New(Config{SitesFile: path})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := httpx.New(httpx.Options{Retries: 0})
	// The 429 from the rate-limited site makes the host governor space out later requests to the (shared loopback) host,
	// on purpose; that politeness would delay the other checks by seconds and make their timings arbitrary here.
	c.Gov.SetBudget(time.Nanosecond)
	p := pool.New(4, 4)
	defer p.Close()

	// without a Timing hook nothing changes and nothing is recorded
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, scanner.Deps{HTTP: c, Pool: p}, func(models.Finding) {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	withoutHook := requests
	requests = 0
	mu.Unlock()

	var times []models.SiteTime
	var tmu sync.Mutex
	deps := scanner.Deps{HTTP: c, Pool: p, Timing: func(st models.SiteTime) { tmu.Lock(); times = append(times, st); tmu.Unlock() }}
	if err := sm.Scan(context.Background(), models.Target{Username: "bob"}, deps, func(models.Finding) {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if requests != withoutHook {
		t.Errorf("timing must cost no request: %d with the hook, %d without", requests, withoutHook)
	}
	mu.Unlock()

	first := map[string]models.SiteTime{}
	retried := map[string]models.SiteTime{}
	for _, st := range times {
		if st.User != "" {
			t.Errorf("one username: the user is not repeated on every check: %+v", st)
		}
		if st.StartMS < 0 || st.MS < 0 {
			t.Errorf("negative time: %+v", st)
		}
		if st.Retry {
			retried[st.Site] = st
		} else {
			first[st.Site] = st
		}
	}
	if len(first) != 4 {
		t.Fatalf("want one first-pass timing per site, got %+v", times)
	}
	if f := first["Found"]; f.Outcome != models.OutcomeOK || !f.Hit {
		t.Errorf("found: %+v", f)
	}
	if f := first["Absent"]; f.Outcome != models.OutcomeOK || f.Hit {
		t.Errorf("absent: %+v", f)
	}
	if f := first["Slow"]; f.Outcome != models.OutcomeSlow || f.MS < 60 {
		t.Errorf("slow: %+v", f)
	}
	if f := first["Limited"]; f.Outcome != models.OutcomeBlocked {
		t.Errorf("rate limited: %+v", f)
	}
	if r, ok := retried["Limited"]; !ok || r.Outcome != models.OutcomeBlocked {
		t.Errorf("the second look at a rate-limited site is timed too: %+v", retried)
	}
	if _, ok := retried["Found"]; ok {
		t.Errorf("only transient failures are asked again: %+v", retried)
	}
}

func TestOutcomeNames(t *testing.T) {
	for o, want := range map[byte]string{outFine: "ok", outSlow: "slow", outError: "error", outTimeout: "timeout", outBlocked: "blocked", 'x': "ok"} {
		if got := outcomeName(o); got != want {
			t.Errorf("outcomeName(%q) = %q, want %q", o, got, want)
		}
	}
}
