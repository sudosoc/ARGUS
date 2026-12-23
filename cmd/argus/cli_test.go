// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/scanner"
)

func TestExitCodes(t *testing.T) {
	real := &models.Coverage{Failed: 5, Real: 2, ByDesign: 3}
	walls := &models.Coverage{Failed: 3, ByDesign: 3}
	for _, c := range []struct {
		name string
		rep  models.Report
		on   bool
		want int
	}{
		{"clean, codes off", models.Report{}, false, 0},
		{"gaps, codes off (the old behaviour)", models.Report{Coverage: real}, false, 0},
		{"ambiguous, codes off", models.Report{Ambiguity: "2 people"}, false, 0},
		{"clean", models.Report{}, true, 0},
		{"real gaps", models.Report{Coverage: real}, true, 3},
		{"walls put up on purpose are not gaps", models.Report{Coverage: walls}, true, 0},
		{"ambiguous", models.Report{Ambiguity: "2 people plausibly match"}, true, 4},
		{"gaps beat ambiguity", models.Report{Coverage: real, Ambiguity: "x"}, true, 3},
		{"interrupted beats everything", models.Report{Interrupted: true, Coverage: real, Ambiguity: "x"}, true, 130},
		{"interrupted stays 130 with codes off", models.Report{Interrupted: true}, false, 130},
	} {
		if got := exitFor(&c.rep, c.on); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
	t.Setenv("ARGUS_EXIT_CODES", "1")
	if !exitCodesOn(false) {
		t.Error("ARGUS_EXIT_CODES=1 must switch the codes on")
	}
}

func TestQuietSummary(t *testing.T) {
	rep := &models.Report{Findings: []models.Finding{{Status: models.StatusFound}, {Status: models.StatusNotFound}},
		Coverage: &models.Coverage{Real: 4}, Ambiguity: "x"}
	got := quietSummary(rep)
	for _, w := range []string{"1 findings", "4 checks failed", "several people match"} {
		if !strings.Contains(got, w) {
			t.Errorf("%q lacks %q", got, w)
		}
	}
	if strings.Contains(got, "\n") {
		t.Error("one line")
	}
}

type fakeScanner struct{ name string }

func (f fakeScanner) Name() string              { return f.name }
func (f fakeScanner) Description() string       { return "fake " + f.name }
func (f fakeScanner) CanRun(models.Target) bool { return true }
func (f fakeScanner) Scan(context.Context, models.Target, scanner.Deps, func(models.Finding)) error {
	return nil
}

func TestPlanJSONHasNoValuesAndMatchesText(t *testing.T) {
	tg := models.Target{Username: "layla_hassan_secret", Email: "layla@example.org", Location: "Cairo"}
	run := []scanner.Scanner{fakeScanner{"social"}, fakeScanner{"postsmastodon"}}
	d := buildPlanDoc(tg, run, []string{"phone: no number given"}, plan.StageOptions{Pivot: true})
	var b bytes.Buffer
	if err := printPlanJSON(&b, d); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"layla_hassan_secret", "layla@example.org", "Cairo"} {
		if strings.Contains(b.String(), secret) {
			t.Fatalf("the plan document must name the inputs, never print them: found %q", secret)
		}
	}
	var back models.PlanDoc
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if back.Version != "argus.plan/1" || strings.Join(back.Inputs, ",") != "username,email,location" || len(back.Collectors) != 2 {
		t.Fatalf("%+v", back)
	}
	if !back.Collectors[1].OptIn || back.Collectors[0].OptIn {
		t.Fatalf("opt-in flags: %+v", back.Collectors)
	}
	if back.Collectors[0].SendsTo == "" || len(back.NeverAnalysed) == 0 || back.Nothing == "" {
		t.Fatalf("%+v", back)
	}
	var text bytes.Buffer
	printPlanText(&text, d)
	for _, c := range d.Collectors {
		if !strings.Contains(text.String(), c.Name) || !strings.Contains(text.String(), c.Question) {
			t.Errorf("the text plan must read the same document: %s", c.Name)
		}
	}
	if !strings.Contains(text.String(), "Not run (1): phone: no number given") || !strings.Contains(text.String(), "Never analysed") {
		t.Error(text.String())
	}
}

func sampleFlags() *flag.FlagSet {
	fs := flag.NewFlagSet("argus", flag.ContinueOnError)
	fs.String("u", "", "username / handle")
	fs.String("goal", "", "collect only what answers one question: identify | verify (it's [odd]: text)")
	fs.String("formats", "json", "report formats")
	fs.String("o", "", "output directory")
	fs.String("file", "", "analyse a file")
	fs.Bool("plan", false, "show the plan")
	fs.String("completion", "", "print a shell completion script")
	return fs
}

func TestCompletionScripts(t *testing.T) {
	vals := map[string][]string{"goal": {"identify", "verify"}, "formats": {"json", "csv"}, "completion": {"bash", "zsh", "fish"}}
	var bash, zsh, fish bytes.Buffer
	for sh, w := range map[string]*bytes.Buffer{"bash": &bash, "zsh": &zsh, "fish": &fish} {
		if err := writeCompletion(w, sh, "argus", sampleFlags(), vals); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeCompletion(&bytes.Buffer{}, "powershell", "argus", sampleFlags(), vals); err == nil {
		t.Error("unknown shell must be refused")
	}
	for _, want := range []string{"-goal) COMPREPLY=($(compgen -W \"identify verify\"", "-formats) csv \"json csv\"", "-file) COMPREPLY=($(compgen -f", "-o) COMPREPLY=($(compgen -d", "complete -o default -F _argus argus", "-plan -u"} {
		if !strings.Contains(bash.String(), want) && !strings.Contains(strings.ReplaceAll(bash.String(), "-completion -file", ""), want) {
			t.Errorf("bash lacks %q\n%s", want, bash.String())
		}
	}
	if !strings.Contains(zsh.String(), "'-goal[") || !strings.Contains(zsh.String(), ":goal:(identify verify)") || !strings.Contains(zsh.String(), ":directory:_files -/") || !strings.Contains(zsh.String(), "#compdef argus") {
		t.Error(zsh.String())
	}
	if strings.Contains(zsh.String(), "[odd]") || strings.Contains(zsh.String(), "it's") {
		t.Error("brackets and quotes in a description would break _arguments")
	}
	if !strings.Contains(fish.String(), "complete -c argus -o goal") || !strings.Contains(fish.String(), "-x -a 'identify verify'") || !strings.Contains(fish.String(), "it\\'s") {
		t.Error(fish.String())
	}
	if p, err := exec.LookPath("bash"); err == nil {
		f := filepath.Join(t.TempDir(), "c.bash")
		_ = os.WriteFile(f, bash.Bytes(), 0o600)
		if out, err := exec.Command(p, "-n", f).CombinedOutput(); err != nil {
			t.Fatalf("bash -n: %v %s", err, out)
		}
	}
}
