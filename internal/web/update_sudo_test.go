// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSudoScript stands in for sudo; the real one is never run by these tests. Its state lives in $FAKE_SUDO_DIR:
// "password" is the account's password, "nopass" makes it passwordless, "notsudoer" refuses the account, every call is
// appended to "calls" and every wrong password to "failures". Like sudo, it asks again after a wrong password (up to three
// times) and gives up when the helper prints nothing.
const fakeSudoScript = `#!/usr/bin/env bash
d="${FAKE_SUDO_DIR:?}"
echo "$*" >> "$d/calls"
n=0 A=0 v=0
while [[ $# -gt 0 ]]; do case "$1" in -n) n=1 ;; -A) A=1 ;; -v) v=1 ;; -k) ;; -*) ;; *) break ;; esac; shift; done
if [[ $# -eq 0 && $v -eq 0 ]]; then exit 0; fi
if [[ ! -f "$d/nopass" ]]; then
  if [[ $n -eq 1 ]]; then echo "sudo: a password is required" >&2; exit 1; fi
  if [[ $A -eq 0 ]]; then echo "sudo: a terminal is required to read the password" >&2; exit 1; fi
  if [[ -f "$d/notsudoer" ]]; then echo "tester is not in the sudoers file." >&2; exit 1; fi
  ok=0
  for try in 1 2 3; do
    got="$("$SUDO_ASKPASS" "[sudo] password for tester: ")" || { echo "sudo: no password was provided" >&2; exit 1; }
    if [[ "$got" == "$(cat "$d/password")" ]]; then ok=1; break; fi
    echo "Sorry, try again." >&2
    echo x >> "$d/failures"
  done
  [[ $ok -eq 1 ]] || { echo "sudo: 3 incorrect password attempts" >&2; exit 1; }
fi
[[ $v -eq 1 ]] && exit 0
exec "$@"
`

const testPassword = `c0rrect horse "battery" \ staple`

// fakeSudo puts the stand-in first on PATH and points the updater at it. It returns its state folder.
func fakeSudo(t *testing.T, s *Server) string {
	t.Helper()
	bin, state := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte(fakeSudoScript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "password"), []byte(testPassword), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_SUDO_DIR", state)
	t.Setenv("FAKE_SUDO_STEP", "1")
	s.upd.lookSudo = func() (string, error) { return filepath.Join(bin, "sudo"), nil }
	tmp := t.TempDir()
	s.upd.tmpBase = func() string { return tmp }
	return state
}

func pwBody(pw string) string {
	b, _ := json.Marshal(map[string]string{"password": pw})
	return string(b)
}

func lines(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "\n")
}

// finishUpdate waits for the running update and returns its output and its done event.
func finishUpdate(t *testing.T, url, src string) (string, map[string]any) {
	t.Helper()
	_ = os.WriteFile(filepath.Join(src, "go"), nil, 0o644)
	ev := do(t, "GET", url+"/api/update/events", "", authed())
	defer ev.Body.Close()
	ls, done := readEvents(t, ev.Body)
	return strings.Join(ls, "\n"), done
}

func noJob(t *testing.T, s *Server) {
	t.Helper()
	s.upd.mu.Lock()
	defer s.upd.mu.Unlock()
	if s.upd.job != nil {
		t.Fatal("an update was started")
	}
}

func TestUpdatePasswordlessSudo(t *testing.T) {
	url, s, src := updateServer(t, "system")
	state := fakeSudo(t, s)
	_ = os.WriteFile(filepath.Join(state, "nopass"), nil, 0o644)
	up := decode(t, do(t, "GET", url+"/api/about", "", authed()))["update"].(map[string]any)
	if up["sudo"] != "passwordless" || up["can_update"] != true || up["needs_password"] == true || !strings.Contains(up["note"].(string), "without a password") {
		t.Fatalf("about with passwordless sudo: %v", up)
	}
	if r := do(t, "POST", url+"/api/update", "", authed()); r.StatusCode != http.StatusAccepted {
		t.Fatalf("start: %d %v", r.StatusCode, decode(t, r))
	}
	out, done := finishUpdate(t, url, src)
	if done["ok"] != true || !strings.Contains(out, "[+] privileged step ok (sudo)") {
		t.Fatalf("passwordless update: %v\n%s", done, out)
	}
	if strings.Contains(out, "helper") || fileExists(filepath.Join(src, "askpass-path")) {
		t.Fatalf("a password helper was used without a password:\n%s", out)
	}
}

