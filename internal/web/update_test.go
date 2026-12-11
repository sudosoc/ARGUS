// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeUpdate is a stand-in for update.sh: --check lists two new commits; --fast prints a few lines, waits until
// the test creates the file "go" (so a test can act while it runs) and exits with the code written in "code".
const fakeUpdate = `#!/usr/bin/env bash
d="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ "$1" == "--check" ]]; then
  if [[ -f "$d/busy" ]]; then echo "[!] another update is already running" >&2; exit 0; fi
  if [[ -f "$d/offline" ]]; then echo "[*] fetching updates..."; echo "[x] cannot reach the remote (network down?)" >&2; exit 1; fi
  printf '\e[1m[*]\e[0m current version: abc1234 (2026-12-01)\n'
  echo "[*] fetching updates..."
  echo "[*] 2 new commit(s):"
  echo "    1111111 Fix the site list"
  echo "    2222222 Add a collector"
  echo "[*] run ./update.sh to install them"
  exit 0
fi
[[ "$1" == "--fast" ]] || { echo "unexpected arguments: $*" >&2; exit 9; }
echo "[*] current version: abc1234"
if [[ -n "${FAKE_SUDO_STEP:-}" ]]; then
  S="sudo"; [[ "${ARGUS_SUDO_ASKPASS:-}" == 1 && -n "${SUDO_ASKPASS:-}" ]] && S="sudo -A"
  if $S true; then echo "[+] privileged step ok ($S)"; else echo "[x] privileged step failed ($S)" >&2; fi
  if [[ -n "${SUDO_ASKPASS:-}" ]]; then echo "$SUDO_ASKPASS" > "$d/askpass-path"; cat "$SUDO_ASKPASS" > "$d/askpass-copy"; fi
  echo "a careless tool printed: ${ARGUS_SUDO_PW:-nothing}"
fi
printf 'progress 10%%\rprogress 100%%\n'
for i in $(seq 1 400); do [[ -f "$d/go" ]] && break; sleep 0.02; done
echo "[!] a warning" >&2
echo "[+] updated abc1234 -> def5678"
exit "$(cat "$d/code" 2>/dev/null || echo 0)"
`

