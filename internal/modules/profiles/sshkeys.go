// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Public SSH keys. GitHub, GitLab, Codeberg and Launchpad publish the public keys an account uses to push code, as plain
// text anyone can read. Only the account's owner can add a key, and a key pair lives on the owner's own machines, so the
// same key on two accounts is one of the strongest links there is between them. Only the SHA256 fingerprint is shown (the
// form `ssh-keygen -l` prints); the key itself and its comment are not kept.

// maxKeys is how many keys of one account are recorded.
const maxKeys = 10

// keyHosts are the places read, in order. Their base addresses are variables so tests can point them at a local server.
var (
	githubKeysBase    = "https://github.com"
	gitlabKeysBase    = "https://gitlab.com"
	codebergKeysBase  = "https://codeberg.org"
	launchpadKeysBase = "https://launchpad.net"
)

type keyHost struct {
	platform string
	page     func(user string) string // the keys list
	profile  func(user string) string // the account's own page
}

func keyHosts() []keyHost {
	return []keyHost{
		{"GitHub", func(u string) string { return githubKeysBase + "/" + esc(u) + ".keys" }, func(u string) string { return "https://github.com/" + u }},
		{"GitLab", func(u string) string { return gitlabKeysBase + "/" + esc(u) + ".keys" }, func(u string) string { return "https://gitlab.com/" + u }},
		{"Codeberg", func(u string) string { return codebergKeysBase + "/" + esc(u) + ".keys" }, func(u string) string { return "https://codeberg.org/" + u }},
		{"Launchpad", func(u string) string { return launchpadKeysBase + "/~" + esc(u) + "/+sshkeys" }, func(u string) string { return "https://launchpad.net/~" + u }},
	}
}

func init() {
	enrichers = append(enrichers, enricher{"ssh-keys", sshKeys})
}

// SSHKey is one public key: its type and SHA256 fingerprint.
type SSHKey struct {
	Type        string
	Fingerprint string // "SHA256:" + unpadded base64 of the SHA-256 of the key blob
}

// knownKeyTypes are the key algorithms OpenSSH accepts in an authorized_keys line.
var knownKeyTypes = map[string]bool{
	"ssh-rsa": true, "ssh-dss": true, "ssh-ed25519": true, "ssh-ed448": true,
	"ecdsa-sha2-nistp256": true, "ecdsa-sha2-nistp384": true, "ecdsa-sha2-nistp521": true,
	"sk-ssh-ed25519@openssh.com": true, "sk-ecdsa-sha2-nistp256@openssh.com": true,
}

// ParseSSHKeys reads authorized_keys lines ("type base64 [comment]") and returns each valid key once, in the order given. A
// line counts only when its base64 decodes to a key blob that starts with the same type name, so an HTML page or an error
// message is never taken for a key.
func ParseSSHKeys(text string) []SSHKey {
	var out []SSHKey
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !knownKeyTypes[f[0]] {
			continue
		}
		blob, err := base64.StdEncoding.DecodeString(f[1])
		if err != nil || len(blob) < 4 {
			continue
		}
		n := binary.BigEndian.Uint32(blob[:4])
		if n == 0 || int(n) > len(blob)-4 || string(blob[4:4+n]) != f[0] {
			continue
		}
		fp := Fingerprint(blob)
		if seen[fp] {
			continue
		}
		seen[fp] = true
		out = append(out, SSHKey{Type: f[0], Fingerprint: fp})
	}
	return out
}

