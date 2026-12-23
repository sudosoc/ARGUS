// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// Updating a copy installed for the whole system from the web interface.
//
// update.sh runs privileged steps through sudo when the copy was installed for the whole system and the server does not run
// as root. Three cases:
//
//   - sudo works without a password for this account (`sudo -n -k true` succeeds): the update simply runs.
//   - sudo needs a password: the page asks for the password of the account that runs ARGUS, but only when the request comes
//     from this computer (a loopback address, no proxy header), because otherwise the password would cross the network.
//     The password is checked first (`sudo -k`, then `sudo -A -v` through a one-shot helper); a wrong one starts nothing and
//     counts against a limit of updateMaxFails per updateFailWindow. A right one starts update.sh with ARGUS_SUDO_ASKPASS=1,
//     which makes update.sh and install.sh call `sudo -A`: sudo then asks the helper named in SUDO_ASKPASS instead of a terminal.
//   - sudo is missing: the page cannot update; the terminal command is shown.
//
// The helper is a tiny script in a private temporary folder (0700) that prints the password from ARGUS_SUDO_PW, a variable
// set only in the environment of that one child process (and so of its own children; sudo's env_reset keeps it away from
// the commands run as root). The script itself holds no secret. The folder is removed as soon as the check or the update
// ends. The password is never written to disk, logs, the update output (lines that contain it are redacted), the
// notification centre, error messages or the case; the server keeps it as a byte slice and overwrites it once it is no
// longer needed. Copies Go makes on its own (the environment block handed to the new process) cannot be cleared.

const (
	updateMaxFails   = 3                // wrong passwords allowed per window
	updateFailWindow = 10 * time.Minute //
	sudoProbeTTL     = 30 * time.Second // how long "does sudo need a password" is remembered
	sudoCheckLimit   = 45 * time.Second // the password check (sudo waits a moment after a wrong password)
	maxSudoPassword  = 1024             // bytes
	askpassVar       = "ARGUS_SUDO_PW"
)

// sudo states reported to the page.
const (
	sudoRoot         = "root"         // the server runs as root: no sudo needed
	sudoPasswordless = "passwordless" // sudo works without a password
	sudoPassword     = "password"     // sudo needs the account's password
	sudoMissing      = "missing"      // sudo is not installed
)

var (
	errWrongPassword = errors.New("wrong password")
	errNotSudoer     = errors.New("not allowed to use sudo")
	errHelper        = errors.New("the password helper could not be run")
)

// askpassOnce prints the password once: sudo asks again after a wrong password, and the second call ends the check
// instead of counting a second failure. askpassAlways serves every sudo call of one update.
const askpassOnce = `#!/bin/sh
# SUDOSOC ARGUS: hands the password typed on the settings page to sudo -A, once. The password is not in this file.
mkdir "${0%/*}/used" 2>/dev/null || exit 1
printf '%s\n' "$` + askpassVar + `"
`

const askpassAlways = `#!/bin/sh
# SUDOSOC ARGUS: hands the password typed on the settings page to sudo -A during one update. The password is not in this file.
printf '%s\n' "$` + askpassVar + `"
`

