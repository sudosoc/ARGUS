// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package correlate

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

var updateCalib = flag.Bool("update-calib", false, "rewrite testdata/calib/corpus.json and calib.golden")

const (
	corpusFile = "testdata/calib/corpus.json"
	goldenFile = "testdata/calib/calib.golden"
)

// Metrics are the numbers a change to the weights is judged by.
type Metrics struct {
	Pairs, True        int // listed pairs, and how many of them really are one person
	Brier              float64
	ECE                float64
	FalseSame          int // listed "same" for two different people: must stay 0
	FalseLikely        int // listed "likely" or "same" for two different people
	MissedTrue         int // true pairs that were not listed at all
	TrueSame, TrueLike int
	Buckets            [10]struct{ N, True int }
}

func scoreCorpus(corpus []calibScenario) (Metrics, []string) {
	var m Metrics
	var lines []string
	var sq float64
	var sumP, sumY [10]float64
	for _, sc := range corpus {
		rep := &models.Report{Accounts: sc.Accounts, Photos: sc.Photos, Findings: sc.Findings}
		cs, _ := Run(rep)
		truth := map[[2]string]bool{}
		for _, t := range sc.Truth {
			truth[crossKey(t[0], t[1])] = true
		}
		listed := map[[2]string]bool{}
		for _, c := range cs {
			k := crossKey(c.A, c.B)
			listed[k] = true
			y := 0.0
			if truth[k] {
				y = 1
				m.True++
			}
			m.Pairs++
			sq += (c.Score - y) * (c.Score - y)
			b := int(c.Score * 10)
			if b > 9 {
				b = 9
			}
			m.Buckets[b].N++
			sumP[b] += c.Score
			sumY[b] += y
			if y == 1 {
				m.Buckets[b].True++
			}
			switch {
			case c.Verdict == "same" && y == 0:
				m.FalseSame++
				m.FalseLikely++
			case c.Verdict == "likely" && y == 0:
				m.FalseLikely++
			case c.Verdict == "same":
				m.TrueSame++
			case c.Verdict == "likely":
				m.TrueLike++
			}
			lines = append(lines, fmt.Sprintf("%s | %s ~ %s | %.2f %s | truth=%v", sc.Name, c.A, c.B, c.Score, c.Verdict, y == 1))
		}
		for k := range truth {
			if !listed[k] {
				m.MissedTrue++
				lines = append(lines, fmt.Sprintf("%s | %s ~ %s | not listed | truth=true", sc.Name, k[0], k[1]))
			}
		}
	}
	if m.Pairs > 0 {
		m.Brier = sq / float64(m.Pairs)
		for b := range m.Buckets {
			if n := m.Buckets[b].N; n > 0 {
				m.ECE += float64(n) / float64(m.Pairs) * math.Abs(sumP[b]/float64(n)-sumY[b]/float64(n))
			}
		}
	}
	return m, lines
}

func (m Metrics) table() string {
	var b strings.Builder
	for i, k := range m.Buckets {
		if k.N > 0 {
			fmt.Fprintf(&b, "  score %.1f-%.1f: %3d pairs, %3d true (%.0f%%)\n", float64(i)/10, float64(i+1)/10, k.N, k.True, 100*float64(k.True)/float64(k.N))
		}
	}
	fmt.Fprintf(&b, "  listed %d (true %d)  Brier %.4f  ECE %.4f  false-same %d  false-likely %d  true-same %d  true-likely %d  missed-true %d\n",
		m.Pairs, m.True, m.Brier, m.ECE, m.FalseSame, m.FalseLikely, m.TrueSame, m.TrueLike, m.MissedTrue)
	return b.String()
}

func corpusJSON(c []calibScenario) []byte {
	b, _ := json.MarshalIndent(c, "", " ")
	return append(b, '\n')
}

func loadCorpus(t *testing.T) []calibScenario {
	t.Helper()
	raw, err := os.ReadFile(corpusFile)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/correlate -run Calibration -update-calib)", err)
	}
	var c []calibScenario
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCalibrationCorpusIsReproducible(t *testing.T) {
	want := corpusJSON(genCorpus())
	if *updateCalib {
		if err := os.MkdirAll("testdata/calib", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(corpusFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(corpusFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata/calib/corpus.json is not what the generator produces: run with -update-calib and review the diff")
	}
}

// TestCalibration scores the labelled corpus and fails when a change to the weights makes two different people read as "same".
// The golden file lists every pair with its score and verdict, so a diff shows exactly which pairs a change moved.
func TestCalibration(t *testing.T) {
	corpus := loadCorpus(t)
	if len(corpus) < 80 {
		t.Fatalf("corpus too small: %d scenarios", len(corpus))
	}
	m, lines := scoreCorpus(corpus)
	t.Logf("reliability of the pair scores over %d scenarios:\n%s", len(corpus), m.table())

	// a second run must give the same numbers (no map order, no clock)
	if m2, lines2 := scoreCorpus(corpus); m2 != m || strings.Join(lines, "\n") != strings.Join(lines2, "\n") {
		t.Fatal("scoring the corpus twice gave different results")
	}

	sort.Strings(lines)
	got := strings.Join(lines, "\n") + "\n\n" + m.table()
	if *updateCalib {
		if err := os.WriteFile(goldenFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if m.FalseSame != 0 {
		t.Errorf("two different people were scored as the same person %d times:\n%s", m.FalseSame, falseLines(lines, "same"))
	}
	if m.FalseLikely != 0 {
		t.Errorf("two different people were scored likely or same %d times:\n%s", m.FalseLikely, falseLines(lines, "likely"))
	}
	if m.MissedTrue > 0 {
		t.Errorf("%d pairs of one person were not listed at all", m.MissedTrue)
	}
	if m.Brier > 0.16 {
		t.Errorf("Brier score %.4f is above 0.16, the last accepted state (0.1529 after the dependence caps, 0.1952 before)", m.Brier)
	}
	wantGolden, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(wantGolden) != got {
		t.Errorf("calib.golden differs from the current scores (review which pairs moved, then run with -update-calib):\n%s", diffLines(string(wantGolden), got))
	}
}

func falseLines(lines []string, verdict string) string {
	var out []string
	for _, l := range lines {
		if strings.Contains(l, "truth=false") && (strings.Contains(l, " "+verdict) || verdict == "likely" && strings.Contains(l, " same")) {
			out = append(out, "  "+l)
		}
	}
	return strings.Join(out, "\n")
}

func diffLines(a, b string) string {
	as, bs := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(a, "\n") {
		as[l] = true
	}
	for _, l := range strings.Split(b, "\n") {
		bs[l] = true
	}
	var out []string
	for _, l := range strings.Split(a, "\n") {
		if !bs[l] {
			out = append(out, "- "+l)
		}
	}
	for _, l := range strings.Split(b, "\n") {
		if !as[l] {
			out = append(out, "+ "+l)
		}
	}
	if len(out) > 40 {
		out = append(out[:40], fmt.Sprintf("… %d more", len(out)-40))
	}
	return strings.Join(out, "\n")
}