// updateServer is a test server whose updater uses a fake checkout in a temp dir.
func updateServer(t *testing.T, mode string) (string, *Server, string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	ts, s := newTestServerWith(t)
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "update.sh"), []byte(fakeUpdate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(src, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if mode != "" {
		if err := os.WriteFile(filepath.Join(src, ".argus-install.conf"), []byte("MODE="+mode+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.upd.findSource = func() (string, error) { return src, nil }
	s.upd.euid = func() int { return 1000 }
	// Tests never reach the real sudo: by default there is none; fakeSudo installs a stand-in.
	s.upd.lookSudo = func() (string, error) { return "", exec.ErrNotFound }
	s.upd.tmpBase = func() string { return "" }
	return ts.URL, s, src
}

func decode(t *testing.T, r *http.Response) map[string]any {
	t.Helper()
	defer r.Body.Close()
	var m map[string]any
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		t.Fatalf("decode (%d): %v", r.StatusCode, err)
	}
	return m
}

func TestAboutReportsVersionPathsAndUpdate(t *testing.T) {
	url, _, src := updateServer(t, "user")
	r := do(t, "GET", url+"/api/about", "", authed())
	if r.StatusCode != 200 {
		t.Fatalf("about: %d", r.StatusCode)
	}
	m := decode(t, r)
	if m["version"] == "" || m["go"] == "" || m["os"] == "" {
		t.Fatalf("version fields missing: %v", m)
	}
	paths, _ := m["paths"].([]any)
	if len(paths) < 5 {
		t.Fatalf("paths: %v", m["paths"])
	}
	up, _ := m["update"].(map[string]any)
	if up["can_check"] != true || up["can_update"] != true || up["source"] != src || up["mode"] != "user" || up["command"] != "argus -update" {
		t.Fatalf("update status: %v", up)
	}
	if r := do(t, "GET", url+"/api/about", "", nil); r.StatusCode != 401 {
		t.Fatalf("about without the token: %d", r.StatusCode)
	}
}

func TestUpdateUnavailableWithoutCheckout(t *testing.T) {
	url, s, src := updateServer(t, "user")
	s.upd.findSource = func() (string, error) { return "", errors.New("no install.conf") }
	m := decode(t, do(t, "GET", url+"/api/about", "", authed()))
	up := m["update"].(map[string]any)
	if up["can_update"] != false || up["can_check"] != false || !strings.Contains(up["reason"].(string), "No source checkout") {
		t.Fatalf("status without checkout: %v", up)
	}
	for _, p := range []string{"/api/update", "/api/update/check"} {
		if r := do(t, "POST", url+p, "", authed()); r.StatusCode != http.StatusPreconditionFailed {
			t.Fatalf("%s without checkout: %d", p, r.StatusCode)
		}
	}
	// update.sh missing from the recorded checkout
	s.upd.findSource = func() (string, error) { return src, nil }
	if err := os.Remove(filepath.Join(src, "update.sh")); err != nil {
		t.Fatal(err)
	}
	r := do(t, "POST", url+"/api/update", "", authed())
	if r.StatusCode != http.StatusPreconditionFailed || !strings.Contains(decode(t, r)["error"].(string), "update.sh is missing") {
		t.Fatalf("missing update.sh: %d", r.StatusCode)
	}
}

func TestUpdateRefusesSystemInstallWithoutRootOrSudo(t *testing.T) {
	url, s, _ := updateServer(t, "system")
	r := do(t, "POST", url+"/api/update", "", authed())
	if r.StatusCode != http.StatusPreconditionFailed || !strings.Contains(decode(t, r)["error"].(string), "sudo is not installed") {
		t.Fatalf("system install, not root, no sudo: %d", r.StatusCode)
	}
	if up := decode(t, do(t, "GET", url+"/api/about", "", authed()))["update"].(map[string]any); up["sudo"] != "missing" || up["can_update"] != false {
		t.Fatalf("about without sudo: %v", up)
	}
	// Checking needs no administrator rights.
	if r := do(t, "POST", url+"/api/update/check", "", authed()); r.StatusCode != 200 {
		t.Fatalf("check on a system install: %d", r.StatusCode)
	}
	s.upd.euid = func() int { return 0 }
	if st := s.updateState(nil); !st.CanUpdate {
		t.Fatalf("root may update a system install: %+v", st)
	}
}

func TestUpdateEndpointsNeedPostAndCSRF(t *testing.T) {
	url, s, _ := updateServer(t, "user")
	for _, p := range []string{"/api/update", "/api/update/check"} {
		// GET falls through to the static files (404): only POST runs anything
		if r := do(t, "GET", url+p, "", authed()); r.StatusCode < 400 {
			t.Fatalf("GET %s: %d", p, r.StatusCode)
		}
		h := authed()
		delete(h, "X-Requested-With")
		if r := do(t, "POST", url+p, "", h); r.StatusCode != http.StatusForbidden {
			t.Fatalf("POST %s without the CSRF header: %d", p, r.StatusCode)
		}
		h = authed()
		h["Origin"] = "http://evil.example"
		if r := do(t, "POST", url+p, "", h); r.StatusCode != http.StatusForbidden {
			t.Fatalf("POST %s from another origin: %d", p, r.StatusCode)
		}
		if r := do(t, "POST", url+p, "", map[string]string{"X-Requested-With": "argus"}); r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("POST %s without the token: %d", p, r.StatusCode)
		}
	}
	s.upd.mu.Lock()
	started := s.upd.job != nil
	s.upd.mu.Unlock()
	if started {
		t.Fatal("a refused request started an update")
	}
}

func TestUpdateCheckParsesCommits(t *testing.T) {
	url, _, src := updateServer(t, "user")
	r := do(t, "POST", url+"/api/update/check", "", authed())
	if r.StatusCode != 200 {
		t.Fatalf("check: %d", r.StatusCode)
	}
	m := decode(t, r)
	cs, _ := m["commits"].([]any)
	if m["behind"].(float64) != 2 || m["up_to_date"] != false || m["current"] != "abc1234" || len(cs) != 2 {
		t.Fatalf("check result: %v", m)
	}
	if c := cs[1].(map[string]any); c["hash"] != "2222222" || c["title"] != "Add a collector" {
		t.Fatalf("commit: %v", c)
	}
	for _, l := range m["output"].([]any) {
		if strings.Contains(l.(string), "\x1b") {
			t.Fatalf("colour codes left in %q", l)
		}
	}
	// another update holds the lock
	_ = os.WriteFile(filepath.Join(src, "busy"), nil, 0o644)
	if r := do(t, "POST", url+"/api/update/check", "", authed()); r.StatusCode != http.StatusConflict {
		t.Fatalf("check while the scheduled update runs: %d", r.StatusCode)
	}
	os.Remove(filepath.Join(src, "busy"))
	// the remote cannot be reached
	_ = os.WriteFile(filepath.Join(src, "offline"), nil, 0o644)
	r = do(t, "POST", url+"/api/update/check", "", authed())
	if r.StatusCode != http.StatusBadGateway || !strings.Contains(decode(t, r)["error"].(string), "cannot reach the remote") {
		t.Fatalf("offline check: %d", r.StatusCode)
	}
}

func TestUpdateRefusedWhileScanRuns(t *testing.T) {
	url, s, _ := updateServer(t, "user")
	s.mgr.mu.Lock()
	s.mgr.scans["running1"] = &scan{ID: "running1", state: stateRunning}
	s.mgr.mu.Unlock()
	r := do(t, "POST", url+"/api/update", "", authed())
	if r.StatusCode != http.StatusConflict || !strings.Contains(decode(t, r)["error"].(string), "investigation") {
		t.Fatalf("update during a scan: %d", r.StatusCode)
	}
	s.upd.mu.Lock()
	started := s.upd.job != nil
	s.upd.mu.Unlock()
	if started || s.mgr.isUpdating() {
		t.Fatal("a refused update changed the state")
	}
}

// readEvents reads an SSE stream until the "done" event and returns the line events and the done payload.
func readEvents(t *testing.T, body io.Reader) ([]string, map[string]any) {
	t.Helper()
	var lines []string
	sc := bufio.NewScanner(body)
	ev := ""
	for sc.Scan() {
		l := sc.Text()
		switch {
		case strings.HasPrefix(l, "event: "):
			ev = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			data := strings.TrimPrefix(l, "data: ")
			if ev == "line" {
				var s string
				_ = json.Unmarshal([]byte(data), &s)
				lines = append(lines, s)
			} else if ev == "done" {
				var m map[string]any
				_ = json.Unmarshal([]byte(data), &m)
				return lines, m
			}
		}
	}
	t.Fatalf("stream ended without a done event; lines: %q", lines)
	return nil, nil
}

func TestUpdateRunsStreamsAndBlocksScans(t *testing.T) {
	url, s, src := updateServer(t, "user")
	r := do(t, "POST", url+"/api/update", "", authed())
	if r.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d", r.StatusCode)
	}
	r.Body.Close()
	// a second update, a check and a new investigation are all refused while it runs
	if r := do(t, "POST", url+"/api/update", "", authed()); r.StatusCode != http.StatusConflict {
		t.Fatalf("second update: %d", r.StatusCode)
	}
	if r := do(t, "POST", url+"/api/update/check", "", authed()); r.StatusCode != http.StatusConflict {
		t.Fatalf("check during an update: %d", r.StatusCode)
	}
	if r := do(t, "POST", url+"/api/scans", `{"username":"someone"}`, authed()); r.StatusCode != http.StatusConflict {
		t.Fatalf("scan during an update: %d", r.StatusCode)
	}
	m := decode(t, do(t, "GET", url+"/api/about", "", authed()))
	if m["update"].(map[string]any)["running"] != true {
		t.Fatalf("about while running: %v", m["update"])
	}
	_ = os.WriteFile(filepath.Join(src, "go"), nil, 0o644)

	ev := do(t, "GET", url+"/api/update/events", "", authed())
	if ev.StatusCode != 200 || !strings.HasPrefix(ev.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("events: %d %s", ev.StatusCode, ev.Header.Get("Content-Type"))
	}
	lines, done := readEvents(t, ev.Body)
	ev.Body.Close()
	all := strings.Join(lines, "\n")
	for _, want := range []string{"update.sh --fast", "current version: abc1234", "[!] a warning", "updated abc1234 -> def5678"} {
		if !strings.Contains(all, want) {
			t.Fatalf("output lacks %q:\n%s", want, all)
		}
	}
	if !strings.Contains(all, "\nprogress 100%") || strings.Contains(all, "progress 10%\r") {
		t.Fatalf("carriage-return progress not cleaned:\n%s", all)
	}
	if done["ok"] != true || done["code"].(float64) != 0 {
		t.Fatalf("done: %v", done)
	}
	// Reconnecting with Last-Event-ID replays only what came after it.
	h := authed()
	h["Last-Event-ID"] = "2"
	ev = do(t, "GET", url+"/api/update/events", "", h)
	again, _ := readEvents(t, ev.Body)
	ev.Body.Close()
	if len(again) != len(lines)-3 {
		t.Fatalf("resume after 3 lines: got %d of %d", len(again), len(lines))
	}
	// investigations may start again
	deadline := time.Now().Add(3 * time.Second)
	for s.mgr.isUpdating() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s.mgr.isUpdating() {
		t.Fatal("scans still blocked after the update")
	}
}

func TestUpdateReportsFailure(t *testing.T) {
	url, _, src := updateServer(t, "user")
	_ = os.WriteFile(filepath.Join(src, "go"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(src, "code"), []byte("3"), 0o644)
	if r := do(t, "POST", url+"/api/update", "", authed()); r.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d", r.StatusCode)
	}
	ev := do(t, "GET", url+"/api/update/events", "", authed())
	_, done := readEvents(t, ev.Body)
	ev.Body.Close()
	if done["ok"] != false || done["code"].(float64) != 3 {
		t.Fatalf("failed update reported as %v", done)
	}
}

func TestUpdateEventsWithoutUpdate(t *testing.T) {
	url, _, _ := updateServer(t, "user")
	if r := do(t, "GET", url+"/api/update/events", "", authed()); r.StatusCode != http.StatusNotFound {
		t.Fatalf("events with no update: %d", r.StatusCode)
	}
}