// fromThisComputer reports whether a request came straight from a loopback address. A request relayed by a proxy (it
// carries a forwarding header) does not count, because the browser that typed the password may be anywhere.
func fromThisComputer(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// sudoState says how update.sh would get administrator rights. The answer of `sudo -n -k true` is remembered for a short while.
func (u *updater) sudoState(ctx context.Context) (state, path string) {
	if u.euid() == 0 {
		return sudoRoot, ""
	}
	p, err := u.lookSudo()
	if err != nil || p == "" {
		return sudoMissing, ""
	}
	u.mu.Lock()
	if u.probePath == p && time.Since(u.probeAt) < sudoProbeTTL {
		st := u.probeState
		u.mu.Unlock()
		return st, p
	}
	u.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// -k: a credential cached for some other process must not make it look passwordless; -n: never ask.
	cmd := exec.CommandContext(ctx, p, "-n", "-k", "true")
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = updateEnv(), nil, io.Discard, io.Discard
	detach(cmd)
	st := sudoPassword
	if cmd.Run() == nil {
		st = sudoPasswordless
	}
	u.mu.Lock()
	u.probePath, u.probeAt, u.probeState = p, time.Now(), st
	u.mu.Unlock()
	return st, p
}

// failuresLeft drops old failures and says how many wrong passwords may still be tried, and when the oldest one expires.
func (u *updater) failuresLeft(now time.Time) (left int, retry time.Duration) {
	keep := u.fails[:0]
	for _, t := range u.fails {
		if now.Sub(t) < updateFailWindow {
			keep = append(keep, t)
		}
	}
	u.fails = keep
	left = updateMaxFails - len(u.fails)
	if left <= 0 && len(u.fails) > 0 {
		retry = updateFailWindow - now.Sub(u.fails[0])
	}
	return max(left, 0), retry
}

// askpassDir makes a private folder with the helper script. The caller removes the folder.
func (u *updater) askpassDir(script string) (dir, helper string, err error) {
	base := u.tmpBase()
	dir, err = os.MkdirTemp(base, "argus-askpass-")
	if err != nil && base != "" {
		dir, err = os.MkdirTemp("", "argus-askpass-")
	}
	if err != nil {
		return "", "", err
	}
	if err = os.Chmod(dir, 0o700); err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	helper = filepath.Join(dir, "askpass")
	if err = os.WriteFile(helper, []byte(script), 0o700); err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	return dir, helper, nil
}

// defaultTmpBase prefers the per-user runtime folder (memory-backed, private to the user) over the shared temp folder.
func defaultTmpBase() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" && isDir(d) {
		return d
	}
	return ""
}

// secretEnv is "ARGUS_SUDO_PW=<password>" as a string that shares its bytes with buf, so clearing buf clears it too.
// The string must not be used after buf is cleared.
func secretEnv(pw []byte) (env string, buf []byte) {
	buf = make([]byte, 0, len(askpassVar)+1+len(pw))
	buf = append(buf, askpassVar+"="...)
	buf = append(buf, pw...)
	return unsafe.String(unsafe.SliceData(buf), len(buf)), buf
}

// checkSudoPassword asks sudo whether pw is this account's password: `sudo -k` forgets any cached credential, `sudo -A -v`
// validates through the one-shot helper, and a last `sudo -k` drops the credential the check created (so that the next look at
// the state does not mistake it for passwordless sudo). Nothing is installed or changed.
func (u *updater) checkSudoPassword(ctx context.Context, sudo string, pw []byte) error {
	dir, helper, err := u.askpassDir(askpassOnce)
	if err != nil {
		return fmt.Errorf("%w: %v", errHelper, err)
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sudoCheckLimit) // a client that leaves must not hide a wrong password
	defer cancel()
	forget := func() {
		fctx, fcancel := context.WithTimeout(context.Background(), 5*time.Second) // runs after a timeout too
		defer fcancel()
		c := exec.CommandContext(fctx, sudo, "-k")
		c.Env, c.Stdin, c.Stdout, c.Stderr = updateEnv(), nil, io.Discard, io.Discard
		detach(c)
		_ = c.Run()
	}
	forget()
	defer forget()

	env, buf := secretEnv(pw)
	defer clear(buf)
	cmd := exec.CommandContext(ctx, sudo, "-A", "-v")
	cmd.Env = append(updateEnv(), "LC_ALL=C", "LANGUAGE=", "SUDO_ASKPASS="+helper, env)
	var out limitedBuffer
	out.max = 4096
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, &out, &out
	cmd.WaitDelay = 3 * time.Second
	detach(cmd)
	err = cmd.Run()
	clear(buf)
	if err == nil {
		return nil
	}
	msg := strings.ToLower(out.String())
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%w: the check did not finish in time", errHelper)
	case strings.Contains(msg, "not in the sudoers") || strings.Contains(msg, "may not run sudo") || strings.Contains(msg, "not allowed to"):
		return errNotSudoer
	case strings.Contains(msg, "unable to run") || strings.Contains(msg, "no askpass"):
		return errHelper
	}
	return errWrongPassword
}

