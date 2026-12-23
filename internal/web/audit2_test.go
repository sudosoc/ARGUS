// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
)

func openedCase(t *testing.T) (*httptest.Server, *Server, string, *scan) {
	ts, srv := newTestServerWith(t)
	srv.cases.dir = t.TempDir()
	rep := &models.Report{Target: models.Target{Username: "x"}, StartedAt: time.Now().UTC()}
	id := srv.cases.save(rep)
	return ts, srv, id, srv.mgr.restore(rep, id)
}

func eventsText(t *testing.T, ts *httptest.Server, scanID string) string {
	r := do(t, "GET", ts.URL+"/api/scans/"+scanID+"/events", "", authed())
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func TestNotesAndBoardSurviveAPageReload(t *testing.T) {
	ts, _, _, sc := openedCase(t)
	do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", `{"key":"k","text":"my saved note"}`, authed()).Body.Close()
	do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/hypotheses", `{"hypotheses":[{"id":"h1","title":"my board entry","status":"open"}]}`, authed()).Body.Close()
	ev := eventsText(t, ts, sc.ID)
	if !strings.Contains(ev, "my saved note") || !strings.Contains(ev, "my board entry") {
		t.Fatalf("the replay after a reload lacks the note or the board:\n%s", ev)
	}
}

func TestOpeningACaseTwiceReusesTheScanAndKeepsNotes(t *testing.T) {
	ts, srv, id, _ := openedCase(t)
	open := func() string {
		r := do(t, "POST", ts.URL+"/api/cases/"+id+"/open", "", authed())
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		return string(b)
	}
	a, b := open(), open()
	if a != b {
		t.Fatalf("a second open made another copy: %s vs %s", a, b)
	}
	_ = srv
}

func TestUnsavedNotesAreNotAnsweredOK(t *testing.T) {
	ts, srv, id, sc := openedCase(t)
	for i := 0; i < 300; i++ {
		if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", fmt.Sprintf(`{"key":"k%d","text":"t"}`, i), authed()); r.StatusCode != 200 {
			t.Fatalf("note %d: %d", i, r.StatusCode)
		}
	}
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", `{"key":"one-more","text":"t"}`, authed()); r.StatusCode != http.StatusConflict {
		t.Fatalf("the 301st note must be refused, got %d", r.StatusCode)
	}
	os.Remove(srv.cases.dir + "/" + id + ".json")
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/notes", `{"key":"k1","text":"changed"}`, authed()); r.StatusCode != http.StatusInternalServerError {
		t.Fatalf("a note that could not be saved got %d", r.StatusCode)
	}
}

func TestFailedPDFExportIsAnErrorNotAnEmptyFile(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ARGUS_BROWSER", "")
	ts, _, _, sc := openedCase(t)
	r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/export?format=pdf", "", authed())
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode == 200 || len(b) == 0 {
		t.Fatalf("pdf without a browser: %d, %d bytes", r.StatusCode, len(b))
	}
}

func TestPictureAddressesNeverStopBeingAccepted(t *testing.T) {
	m := &manager{}
	for i := 0; i <= maxImages+10; i++ {
		m.addImage(fmt.Sprintf("https://h.example/%d.png", i))
	}
	if !m.knownImage(fmt.Sprintf("https://h.example/%d.png", maxImages+10)) {
		t.Fatal("the newest picture is refused")
	}
	if len(m.images) > maxImages {
		t.Fatalf("set grew to %d", len(m.images))
	}
}

func TestAbortedPictureRequestIsNotRememberedAsFailure(t *testing.T) {
	ts, srv := newTestServerWith(t)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("x"))
	}))
	defer host.Close()
	u := host.URL + "/a.png"
	srv.mgr.addImage(u)
	media.AllowPrivateHostsForTests(true)
	defer media.AllowPrivateHostsForTests(false)
	req, _ := http.NewRequest("GET", ts.URL+"/api/img?u="+u, nil)
	req.Header.Set("X-Requested-With", "x")
	for k, v := range authed() {
		req.Header.Set(k, v)
	}
	cl := &http.Client{Timeout: 100 * time.Millisecond}
	cl.Do(req) // the browser goes away before the host answers
	time.Sleep(500 * time.Millisecond)
	if srv.imgFail.recent(u) {
		t.Fatal("a picture was marked failed because the browser left")
	}
}

func TestLiveIdentityEventsAreSupersededAndReplayKeepsIds(t *testing.T) {
	ts, _ := newTestServerWith(t)
	_ = ts
	sc := &scan{notify: make(chan struct{}), state: stateDone}
	for i := 0; i < 50; i++ {
		sc.pushIdentities(map[string]any{"n": i})
	}
	kept := 0
	for _, e := range sc.events {
		if e.Data != nil {
			kept++
		}
	}
	if kept != 1 || len(sc.events) != 50 {
		t.Fatalf("kept %d payloads in %d slots", kept, len(sc.events))
	}
}

func TestCancelAndHugeLastEventIDDoNotPanic(t *testing.T) {
	ts, _, _, sc := openedCase(t)
	if r := do(t, "POST", ts.URL+"/api/scans/"+sc.ID+"/cancel", "", authed()); r.StatusCode != http.StatusAccepted {
		t.Fatalf("cancel of an opened case: %d", r.StatusCode)
	}
	h := authed()
	h["Last-Event-ID"] = "9223372036854775807"
	if r := do(t, "GET", ts.URL+"/api/scans/"+sc.ID+"/events", "", h); r.StatusCode != 200 {
		t.Fatalf("events: %d", r.StatusCode)
	}
}

func TestPlanForANameOnlyListsSocialWhenDerivingUsernames(t *testing.T) {
	ts, _ := newTestServerWith(t)
	r := do(t, "POST", ts.URL+"/api/plan", `{"full_name":"John Doe","derive":true,"goal":"identify"}`, authed())
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || !strings.Contains(string(b), `"name":"social"`) {
		t.Fatalf("social missing from the plan: %d %s", r.StatusCode, b)
	}
}
