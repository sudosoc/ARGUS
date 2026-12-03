// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package secretscan

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

func TestCanRunNeedsAValidGitHubName(t *testing.T) {
	s := New()
	if s.CanRun(models.Target{Username: "bad name!"}) || s.CanRun(models.Target{}) {
		t.Fatal("invalid or empty names must not run")
	}
}

func TestLeakFindingKeepsNoSecretValues(t *testing.T) {
	f := leakFinding("ann", "proj", []leak{{RuleID: "aws-access-token", File: "c.txt", Commit: "1662d6cc77839654d0234d2ce29724481f3c8547", StartLine: 3}})
	if f.Status != models.StatusUncertain || !strings.Contains(f.Details["where"], "aws-access-token in c.txt line 3 (commit 1662d6cc)") || strings.Contains(f.Details["where"], "1662d6cc7") {
		t.Fatalf("%+v", f)
	}
}

func TestScanFindsALeakInALocalRepository(t *testing.T) {
	for _, b := range []string{"git", "gitleaks"} {
		if _, err := exec.LookPath(b); err != nil {
			if b == "gitleaks" {
				if p := filepath.Join(os.Getenv("HOME"), "go", "bin", "gitleaks"); fileExists(p) {
					t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(p))
					continue
				}
			}
			t.Skip(b + " is not installed")
		}
	}
	root := t.TempDir()
	repoDir := filepath.Join(root, "ann", "proj.git")
	must := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = repoDir
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.MkdirAll(repoDir, 0o755)
	must("init", "-q")
	os.WriteFile(filepath.Join(repoDir, "c.txt"), []byte("aws_access_key_id = AKIAIOSFODNN7EXAMPLQ\naws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYzEXAMPLEKEY12\n"), 0o644)
	must("add", ".")
	must("-c", "user.name=a", "-c", "user.email=a@a.example", "commit", "-qm", "init")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"name":"proj","size":10},{"name":"forked","fork":true,"size":10},{"name":"huge","size":999999}]`)
	}))
	defer api.Close()
	oa, oc, op := apiBase, cloneBase, allowedProto
	apiBase, cloneBase, allowedProto = api.URL, "file://"+filepath.ToSlash(root)+"/", "file"
	defer func() { apiBase, cloneBase, allowedProto = oa, oc, op }()

	c, _ := httpx.New(httpx.Options{})
	p := pool.New(2, 4)
	defer p.Close()
	var got []models.Finding
	err := New().Scan(context.Background(), models.Target{Username: "ann"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { got = append(got, f) })
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	f := got[0]
	if f.Status != models.StatusUncertain || f.Details["matches"] == "0" || !strings.Contains(f.Details["rules"], "aws-access-token") {
		t.Fatalf("%+v", f)
	}
	if strings.Contains(fmt.Sprint(f.Details), "AKIAIOSFODNN7EXAMPLQ") || strings.Contains(fmt.Sprint(f.Details), "wJalrXUtn") {
		t.Fatal("a secret value leaked into the finding")
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
