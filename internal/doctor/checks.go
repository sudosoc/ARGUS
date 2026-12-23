// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// A diagnosis check says what is wrong, why it probably is, and what to do. Fixes are suggestions printed for the operator;
// nothing here changes the system.

// Status of one check.
const (
	StatusOK   = "ok"
	StatusWarn = "warn"
	StatusFail = "fail"
	StatusInfo = "info"
)

// Diagnosis is the result of one check.
type Diagnosis struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Env is everything a diagnosis reads from the machine, so tests can fake it.
type Env struct {
	GOOS     string
	Getenv   func(string) string
	ReadFile func(string) ([]byte, error)
	Stat     func(string) (os.FileInfo, error)
	TempDir  func(dir, pattern string) (string, error) // create a private scratch directory inside dir
	Exec     func(ctx context.Context, dir, name string, args ...string) (string, error)
	LookHost func(ctx context.Context, host string) ([]string, error)
	Listen   func(addr string) error // nil error = the address is free
	Free     func(dir string) (uint64, error)
	HTTPGet  func(ctx context.Context, url string) (*http.Response, error)
	Now      func() time.Time

	Version, Commit string // of the running binary
	CasesDir        string
	SettingsDir     string
	CacheDir        string
	WebAddr         string // checked only when set
}

// RealEnv is the environment of this machine.
func RealEnv(version, commit, cases, settings, cache, webAddr string) Env {
	return Env{
		GOOS: runtime.GOOS, Getenv: os.Getenv, ReadFile: os.ReadFile, Stat: os.Stat,
		TempDir: func(dir, p string) (string, error) { return os.MkdirTemp(dir, p) },
		Exec: func(ctx context.Context, dir, name string, args ...string) (string, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			return strings.TrimSpace(string(out)), err
		},
		LookHost: func(ctx context.Context, h string) ([]string, error) { return net.DefaultResolver.LookupHost(ctx, h) },
		Listen: func(addr string) error {
			l, err := net.Listen("tcp", addr)
			if err != nil {
				return err
			}
			return l.Close()
		},
		Free:    freeSpace,
		HTTPGet: realGet,
		Now:     time.Now, Version: version, Commit: commit, CasesDir: cases, SettingsDir: settings, CacheDir: cache, WebAddr: webAddr,
	}
}

// realGet makes one request with certificate verification ON and the proxy from the environment, which is what every ARGUS
// request does. It never relaxes verification: a failure is reported as a diagnosis.
func realGet(ctx context.Context, u string) (*http.Response, error) {
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "argus-doctor")
	return (&http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
}

// RunLocal runs the checks that send nothing anywhere.
func RunLocal(ctx context.Context, e Env) []Diagnosis {
	e = e.withDefaults()
	var out []Diagnosis
	out = append(out, e.checkVersion(ctx)...)
	out = append(out, e.checkGo(ctx)...)
	out = append(out, e.checkToolLock(ctx)...)
	for _, d := range []struct{ id, label, dir string }{
		{"cases", "saved cases folder", e.CasesDir},
		{"settings", "settings folder", e.SettingsDir},
		{"cache", "page cache folder", e.CacheDir},
	} {
		if d.dir == "" {
			continue
		}
		out = append(out, e.checkDir(d.id, d.label, d.dir)...)
	}
	out = append(out, e.checkProxyEnv()...)
	if e.WebAddr != "" {
		out = append(out, e.checkPort(e.WebAddr))
	}
	return out
}

func (e Env) withDefaults() Env {
	if e.Getenv == nil {
		e.Getenv = os.Getenv
	}
	if e.Now == nil {
		e.Now = time.Now
	}
	return e
}

// ------------------------------------------------------------------ version and Go

var goDirective = regexp.MustCompile(`(?m)^go\s+(\d+)\.(\d+)`)

