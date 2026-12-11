// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profiles

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// keyLine builds an authorized_keys line for an ed25519 public key made from a fixed seed byte.
func keyLine(seed byte, comment string) (line string, pub ssh.PublicKey) {
	priv := ed25519.NewKeyFromSeed([]byte(strings.Repeat(string(rune(seed)), 32)))
	pk, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		panic(err)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(pk.Marshal()) + " " + comment, pk
}

func TestFingerprintMatchesOpenSSH(t *testing.T) {
	line, pk := keyLine('a', "me@laptop")
	keys := ParseSSHKeys(line + "\n\n<html>not a key</html>\nssh-rsa AAAA_not_base64 x\n" + line)
	if len(keys) != 1 {
		t.Fatalf("want one key (the duplicate and the junk dropped), got %+v", keys)
	}
	if keys[0].Fingerprint != ssh.FingerprintSHA256(pk) || keys[0].Type != "ssh-ed25519" {
		t.Errorf("fingerprint %q, OpenSSH says %q", keys[0].Fingerprint, ssh.FingerprintSHA256(pk))
	}
	if strings.HasSuffix(keys[0].Fingerprint, "=") || !strings.HasPrefix(keys[0].Fingerprint, "SHA256:") {
		t.Errorf("not the OpenSSH form: %q", keys[0].Fingerprint)
	}
	// a blob whose inner type does not match the line's type is not a key
	blob := make([]byte, 4, 64)
	binary.BigEndian.PutUint32(blob, 7)
	blob = append(blob, []byte("ssh-rsa")...)
	if got := ParseSSHKeys("ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)); len(got) != 0 {
		t.Errorf("a mismatched blob was accepted: %+v", got)
	}
}

func TestSSHKeysAcrossHostsAndNames(t *testing.T) {
	shared, _ := keyLine('s', "work")
	other, _ := keyLine('o', "home")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/alice.keys": // GitHub and GitLab share the server in this test; Codeberg answers below
			_, _ = w.Write([]byte(shared + "\n" + other + "\n"))
		case "/~alice/+sshkeys": // Launchpad: no keys
			_, _ = w.Write([]byte("\n"))
		case "/al1ce.keys":
			_, _ = w.Write([]byte(shared + "\n"))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a, b, c2, d := githubKeysBase, gitlabKeysBase, codebergKeysBase, launchpadKeysBase
	defer func() { githubKeysBase, gitlabKeysBase, codebergKeysBase, launchpadKeysBase = a, b, c2, d }()
	githubKeysBase, gitlabKeysBase, launchpadKeysBase = srv.URL, srv.URL, srv.URL
	codebergKeysBase = srv.URL + "/none" // no Codeberg account

	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	sshKeys(context.Background(), c, "alice", func(f models.Finding) { got = append(got, f) })
	if len(got) != 2 {
		t.Fatalf("want GitHub and GitLab (Codeberg 404, Launchpad without keys not reported), got %d: %+v", len(got), got)
	}
	gh := got[0]
	if gh.Source != "GitHub public SSH keys" || gh.URL != "https://github.com/alice.keys" || gh.Details["keys"] != "2" {
		t.Errorf("GitHub finding: %+v", gh)
	}
	if strings.Contains(gh.Details["fingerprints"], "AAAA") || !strings.Contains(gh.Details["fingerprints"], "ssh-ed25519 SHA256:") {
		t.Errorf("the finding must show fingerprints, not keys: %q", gh.Details["fingerprints"])
	}
	if gh.Record == nil || len(gh.Record.IDs) != 2 || gh.Record.URL != "https://github.com/alice" || gh.Record.Usernames[0] != "github:alice" {
		t.Errorf("record: %+v", gh.Record)
	}

	// the whole module: a second username carries one of the keys, so the summary names both names
	got = nil
	s := New()
	d0 := scanner.Deps{HTTP: c, Pool: pool.New(4, 64)}
	defer d0.Pool.Close()
	old := enrichers
	defer func() { enrichers = old }()
	enrichers = []enricher{{"ssh-keys", sshKeys}}
	if err := s.Scan(context.Background(), models.Target{Username: "alice", Aliases: []string{"al1ce"}}, d0, func(f models.Finding) { got = append(got, f) }); err != nil {
		t.Fatal(err)
	}
	var sum *models.Finding
	for i := range got {
		if got[i].Source == "Same SSH key on several accounts" {
			sum = &got[i]
		}
	}
	if sum == nil || sum.Confidence < 0.9 || !strings.Contains(sum.Details["shared keys"], "GitHub @al1ce") || !strings.Contains(sum.Details["shared keys"], "GitLab @alice") {
		t.Fatalf("summary: %+v", sum)
	}
	// a key shared with another platform's account of the same name corroborates the account
	for _, f := range got {
		if f.Source == "GitLab public SSH keys" && f.Details["handle"] == "alice" && !strings.Contains(f.Details["attribution"], "same public SSH key") {
			t.Errorf("GitLab @alice not corroborated by the shared key: %q", f.Details["attribution"])
		}
	}
}