func TestUpdateWithSudoPassword(t *testing.T) {
	url, s, src := updateServer(t, "system")
	state := fakeSudo(t, s)
	up := decode(t, do(t, "GET", url+"/api/about", "", authed()))["update"].(map[string]any)
	if up["sudo"] != "password" || up["needs_password"] != true || up["password_here"] != true || up["can_update"] != true || up["tries_left"].(float64) != 3 {
		t.Fatalf("about when sudo needs a password: %v", up)
	}
	// no password: refused before sudo is asked anything
	r := do(t, "POST", url+"/api/update", "", authed())
	if r.StatusCode != http.StatusBadRequest || !strings.Contains(decode(t, r)["error"].(string), "Type the password") {
		t.Fatalf("update without the password: %d", r.StatusCode)
	}
	if r := do(t, "POST", url+"/api/update", pwBody("two\nlines"), authed()); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("password with a line break: %d", r.StatusCode)
	}
	noJob(t, s)

	r = do(t, "POST", url+"/api/update", pwBody(testPassword), authed())
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusAccepted {
		t.Fatalf("start with the right password: %d %s", r.StatusCode, body)
	}
	out, done := finishUpdate(t, url, src)
	if done["ok"] != true || !strings.Contains(out, "[+] privileged step ok (sudo -A)") || !strings.Contains(out, "through a helper") {
		t.Fatalf("update with the password: %v\n%s", done, out)
	}
	// the password never shows: not in the output (a tool that printed it is redacted), the responses or the helper file
	if strings.Contains(out, testPassword) || !strings.Contains(out, "a careless tool printed: [password removed]") {
		t.Fatalf("password not redacted from the output:\n%s", out)
	}
	if bytes.Contains(body, []byte("staple")) {
		t.Fatalf("password echoed in the response: %s", body)
	}
	helperCopy, _ := os.ReadFile(filepath.Join(src, "askpass-copy"))
	if len(helperCopy) == 0 || bytes.Contains(helperCopy, []byte("staple")) {
		t.Fatalf("helper script missing or holding the password: %q", helperCopy)
	}
	helper, _ := os.ReadFile(filepath.Join(src, "askpass-path"))
	if dir := filepath.Dir(strings.TrimSpace(string(helper))); dir == "." || fileExists(dir) {
		t.Fatalf("the helper folder %q was not removed", dir)
	}
	m := decode(t, do(t, "GET", url+"/api/about", "", authed()))
	if b, _ := json.Marshal(m); bytes.Contains(b, []byte("staple")) {
		t.Fatalf("password in /api/about: %s", b)
	}
	if lines(filepath.Join(state, "failures")) != 0 {
		t.Fatal("the right password counted as a failure")
	}
	// checked with sudo -k then sudo -A -v before the update, and the credential dropped afterwards
	calls, _ := os.ReadFile(filepath.Join(state, "calls"))
	if !strings.Contains(string(calls), "-k\n-A -v\n-k\n") {
		t.Fatalf("sudo calls: %q", calls)
	}
	if bytes.Contains(calls, []byte("staple")) {
		t.Fatal("the password was passed to sudo as an argument")
	}
}

func TestUpdateWrongSudoPasswordAndLimit(t *testing.T) {
	url, s, src := updateServer(t, "system")
	state := fakeSudo(t, s)
	for i, want := range []float64{2, 1, 0} {
		r := do(t, "POST", url+"/api/update", pwBody("wrong-"+string(rune('a'+i))), authed())
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		if r.StatusCode != http.StatusForbidden || !strings.Contains(m["error"].(string), "did not accept the password") || m["tries_left"] != want {
			t.Fatalf("wrong password %d: %d %s", i+1, r.StatusCode, body)
		}
		if (want == 0) != (m["retry_after"] != nil) {
			t.Fatalf("retry_after on try %d: %s", i+1, body)
		}
		if bytes.Contains(body, []byte("wrong-")) {
			t.Fatalf("the password is in the error: %s", body)
		}
	}
	noJob(t, s)
	// one sudo failure per wrong password: the helper answers once, so sudo does not try the same password three times
	if n := lines(filepath.Join(state, "failures")); n != 3 {
		t.Fatalf("sudo saw %d failures, want 3", n)
	}
	// a fourth try is refused before sudo is asked, even with the right password
	r := do(t, "POST", url+"/api/update", pwBody(testPassword), authed())
	if r.StatusCode != http.StatusTooManyRequests || r.Header.Get("Retry-After") == "" || !strings.Contains(decode(t, r)["error"].(string), "Wait a few minutes") {
		t.Fatalf("fourth try: %d", r.StatusCode)
	}
	if n := lines(filepath.Join(state, "failures")); n != 3 {
		t.Fatalf("the refused try reached sudo (%d failures)", n)
	}
	up := decode(t, do(t, "GET", url+"/api/about", "", authed()))["update"].(map[string]any)
	if up["can_update"] != false || up["retry_after"].(float64) <= 0 {
		t.Fatalf("about after three wrong passwords: %v", up)
	}
	// the window passes
	s.upd.mu.Lock()
	for i := range s.upd.fails {
		s.upd.fails[i] = s.upd.fails[i].Add(-updateFailWindow)
	}
	s.upd.mu.Unlock()
	if r := do(t, "POST", url+"/api/update", pwBody(testPassword), authed()); r.StatusCode != http.StatusAccepted {
		t.Fatalf("after the window: %d", r.StatusCode)
	}
	if out, done := finishUpdate(t, url, src); done["ok"] != true || strings.Contains(out, "staple") {
		t.Fatalf("update after the window: %v\n%s", done, out)
	}
}

