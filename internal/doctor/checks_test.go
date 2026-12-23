// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package doctor

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeEnv(t *testing.T) Env {
	t.Helper()
	files := map[string]string{}
	return Env{
		GOOS:   "linux",
		Getenv: func(string) string { return "" },
		ReadFile: func(p string) ([]byte, error) {
			if v, ok := files[p]; ok {
				return []byte(v), nil
			}
			return nil, os.ErrNotExist
		},
		Stat:    os.Stat,
		TempDir: func(dir, p string) (string, error) { return os.MkdirTemp(dir, p) },
		Now:     time.Now,
	}
}

func find(ds []Diagnosis, id string) *Diagnosis {
	for i := range ds {
		if ds[i].ID == id {
			return &ds[i]
		}
	}
	return nil
}

func TestVersionMismatchAgainstCheckout(t *testing.T) {
	e := fakeEnv(t)
	e.Version, e.Commit = "0.9.3", "abc1234"
	files := map[string]string{"/home/u/.local/share/argus/install.conf": "SRC_DIR=/home/u/argus\n", "/home/u/argus/go.mod": "module x\n\ngo 1.26\n"}
	e.Getenv = func(k string) string {
		if k == "HOME" {
			return "/home/u"
		}
		return ""
	}
	e.ReadFile = func(p string) ([]byte, error) {
		if v, ok := files[p]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
	head := "def5678"
	e.Exec = func(_ context.Context, _ string, name string, args ...string) (string, error) {
		switch {
		case name == "git" && args[0] == "rev-parse":
			return head, nil
		case name == "git":
			return "", nil
		case name == "go":
			return "go version go1.22.1 linux/amd64", nil
		}
		return "", errors.New("?")
	}
	ds := RunLocal(context.Background(), e)
	v := find(ds, "version")
	if v == nil || v.Status != StatusWarn || !strings.Contains(v.Fix, "update.sh") {
		t.Fatalf("version: %+v", v)
	}
	g := find(ds, "go")
	if g == nil || g.Status != StatusWarn || !strings.Contains(g.Detail, "older") {
		t.Fatalf("go: %+v", g)
	}
	head = "abc1234" // the checkout and the binary agree
	e.Exec = func(_ context.Context, _ string, name string, args ...string) (string, error) {
		if name == "go" {
			return "go version go1.26.0 linux/amd64", nil
		}
		return head, nil
	}
	ds = RunLocal(context.Background(), e)
	if v := find(ds, "version"); v.Status != StatusOK {
		t.Fatalf("%+v", v)
	}
	if g := find(ds, "go"); g.Status != StatusOK {
		t.Fatalf("%+v", g)
	}
}

func TestWSLWindowsDriveAndModes(t *testing.T) {
	e := fakeEnv(t)
	e.Getenv = func(k string) string {
		if k == "WSL_DISTRO_NAME" {
			return "Ubuntu"
		}
		return ""
	}
	dir := t.TempDir()
	if k := e.whereIs("/mnt/c/Users/me/argus/cases"); k != "wsl-windows-drive" {
		t.Fatalf("kind %q", k)
	}
	if k := e.whereIs(dir); k != "" {
		t.Fatalf("a local folder must not be flagged: %q", k)
	}
	e.CasesDir = dir
	ds := RunLocal(context.Background(), e)
	if d := find(ds, "cases"); d == nil || d.Status != StatusOK || !strings.Contains(d.Detail, "writable") {
		t.Fatalf("%+v", d)
	}
	if find(ds, "cases-modes") != nil {
		t.Fatal("a normal Linux folder keeps 0600")
	}
	// Windows says the modes are not enforced.
	e.GOOS = "windows"
	ds = RunLocal(context.Background(), e)
	if d := find(ds, "cases"); d.Status != StatusWarn || !strings.Contains(d.Detail, "Windows") {
		t.Fatalf("%+v", d)
	}
	if find(ds, "cases-modes") == nil {
		t.Fatal("expected the mode warning on Windows")
	}
	// a cloud-synced folder
	e.GOOS = "linux"
	if k := e.whereIs("/home/me/OneDrive/argus"); k != "synced" {
		t.Fatalf("%q", k)
	}
	// a mount type from /proc/mounts
	e.ReadFile = func(p string) ([]byte, error) {
		if p == "/proc/mounts" {
			return []byte("rootfs / ext4 rw 0 0\nC:\\134 /mnt/c 9p rw 0 0\n//srv/share /srv/share cifs rw 0 0\n"), nil
		}
		return nil, os.ErrNotExist
	}
	if k := e.whereIs("/srv/share/cases"); k != "mount:cifs" {
		t.Fatalf("%q", k)
	}
}

func TestUnwritableAndMissingDirs(t *testing.T) {
	e := fakeEnv(t)
	if os.Geteuid() != 0 {
		ro := filepath.Join(t.TempDir(), "ro")
		_ = os.Mkdir(ro, 0o500)
		e.CasesDir = ro
		d := find(RunLocal(context.Background(), e), "cases")
		if d.Status != StatusFail || !strings.Contains(d.Fix, "chown") {
			t.Fatalf("%+v", d)
		}
	}
	e.CasesDir = filepath.Join(t.TempDir(), "not", "yet")
	d := find(RunLocal(context.Background(), e), "cases")
	if d.Status != StatusInfo && d.Status != StatusOK {
		t.Fatalf("a missing folder is created on first save, not an error: %+v", d)
	}
	if entries, _ := os.ReadDir(filepath.Dir(filepath.Dir(e.CasesDir))); len(entries) != 0 {
		t.Fatal("the check must not create the folder")
	}
}

func TestProxyEnv(t *testing.T) {
	e := fakeEnv(t)
	e.Getenv = func(k string) string {
		if k == "HTTPS_PROXY" {
			return "not a proxy"
		}
		return ""
	}
	if d := find(RunLocal(context.Background(), e), "proxy-env"); d == nil || d.Status != StatusFail {
		t.Fatalf("%+v", d)
	}
	e.Getenv = func(k string) string {
		if k == "HTTPS_PROXY" {
			return "http://user:secret@10.0.0.2:3128"
		}
		return ""
	}
	d := find(RunLocal(context.Background(), e), "proxy-env")
	if d.Status != StatusInfo || strings.Contains(d.Detail, "secret") || !strings.Contains(d.Detail, "10.0.0.2:3128") {
		t.Fatalf("credentials must never be printed: %+v", d)
	}
}

func TestPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	e := RealEnv("v", "", "", "", "", l.Addr().String())
	d := find(RunLocal(context.Background(), e), "web-port")
	if d == nil || d.Status != StatusFail {
		t.Fatalf("%+v", d)
	}
}