// checkVersion compares the running binary with the source checkout it was installed from.
func (e Env) checkVersion(ctx context.Context) []Diagnosis {
	d := Diagnosis{ID: "version", Title: "ARGUS version " + e.Version}
	if e.Commit != "" {
		d.Title += " (" + e.Commit + ")"
	}
	src := e.sourceDir()
	if src == "" {
		d.Status, d.Detail = StatusInfo, "no source checkout is recorded (install.conf), so the binary cannot be compared with one"
		return []Diagnosis{d}
	}
	if e.Exec == nil {
		d.Status, d.Detail = StatusInfo, "installed from "+src
		return []Diagnosis{d}
	}
	head, err := e.Exec(ctx, src, "git", "rev-parse", "--short=7", "HEAD")
	if err != nil || head == "" {
		d.Status, d.Detail = StatusInfo, "installed from "+src+"; its git state could not be read"
		return []Diagnosis{d}
	}
	d.Detail = "source checkout " + src + " is at " + head
	switch {
	case e.Commit == "":
		d.Status = StatusInfo
		d.Detail += "; this binary carries no commit (a development build), so it cannot be compared"
	case strings.HasPrefix(head, e.Commit) || strings.HasPrefix(e.Commit, head):
		d.Status = StatusOK
	default:
		d.Status = StatusWarn
		d.Detail += fmt.Sprintf(", this binary was built from %s", e.Commit)
		d.Fix = "run ./update.sh in " + src + " (or: argus -update) so the installed program and the checkout agree"
	}
	if st, err := e.Exec(ctx, src, "git", "status", "--porcelain", "--untracked-files=no"); err == nil && st != "" {
		d.Detail += "; the checkout has local changes"
	}
	return []Diagnosis{d}
}

func (e Env) sourceDir() string {
	var paths []string
	if v := e.Getenv("ARGUS_DATA"); v != "" {
		paths = append(paths, filepath.Join(v, "install.conf"))
	}
	if h := e.Getenv("HOME"); h != "" {
		paths = append(paths, filepath.Join(h, ".local", "share", "argus", "install.conf"))
	}
	paths = append(paths, "/usr/local/share/argus/install.conf", "/usr/share/argus/install.conf")
	for _, p := range paths {
		b, err := e.ReadFile(p)
		if err != nil {
			continue
		}
		if src := ParseConf(strings.NewReader(string(b)))["SRC_DIR"]; src != "" {
			return src
		}
	}
	return ""
}

// checkGo reports whether Go (needed only for ./update.sh and building) is at least what go.mod asks for.
func (e Env) checkGo(ctx context.Context) []Diagnosis {
	src := e.sourceDir()
	if src == "" || e.Exec == nil {
		return nil
	}
	d := Diagnosis{ID: "go", Title: "Go toolchain (needed to rebuild after an update)"}
	v, err := e.Exec(ctx, src, "go", "version")
	if err != nil {
		d.Status, d.Detail = StatusWarn, "go was not found on PATH"
		d.Fix = "./update.sh installs a checksum-verified Go into ~/.local/go when it is missing or too old; run it, or install Go from go.dev/dl"
		return []Diagnosis{d}
	}
	d.Detail = v
	want := ""
	if mod, err := e.ReadFile(filepath.Join(src, "go.mod")); err == nil {
		if m := goDirective.FindSubmatch(mod); m != nil {
			want = string(m[1]) + "." + string(m[2])
		}
	}
	have := regexp.MustCompile(`go(\d+)\.(\d+)`).FindStringSubmatch(v)
	if want == "" || have == nil {
		d.Status = StatusOK
		return []Diagnosis{d}
	}
	if cmpVer(have[1]+"."+have[2], want) < 0 {
		d.Status, d.Detail = StatusWarn, fmt.Sprintf("%s is older than go.mod asks for (%s)", v, want)
		d.Fix = "run ./update.sh: it installs the Go version this source needs"
		return []Diagnosis{d}
	}
	d.Status = StatusOK
	return []Diagnosis{d}
}

