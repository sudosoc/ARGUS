// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package secretscan looks for credentials a person has accidentally published in the git history of their own public GitHub
// repositories, using the local gitleaks program. It is an exposure check for the operator's subject: every secret is redacted by
// gitleaks itself (--redact), ARGUS keeps only the rule name, file, short commit and line, and nothing is ever tried or used.
//
// It runs only when asked (opt-in), reads only repositories owned by the typed GitHub username (forks are skipped), clones at most a
// few of them shallowly without checking files out, and removes every clone when done.
package secretscan

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/scanner"
	"github.com/sudosoc/argus/internal/util"
)

const (
	maxRepos    = 5
	maxRepoKB   = 100 << 10 // repositories larger than 100 MB are skipped
	cloneDepth  = "100"
	maxExamples = 10
)

// Variables so tests can point the module at a local server and local repositories.
var (
	apiBase      = "https://api.github.com"
	cloneBase    = "https://github.com/"
	allowedProto = "https"
	gitBin       = "git"
	leaksBin     = "gitleaks"
)

// repoName is a repository name (up to 100 characters, not "." or ".."); ghName is the stricter account-name rule.
var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

var ghName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)

// Scanner is the module.
type Scanner struct{}

var _ scanner.Scanner = (*Scanner)(nil)

func New() *Scanner { return &Scanner{} }

// OptIn: it clones repositories, so it runs only when the operator names it.
func (*Scanner) OptIn() bool { return true }

func (*Scanner) Name() string { return "secretscan" }
func (*Scanner) Description() string {
	return "looks for credentials published by mistake in the git history of the typed GitHub user's own public repositories, with gitleaks; secrets are redacted and never stored (opt-in)"
}

func (*Scanner) CanRun(t models.Target) bool {
	if !ghName.MatchString(strings.TrimPrefix(strings.TrimSpace(t.Username), "@")) {
		return false
	}
	_, e1 := exec.LookPath(gitBin)
	_, e2 := exec.LookPath(leaksBin)
	return e1 == nil && e2 == nil
}

type repo struct {
	Name     string `json:"name"`
	Fork     bool   `json:"fork"`
	Size     int    `json:"size"` // KB
	Archived bool   `json:"archived"`
	Private  bool   `json:"private"`
}

type leak struct {
	RuleID      string `json:"RuleID"`
	Description string `json:"Description"`
	File        string `json:"File"`
	Commit      string `json:"Commit"`
	StartLine   int    `json:"StartLine"`
}