func TestNetDNSFailureOnWSL(t *testing.T) {
	e := fakeEnv(t)
	e.Getenv = func(k string) string {
		if k == "WSL_DISTRO_NAME" {
			return "Ubuntu"
		}
		return ""
	}
	e.LookHost = func(context.Context, string) ([]string, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "api.github.com", Server: "172.20.0.1"}
	}
	ds := RunNet(context.Background(), e)
	d := find(ds, "dns")
	if d == nil || d.Status != StatusFail || !strings.Contains(d.Fix, "wsl") || find(ds, "https") != nil {
		t.Fatalf("%+v", ds)
	}
}

func TestNetHTTPSDiagnosesCertificateAndClock(t *testing.T) {
	e := fakeEnv(t)
	e.LookHost = func(context.Context, string) ([]string, error) { return []string{"1.2.3.4"}, nil }
	e.HTTPGet = func(context.Context, string) (*http.Response, error) {
		return nil, fmt.Errorf("Head https://api.github.com/: tls: failed to verify certificate: %w", x509.UnknownAuthorityError{})
	}
	ds := RunNet(context.Background(), e)
	if d := find(ds, "https"); d == nil || d.Status != StatusFail || !strings.Contains(d.Fix, "never turns verification off") {
		t.Fatalf("%+v", ds)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
	}))
	defer srv.Close()
	e.HTTPGet = func(ctx context.Context, _ string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodHead, srv.URL, nil)
		return http.DefaultClient.Do(req)
	}
	ds = RunNet(context.Background(), e)
	if c := find(ds, "clock"); c == nil || c.Status != StatusWarn {
		t.Fatalf("an hour of skew must warn: %+v", ds)
	}
	if find(ds, "https").Status != StatusOK {
		t.Fatal("https")
	}
	var b bytes.Buffer
	PrintDiagnoses(&b, ds)
	if !strings.Contains(b.String(), "fix:") || Worst(ds) != StatusWarn {
		t.Fatal(b.String())
	}
}

func TestToolLock(t *testing.T) {
	m := ParseLock([]byte("# c\nsubfinder latest\ndnsx v1.2.3\n\nbad\n"))
	if m["subfinder"] != "latest" || m["dnsx"] != "v1.2.3" || len(m) != 2 {
		t.Fatalf("%v", m)
	}
	e := fakeEnv(t)
	e.Getenv = func(k string) string {
		if k == "HOME" {
			return "/h"
		}
		return ""
	}
	e.ReadFile = func(p string) ([]byte, error) {
		switch p {
		case "/h/.local/share/argus/install.conf":
			return []byte("SRC_DIR=/h/src\n"), nil
		case "/h/src/docs/TOOLS.lock":
			return []byte("subfinder latest\ndnsx v1.2.3\nkatana v9.9.9\n"), nil
		}
		return nil, os.ErrNotExist
	}
	e.Exec = func(_ context.Context, _ string, name string, args ...string) (string, error) {
		switch name {
		case "dnsx":
			return "Current Version: v1.2.0", nil
		case "katana":
			return "", errors.New("exec: \"katana\": executable file not found in $PATH")
		}
		return "", errors.New("?")
	}
	ds := e.checkToolLock(context.Background())
	if d := find(ds, "tool-dnsx"); d == nil || d.Status != StatusWarn {
		t.Fatalf("%+v", ds)
	}
	if find(ds, "tool-katana") != nil {
		t.Fatal("a missing tool is the tools list's business")
	}
	if d := find(ds, "tool-lock"); d == nil || !strings.Contains(d.Detail, "subfinder") {
		t.Fatalf("%+v", ds)
	}
}