func cmpVer(a, b string) int {
	var a1, a2, b1, b2 int
	fmt.Sscanf(a, "%d.%d", &a1, &a2)
	fmt.Sscanf(b, "%d.%d", &b1, &b2)
	if a1 != b1 {
		return a1 - b1
	}
	return a2 - b2
}

// ------------------------------------------------------------------ folders

// whereIs describes a place the privacy guarantee (file mode 0600) may not hold.
func (e Env) whereIs(dir string) (kind string) {
	p := filepath.ToSlash(dir)
	if e.GOOS == "windows" {
		return "windows"
	}
	if regexp.MustCompile(`^/mnt/[a-z]/`).MatchString(strings.ToLower(p)+"/") && e.isWSL() {
		return "wsl-windows-drive"
	}
	low := strings.ToLower(p)
	for _, s := range []string{"/onedrive", "/dropbox", "/google drive", "/icloud", "/library/mobile documents"} {
		if strings.Contains(low, s) {
			return "synced"
		}
	}
	if e.ReadFile != nil {
		if b, err := e.ReadFile("/proc/mounts"); err == nil {
			best, fs := "", ""
			for _, line := range strings.Split(string(b), "\n") {
				f := strings.Fields(line)
				if len(f) < 3 {
					continue
				}
				if (p == f[1] || strings.HasPrefix(p, strings.TrimRight(f[1], "/")+"/")) && len(f[1]) > len(best) {
					best, fs = f[1], f[2]
				}
			}
			switch fs {
			case "9p", "drvfs", "cifs", "smb3", "nfs", "nfs4", "vfat", "exfat", "ntfs", "ntfs3", "fuseblk", "fuse.sshfs", "fuse.rclone":
				return "mount:" + fs
			}
		}
	}
	return ""
}

func (e Env) isWSL() bool {
	if e.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	if e.ReadFile != nil {
		if b, err := e.ReadFile("/proc/version"); err == nil {
			return strings.Contains(strings.ToLower(string(b)), "microsoft")
		}
	}
	return false
}