// Fingerprint is OpenSSH's SHA256 fingerprint of a key blob: "SHA256:" and the unpadded standard base64 of its SHA-256.
func Fingerprint(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// SSHKeyID returns the record identifier kind and value of a fingerprint.
func SSHKeyID(fp string) (kind, value string) {
	return models.SSHKeyKind + strings.TrimPrefix(fp, "SHA256:"), fp
}

// sshKeys reads the account's public keys on each host that has an account of this name. An account with no key, or no
// account, is not reported.
func sshKeys(ctx context.Context, c *httpx.Client, user string, emit func(models.Finding)) {
	if strings.ContainsAny(user, " /@?#") {
		return
	}
	for _, h := range keyHosts() {
		if ctx.Err() != nil {
			return
		}
		page := h.page(user)
		resp, err := c.Do(ctx, httpx.Request{URL: page, Timeout: 12 * time.Second, MaxBody: 256 << 10, Headers: map[string]string{"Accept": "text/plain"}})
		if err != nil || resp.StatusCode != 200 {
			continue
		}
		keys := ParseSSHKeys(string(resp.Body))
		if len(keys) == 0 {
			continue
		}
		emit(sshFinding(h, user, keys))
	}
}

func sshFinding(h keyHost, user string, keys []SSHKey) models.Finding {
	shown := keys
	if len(shown) > maxKeys {
		shown = shown[:maxKeys]
	}
	var lines []string
	rec := &models.Record{Platform: h.platform, URL: h.profile(user), Self: true,
		Usernames: []string{strings.ToLower(h.platform) + ":" + strings.ToLower(user)}, IDs: map[string]string{}}
	for _, k := range shown {
		lines = append(lines, k.Type+" "+k.Fingerprint)
		kind, v := SSHKeyID(k.Fingerprint)
		rec.IDs[kind] = v
	}
	d := map[string]string{
		"keys":            strconv.Itoa(len(keys)),
		"fingerprints":    strings.Join(lines, "; "),
		"keys page":       publicKeysPage(h, user),
		"what this means": "public keys the account's owner added to push code; only the owner can add one, so the same key on another account ties the two accounts together",
		"shown":           "SHA256 fingerprints only (the form ssh-keygen -l prints); the keys themselves are not kept",
	}
	if len(keys) > maxKeys {
		d["not recorded"] = fmt.Sprintf("%d more keys past the first %d", len(keys)-maxKeys, maxKeys)
	}
	f := profile(h.platform+" public SSH keys", publicKeysPage(h, user), 0.8, d)
	f.Record = rec
	return f
}

// publicKeysPage is the real address of the keys list (tests rewrite the base, the report shows the public address).
func publicKeysPage(h keyHost, user string) string {
	switch h.platform {
	case "Launchpad":
		return "https://launchpad.net/~" + user + "/+sshkeys"
	default:
		return h.profile(user) + ".keys"
	}
}

// keyFingerprints returns the SSH key fingerprints a finding's record carries, sorted.
func keyFingerprints(f models.Finding) []string {
	if f.Record == nil {
		return nil
	}
	var out []string
	for k, v := range f.Record.IDs {
		if strings.HasPrefix(k, models.SSHKeyKind) && v != "" {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// sharedKeys reports the public SSH keys that two or more of the accounts read in this run carry, as one finding: only the
// key's owner can add a key to an account, so it links the accounts more firmly than anything a page says about itself.
// The link itself reaches the people and correlation views through the key identifiers on each account record; this finding
// is the readable summary.
func sharedKeys(fs []models.Finding) (models.Finding, bool) {
	on := map[string][]string{}
	for _, f := range fs {
		fps := keyFingerprints(f)
		if len(fps) == 0 || len(f.Record.Usernames) == 0 {
			continue
		}
		_, handle, _ := strings.Cut(f.Record.Usernames[0], ":")
		acct := f.Record.Platform + " @" + handle
		for _, fp := range fps {
			if !contains(on[fp], acct) {
				on[fp] = append(on[fp], acct)
			}
		}
	}
	var fps []string
	for fp, accts := range on {
		if len(accts) >= 2 {
			fps = append(fps, fp)
		}
	}
	if len(fps) == 0 {
		return models.Finding{}, false
	}
	sort.Strings(fps)
	var lines []string
	accounts := map[string]bool{}
	for _, fp := range fps {
		sort.Strings(on[fp])
		lines = append(lines, fp+" on "+strings.Join(on[fp], ", "))
		for _, a := range on[fp] {
			accounts[a] = true
		}
	}
	d := map[string]string{
		"shared keys": strings.Join(lines, "; "),
		"accounts":    strconv.Itoa(len(accounts)),
		"note":        "the same public SSH key is on these accounts; only the key's owner can add it, so they are very likely run by the same person (or by people who share one key pair, which is rare and bad practice)",
	}
	return models.Finding{Source: "Same SSH key on several accounts", Category: "identity", Status: models.StatusFound, Confidence: 0.95, Details: d}, true
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