func TestUpdateSudoRefusesAccount(t *testing.T) {
	url, s, _ := updateServer(t, "system")
	state := fakeSudo(t, s)
	_ = os.WriteFile(filepath.Join(state, "notsudoer"), nil, 0o644)
	r := do(t, "POST", url+"/api/update", pwBody(testPassword), authed())
	if r.StatusCode != http.StatusForbidden || !strings.Contains(decode(t, r)["error"].(string), "may not run commands as administrator") {
		t.Fatalf("account not in sudoers: %d", r.StatusCode)
	}
	noJob(t, s)
}

func TestUpdatePasswordOnlyFromThisComputer(t *testing.T) {
	_, s, _ := updateServer(t, "system")
	state := fakeSudo(t, s)
	send := func(method, path, body, remote string, extra map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8080"
		req.RemoteAddr = remote
		for k, v := range authed() {
			req.Header.Set(k, v)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		return w
	}
	for _, c := range []struct {
		remote string
		hdr    map[string]string
	}{
		{"192.0.2.7:51000", nil},
		{"[2001:db8::7]:51000", nil},
		{"127.0.0.1:51000", map[string]string{"X-Forwarded-For": "192.0.2.7"}},
		{"127.0.0.1:51000", map[string]string{"Forwarded": "for=192.0.2.7"}},
	} {
		w := send("POST", "/api/update", pwBody(testPassword), c.remote, c.hdr)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "another address") || strings.Contains(w.Body.String(), "staple") {
			t.Fatalf("password from %s %v: %d %s", c.remote, c.hdr, w.Code, w.Body)
		}
		w = send("GET", "/api/about", "", c.remote, c.hdr)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		up := m["update"].(map[string]any)
		if up["password_here"] == true || up["can_update"] != false || up["needs_password"] != true {
			t.Fatalf("about from %s: %v", c.remote, up)
		}
	}
	noJob(t, s)
	if b, _ := os.ReadFile(filepath.Join(state, "calls")); strings.Contains(string(b), "-A") {
		t.Fatalf("a password from another address reached sudo: %q", b)
	}
	// the same request from this computer is accepted
	if w := send("GET", "/api/about", "", "127.0.0.1:51000", nil); !strings.Contains(w.Body.String(), `"password_here":true`) {
		t.Fatalf("about from this computer: %s", w.Body)
	}
}

func TestUpdatePasswordRefusedWhileBusy(t *testing.T) {
	url, s, _ := updateServer(t, "system")
	state := fakeSudo(t, s)
	s.mgr.mu.Lock()
	s.mgr.scans["running1"] = &scan{ID: "running1", state: stateRunning}
	s.mgr.mu.Unlock()
	r := do(t, "POST", url+"/api/update", pwBody(testPassword), authed())
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("update with a password during a scan: %d", r.StatusCode)
	}
	r.Body.Close()
	if b, _ := os.ReadFile(filepath.Join(state, "calls")); strings.Contains(string(b), "-A") {
		t.Fatal("the password was checked although the update could not run")
	}
	noJob(t, s)
}

func TestJSONStringBytes(t *testing.T) {
	for in, want := range map[string]string{
		`"plain"`:       "plain",
		`"a\"b\\c\/d"`:  `a"b\c/d`,
		`"tab\there\n"`: "tab\there\n",
		`"été"`:         "été",
		`"😀 smile"`:     "\U0001F600 smile",
		`"كلمة سر"`:     "كلمة سر",
		`""`:            "",
	} {
		got, err := jsonStringBytes([]byte(in))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q %v", in, got, err)
		}
		var std string
		if json.Unmarshal([]byte(in), &std) != nil || std != want {
			t.Fatalf("%s: encoding/json disagrees: %q", in, std)
		}
	}
	for _, bad := range []string{`plain`, `"open`, `"bad \x escape"`, `"\u12"`, "\"raw\nline\""} {
		if _, err := jsonStringBytes([]byte(bad)); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestSecretEnvSharesTheBuffer(t *testing.T) {
	pw := []byte("s3cret")
	env, buf := secretEnv(pw)
	if env != "ARGUS_SUDO_PW=s3cret" {
		t.Fatalf("env: %q", env)
	}
	clear(buf)
	if strings.Contains(env, "s3cret") {
		t.Fatal("clearing the buffer did not clear the environment entry")
	}
	r := &redactor{pw: []byte("s3cret")}
	if got := r.line("x s3cret y s3cret"); got != "x [password removed] y [password removed]" {
		t.Fatalf("redact: %q", got)
	}
	r.wipe()
	if got := r.line("x s3cret"); got != "x s3cret" || r.pw != nil {
		t.Fatalf("after wipe: %q", got)
	}
	var none *redactor
	if none.line("a") != "a" {
		t.Fatal("nil redactor")
	}
}

// update.sh and install.sh switch to `sudo -A` only when the web interface asks for it.
func TestUpdateScriptsHonourAskpass(t *testing.T) {
	for _, f := range []string{"update.sh", "install.sh"} {
		b, err := os.ReadFile(filepath.Join("..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(`"${ARGUS_SUDO_ASKPASS:-}" == 1`)) || !bytes.Contains(b, []byte(`"sudo -A"`)) {
			t.Fatalf("%s does not honour ARGUS_SUDO_ASKPASS", f)
		}
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