func (e Env) checkDir(id, label, dir string) []Diagnosis {
	d := Diagnosis{ID: id, Title: label + ": " + dir}
	var out []Diagnosis
	st, err := e.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			d.Status, d.Detail = StatusInfo, "does not exist yet; it is created (mode 0700) the first time something is saved"
			if parent := filepath.Dir(dir); parent != dir {
				if _, perr := e.Stat(parent); perr != nil {
					d.Detail += " (its parent folder does not exist either)"
				}
			}
			dir = existingParent(e, dir)
		} else {
			d.Status, d.Detail = StatusFail, err.Error()
			d.Fix = "check the permissions of " + dir + " (ARGUS_CASES / ARGUS_SETTINGS_DIR / -cache-dir choose the place)"
			return []Diagnosis{d}
		}
	} else if !st.IsDir() {
		d.Status, d.Detail = StatusFail, "it is a file, not a folder"
		return []Diagnosis{d}
	}
	// Writable, and are the modes kept? Create a private scratch folder and a 0600 file in it, then read the mode back.
	if e.TempDir != nil {
		tmp, err := e.TempDir(dir, ".argus-doctor-")
		if err != nil {
			d.Status, d.Detail = StatusFail, "cannot write here: "+err.Error()
			d.Fix = "make the folder writable for this account, or point ARGUS_CASES / ARGUS_SETTINGS_DIR elsewhere. A folder owned by root (left by a run with sudo) is the usual cause: sudo chown -R \"$USER\" " + dir
			return []Diagnosis{d}
		}
		defer os.RemoveAll(tmp)
		f := filepath.Join(tmp, "m")
		if err := os.WriteFile(f, []byte("x"), 0o600); err == nil {
			if fi, err := os.Stat(f); err == nil {
				if fi.Mode().Perm()&0o077 != 0 || e.GOOS == "windows" {
					out = append(out, Diagnosis{ID: id + "-modes", Title: label + ": file modes", Status: StatusWarn,
						Detail: fmt.Sprintf("a file created with mode 0600 reads back as %v here, so the \"only this account can read it\" protection is not enforced on this folder", fi.Mode().Perm()),
						Fix:    "use a folder on the Linux file system (for example ~/.local/share/argus), and seal anything you share with argus -bundle-seal"})
				}
			}
		}
	}
	switch k := e.whereIs(dir); {
	case k == "windows":
		d.Status = StatusWarn
		d.Detail = joinSemi(d.Detail, "Windows does not enforce the 0600/0700 modes ARGUS sets: anyone with access to this account or a shared profile can read saved cases")
		d.Fix = "keep the folder in your own profile, use BitLocker, and seal files you share with argus -bundle-seal"
	case k == "wsl-windows-drive":
		d.Status = StatusWarn
		d.Detail = joinSemi(d.Detail, "this folder is on a Windows drive seen from WSL (/mnt/<letter>): file modes (0600) are not enforced there and it is slow for many small files")
		d.Fix = "put it on the Linux side, for example export ARGUS_CASES=~/.local/share/argus/cases"
	case k == "synced":
		d.Status = StatusWarn
		d.Detail = joinSemi(d.Detail, "this folder looks like a cloud-synced folder (OneDrive, Dropbox, iCloud, Google Drive): saved cases would be copied to that service")
		d.Fix = "choose a folder outside the synced area with ARGUS_CASES"
	case strings.HasPrefix(k, "mount:"):
		d.Status = StatusWarn
		d.Detail = joinSemi(d.Detail, "this folder is on a "+strings.TrimPrefix(k, "mount:")+" mount: file modes may not be enforced, and a network share is readable by others")
		d.Fix = "prefer a local Linux folder"
	}
	if d.Status == "" {
		d.Status = StatusOK
		d.Detail = joinSemi(d.Detail, "writable")
	}
	if e.Free != nil {
		if free, err := e.Free(dir); err == nil {
			d.Detail = joinSemi(d.Detail, fmt.Sprintf("%d MB free", free>>20))
			if free < 200<<20 {
				d.Status = StatusWarn
				d.Fix = joinSemi(d.Fix, "free some disk space: a large case can be tens of megabytes")
			}
		}
	}
	return append([]Diagnosis{d}, out...)
}

func existingParent(e Env, dir string) string {
	for i := 0; i < 8; i++ {
		if st, err := e.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
		p := filepath.Dir(dir)
		if p == dir {
			break
		}
		dir = p
	}
	return dir
}

func joinSemi(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}

// ------------------------------------------------------------------ proxy and port

func (e Env) checkProxyEnv() []Diagnosis {
	var out []Diagnosis
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "HTTP_PROXY", "http_proxy"} {
		v := e.Getenv(k)
		if v == "" {
			continue
		}
		d := Diagnosis{ID: "proxy-env", Title: "proxy variable " + k}
		u, err := url.Parse(v)
		switch {
		case err != nil || u.Host == "":
			d.Status, d.Detail = StatusFail, "the value is not a proxy address (expected scheme://host:port)"
			d.Fix = "fix or unset " + k
		case u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h":
			d.Status, d.Detail = StatusWarn, "unsupported scheme "+u.Scheme+"; use http, https, socks5 or socks5h"
		default:
			d.Status = StatusInfo
			d.Detail = "set to " + u.Scheme + "://" + u.Host + " (credentials, if any, are not shown). Go programs read it for ordinary requests; ARGUS's own -proxy flag is separate"
		}
		out = append(out, d)
		break
	}
	return out
}