func (s *Scanner) Scan(ctx context.Context, t models.Target, d scanner.Deps, emit func(models.Finding)) error {
	user := strings.TrimPrefix(strings.TrimSpace(t.Username), "@")
	var repos []repo
	if !util.GetJSON(ctx, d.HTTP, apiBase+"/users/"+user+"/repos?per_page=100&type=owner&sort=pushed", &repos) {
		emit(models.Finding{Source: "Secret scan: " + user, Category: "exposure", Status: models.StatusError,
			Details: map[string]string{"error": "could not list the public repositories (the GitHub API refused or was unreachable)"}})
		return nil
	}
	var pick []repo
	for _, r := range repos {
		if len(pick) >= maxRepos {
			break
		}
		if !r.Fork && !r.Private && r.Size <= maxRepoKB && repoName.MatchString(r.Name) && r.Name != "." && r.Name != ".." {
			pick = append(pick, r)
		}
	}
	if len(pick) == 0 {
		emit(models.Finding{Source: "Secret scan: " + user, Category: "exposure", Status: models.StatusNotFound,
			Details: map[string]string{"result": "no own, non-fork public repository small enough to scan"}})
		return nil
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	clean, failed := 0, 0
	for _, r := range pick {
		r := r
		wg.Add(1)
		if err := d.Pool.Submit(ctx, func() {
			defer wg.Done()
			leaks, err := scanRepo(ctx, user, r.Name)
			if d.Progress != nil {
				d.Progress(s.Name(), 1, len(pick))
			}
			switch {
			case err != nil:
				mu.Lock()
				failed++
				mu.Unlock()
				emit(models.Finding{Source: "Secret scan: " + user + "/" + r.Name, Category: "exposure", Status: models.StatusError, Details: map[string]string{"error": err.Error()}})
			case len(leaks) == 0:
				mu.Lock()
				clean++
				mu.Unlock()
			default:
				emit(leakFinding(user, r.Name, leaks))
			}
		}); err != nil {
			wg.Done()
			return err
		}
	}
	wg.Wait()
	if clean+failed == len(pick) && clean > 0 {
		emit(models.Finding{Source: "Secret scan: " + user, Category: "exposure", Status: models.StatusNotFound,
			Details: map[string]string{"result": fmt.Sprintf("no secret patterns in the last %s commits of %d repositories", cloneDepth, clean), "limits": "recent history only; gitleaks patterns catch common key formats, not every kind of secret"}})
	}
	return nil
}

func leakFinding(user, name string, leaks []leak) models.Finding {
	byRule := map[string]int{}
	for _, l := range leaks {
		byRule[l.RuleID]++
	}
	var rules []string
	for k, n := range byRule {
		rules = append(rules, k+" ×"+strconv.Itoa(n))
	}
	sort.Strings(rules)
	var ex []string
	for _, l := range leaks {
		if len(ex) >= maxExamples {
			break
		}
		c := l.Commit
		if len(c) > 8 {
			c = c[:8]
		}
		ex = append(ex, fmt.Sprintf("%s in %s line %d (commit %s)", l.RuleID, l.File, l.StartLine, c))
	}
	url := "https://github.com/" + user + "/" + name
	return models.Finding{Source: "Possible secrets in " + user + "/" + name, Category: "exposure", URL: url, Status: models.StatusUncertain, Confidence: 0.5,
		Details: map[string]string{"repository": url, "matches": strconv.Itoa(len(leaks)), "rules": strings.Join(rules, ", "), "where": strings.Join(ex, "\n"),
			"note": "pattern matches, some may be examples or test values. The secrets themselves were redacted by gitleaks and are not stored. If any is real it should be rotated: tell the owner, do not use it."}}
}

// scanRepo clones one public repository shallowly (no checkout), runs gitleaks over its history and removes the clone.
func scanRepo(ctx context.Context, user, name string) ([]leak, error) {
	dir, err := os.MkdirTemp("", "argus-secretscan-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_ASKPASS=true"}
	dst := filepath.Join(dir, "r")
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, gitBin, "-c", "protocol.allow=never", "-c", "protocol."+allowedProto+".allow=always", "clone", "--quiet", "--depth", cloneDepth,
		"--no-tags", "--single-branch", "--no-checkout", cloneBase+user+"/"+name+".git", dst)
	cmd.Env = env
	killGroup(cmd) // Stop or the time limit must end git-remote-https too
	var cout limitedBuf
	cout.max = 64 << 10
	cmd.Stdout, cmd.Stderr = &cout, &cout
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("could not clone: %s", firstLine(cout.String(), err))
	}
	report := filepath.Join(dir, "report.json")
	sctx, cancel2 := context.WithTimeout(ctx, 90*time.Second)
	defer cancel2()
	sc := exec.CommandContext(sctx, leaksBin, "detect", "--source", dst, "--redact", "--no-banner", "--no-color", "-f", "json", "-r", report, "-l", "error", "--max-target-megabytes", "5")
	sc.Env = env
	killGroup(sc)
	var stderr limitedBuf
	stderr.max = 64 << 10
	sc.Stderr = &stderr
	runErr := sc.Run() // exit status 1 means "leaks found", which is a result, not a failure
	b, rerr := os.ReadFile(report)
	if rerr != nil {
		if runErr != nil {
			return nil, fmt.Errorf("gitleaks failed: %s", firstLine(stderr.String(), runErr))
		}
		return nil, nil
	}
	var leaks []leak
	if json.Unmarshal(b, &leaks) != nil {
		return nil, fmt.Errorf("gitleaks wrote a report ARGUS could not read")
	}
	return leaks, nil
}

func firstLine(s string, err error) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return err.Error()
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// limitedBuf keeps at most max bytes of a child's output.
type limitedBuf struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuf) Write(p []byte) (int, error) {
	if rem := l.max - l.buf.Len(); rem > 0 {
		if len(p) > rem {
			l.buf.Write(p[:rem])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuf) String() string { return l.buf.String() }