// readPassword reads {"password": "..."} from the body of an update request into a byte slice, without making string copies
// of the password. An empty or missing body means no password. The caller clears the result.
func readPassword(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	size := 4096
	if r.ContentLength > 0 && r.ContentLength <= 64<<10 {
		size = int(r.ContentLength) + 1
	}
	body := bytes.NewBuffer(make([]byte, 0, size))
	_, err := body.ReadFrom(r.Body)
	raw := body.Bytes()
	defer clear(raw[:cap(raw)])
	if err != nil {
		return nil, errors.New("the request could not be read")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var req struct {
		Password json.RawMessage `json:"password"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, errors.New("the request is not valid JSON")
	}
	defer clear(req.Password)
	if len(req.Password) == 0 || string(req.Password) == "null" {
		return nil, nil
	}
	pw, err := jsonStringBytes(req.Password)
	if err != nil {
		return nil, errors.New("the password must be a JSON string")
	}
	return pw, nil
}

// jsonStringBytes decodes a JSON string literal into bytes (encoding/json would return an immutable string).
func jsonStringBytes(lit []byte) ([]byte, error) {
	if len(lit) < 2 || lit[0] != '"' || lit[len(lit)-1] != '"' {
		return nil, errors.New("not a string")
	}
	in := lit[1 : len(lit)-1]
	out := make([]byte, 0, len(in))
	hex4 := func(b []byte) (rune, bool) {
		if len(b) < 4 {
			return 0, false
		}
		var r rune
		for _, c := range b[:4] {
			r <<= 4
			switch {
			case c >= '0' && c <= '9':
				r |= rune(c - '0')
			case c >= 'a' && c <= 'f':
				r |= rune(c-'a') + 10
			case c >= 'A' && c <= 'F':
				r |= rune(c-'A') + 10
			default:
				return 0, false
			}
		}
		return r, true
	}
	for i := 0; i < len(in); i++ {
		c := in[i]
		if c == '"' || c < 0x20 {
			clear(out)
			return nil, errors.New("bad character")
		}
		if c != '\\' {
			out = append(out, c)
			continue
		}
		i++
		if i >= len(in) {
			clear(out)
			return nil, errors.New("bad escape")
		}
		switch in[i] {
		case '"', '\\', '/':
			out = append(out, in[i])
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			r, ok := hex4(in[i+1:])
			if !ok {
				clear(out)
				return nil, errors.New("bad escape")
			}
			i += 4
			if utf16.IsSurrogate(r) {
				r2, ok := rune(0), false
				if i+2 < len(in) && in[i+1] == '\\' && in[i+2] == 'u' {
					r2, ok = hex4(in[i+3:])
				}
				if ok {
					r = utf16.DecodeRune(r, r2)
					i += 6
				} else {
					r = utf8.RuneError
				}
			}
			out = utf8.AppendRune(out, r)
		default:
			clear(out)
			return nil, errors.New("bad escape")
		}
	}
	return out, nil
}

// passwordProblem says why a password cannot be handed to sudo, or "" when it can.
func passwordProblem(pw []byte) string {
	switch {
	case len(pw) == 0:
		return "Type the password of the account that runs ARGUS on this computer: sudo needs it to install the update for the whole system."
	case len(pw) > maxSudoPassword:
		return "The password is too long."
	case bytes.ContainsAny(pw, "\x00\r\n"):
		return "The password cannot contain line breaks."
	}
	return ""
}

// redactor replaces the password, wherever it shows up in a line of output, with a placeholder.
type redactor struct{ pw []byte }

func (r *redactor) line(s string) string {
	if r == nil || len(r.pw) == 0 || !strings.Contains(s, unsafe.String(unsafe.SliceData(r.pw), len(r.pw))) {
		return s
	}
	return strings.ReplaceAll(s, unsafe.String(unsafe.SliceData(r.pw), len(r.pw)), "[password removed]")
}

func (r *redactor) wipe() {
	if r != nil {
		clear(r.pw)
		r.pw = nil
	}
}