func (e Env) checkPort(addr string) Diagnosis {
	d := Diagnosis{ID: "web-port", Title: "web UI address " + addr}
	if e.Listen == nil {
		d.Status = StatusInfo
		return d
	}
	if err := e.Listen(addr); err != nil {
		d.Status, d.Detail = StatusFail, err.Error()
		d.Fix = "another program (maybe an earlier argus -web) is using it: pick another port, or scripts/argus-ui.sh picks a free one"
		return d
	}
	d.Status = StatusOK
	d.Detail = "free"
	return d
}

// ------------------------------------------------------------------ network (opt-in)

// NetHosts are the only hosts RunNet contacts, listed so the operator sees them before choosing -net.
var NetHosts = []string{"example.com", "api.github.com"}

// RunNet sends one name lookup per host in NetHosts and one HEAD request to https://api.github.com/. Nothing about any
// investigation is sent.
func RunNet(ctx context.Context, e Env) []Diagnosis {
	e = e.withDefaults()
	var out []Diagnosis
	dns := Diagnosis{ID: "dns", Title: "name resolution"}
	failed := 0
	var lastErr error
	for _, h := range NetHosts {
		if e.LookHost == nil {
			break
		}
		cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		_, err := e.LookHost(cctx, h)
		cancel()
		if err != nil {
			failed++
			lastErr = err
		}
	}
	switch {
	case e.LookHost == nil:
		return nil
	case failed == 0:
		dns.Status, dns.Detail = StatusOK, "the names of "+strings.Join(NetHosts, ", ")+" resolve"
	default:
		dns.Status = StatusFail
		dns.Detail = fmt.Sprintf("%d of %d lookups failed: %v", failed, len(NetHosts), lastErr)
		dns.Fix = dnsFix(e, lastErr)
	}
	out = append(out, dns)
	if dns.Status == StatusFail || e.HTTPGet == nil {
		return out
	}
	hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := e.HTTPGet(hctx, "https://api.github.com/")
	h := Diagnosis{ID: "https", Title: "HTTPS to api.github.com (certificates verified)"}
	if err != nil {
		h.Status, h.Detail, h.Fix = StatusFail, err.Error(), httpsFix(e, err)
		return append(out, h)
	}
	resp.Body.Close()
	h.Status = StatusOK
	h.Detail = fmt.Sprintf("answered HTTP %d", resp.StatusCode)
	if resp.StatusCode == http.StatusProxyAuthRequired {
		h.Status, h.Detail, h.Fix = StatusFail, "the proxy wants a login (HTTP 407)", "put the credentials in the proxy address, or ask the network owner"
	}
	out = append(out, h)
	if date := resp.Header.Get("Date"); date != "" {
		if t, err := http.ParseTime(date); err == nil {
			skew := e.Now().Sub(t)
			if skew < 0 {
				skew = -skew
			}
			c := Diagnosis{ID: "clock", Title: "clock", Status: StatusOK, Detail: fmt.Sprintf("within %s of the server's clock", skew.Round(time.Second))}
			if skew > 2*time.Minute {
				c.Status = StatusWarn
				c.Fix = "set the system time (WSL: sudo hwclock -s, or restart WSL after waking the laptop); certificates and the dates on evidence depend on it"
			}
			out = append(out, c)
		}
	}
	return out
}

func dnsFix(e Env, err error) string {
	msg := "check the network and the resolver in /etc/resolv.conf (or your router's DNS)"
	if e.isWSL() {
		msg = "WSL often loses its resolver after a VPN or sleep: run wsl --shutdown from Windows and reopen; if it persists, in /etc/wsl.conf set [network] generateResolvConf=false and write a nameserver you trust into /etc/resolv.conf (the exact steps depend on your Windows build)"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsTimeout {
		msg = "the resolver did not answer in time. " + msg
	}
	return msg
}

func httpsFix(e Env, err error) string {
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	switch {
	case errors.As(err, &ua):
		return "the certificate is signed by an authority this machine does not trust. A company or school proxy that inspects traffic usually causes this: install its root certificate into the system trust store. ARGUS never turns verification off by itself"
	case errors.As(err, &hn):
		return "the certificate belongs to a different name: a captive portal or an inspecting proxy is answering instead of the site"
	case errors.As(err, &ci):
		return "the certificate is not valid now: check the system clock first"
	case strings.Contains(err.Error(), "proxyconnect"):
		return "the proxy in HTTPS_PROXY/ALL_PROXY refused or did not answer: check the address, or unset it"
	case strings.Contains(err.Error(), "timeout") || strings.Contains(err.Error(), "deadline"):
		return "no answer in time: a firewall may be dropping outbound HTTPS"
	}
	return "see the message above; try curl -I https://api.github.com/ from the same shell"
}

// PrintDiagnoses writes the checks as a readable list; a line with a problem is followed by what to do.
func PrintDiagnoses(w io.Writer, ds []Diagnosis) {
	mark := map[string]string{StatusOK: "[ok]", StatusWarn: "[!] ", StatusFail: "[x] ", StatusInfo: "[i] "}
	for _, d := range ds {
		fmt.Fprintf(w, "%s %s\n", mark[d.Status], d.Title)
		if d.Detail != "" {
			fmt.Fprintf(w, "      %s\n", d.Detail)
		}
		if d.Fix != "" {
			fmt.Fprintf(w, "      fix: %s\n", d.Fix)
		}
	}
}

// Worst is the most serious status in ds (fail, warn, ok).
func Worst(ds []Diagnosis) string {
	w := StatusOK
	for _, d := range ds {
		switch d.Status {
		case StatusFail:
			return StatusFail
		case StatusWarn:
			w = StatusWarn
		}
	}
	return w
}

// ParseLock reads docs/TOOLS.lock: "NAME VERSION" per line, # comments.
func ParseLock(b []byte) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && !strings.HasPrefix(f[0], "#") {
			m[f[0]] = f[1]
		}
	}
	return m
}

// checkToolLock says which go-installed tools are not pinned, and, for pinned ones that are installed, whether the installed
// version is the pinned one (asked with `TOOL -version`, which is how these tools report it; an unreadable answer is "unknown").
func (e Env) checkToolLock(ctx context.Context) []Diagnosis {
	src := e.sourceDir()
	if src == "" {
		return nil
	}
	b, err := e.ReadFile(filepath.Join(src, "docs", "TOOLS.lock"))
	if err != nil {
		return nil
	}
	lock := ParseLock(b)
	var names []string
	for n := range lock {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Diagnosis
	var unpinned []string
	for _, n := range names {
		v := lock[n]
		if v == "latest" {
			unpinned = append(unpinned, n)
			continue
		}
		if e.Exec == nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		got, err := e.Exec(cctx, "", n, "-version")
		cancel()
		d := Diagnosis{ID: "tool-" + n, Title: "tool " + n + " pinned to " + v}
		switch {
		case err != nil && strings.Contains(err.Error(), "executable file not found"):
			continue // not installed: the tools list says so
		case strings.Contains(got, strings.TrimPrefix(v, "v")):
			d.Status = StatusOK
		case err != nil || got == "":
			d.Status, d.Detail = StatusInfo, "installed, but its version could not be read"
		default:
			d.Status, d.Detail = StatusWarn, "the installed version differs from the pin: "+firstLine(got)
			d.Fix = "run ./update.sh (it installs the pinned version)"
		}
		out = append(out, d)
	}
	if len(unpinned) > 0 {
		out = append(out, Diagnosis{ID: "tool-lock", Title: "tools installed at their newest release", Status: StatusInfo,
			Detail: strings.Join(unpinned, ", ") + " are \"latest\" in docs/TOOLS.lock: a new upstream release reaches this machine at the next update",
			Fix:    "review a release and write its tag into docs/TOOLS.lock to pin it"})
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
