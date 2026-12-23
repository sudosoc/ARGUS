// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package contract

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/profilecard"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// Expect is what a case must produce.
type Expect struct {
	MinFound    int           // positive findings
	Sources     []string      // each must appear as a finding source with the status given in Status
	Status      models.Status // default found
	MustNotHave []string      // finding sources that must NOT appear as found (a wall read as an account, say)
}

type tcase struct {
	module  string
	name    string
	target  models.Target
	fixture string
	run     func() scanner.Scanner
	expect  Expect
}

var cases = []tcase{
	{"profilecard", "instagram profile card is read", models.Target{Username: "lhassan"}, "profilecard/instagram_card.json",
		func() scanner.Scanner { return profilecard.New() }, Expect{MinFound: 1, Sources: []string{"Instagram profile card"}}},
	{"profilecard", "a sign-in wall is a gap, not an account", models.Target{Username: "lhassan"}, "profilecard/instagram_signin_wall.json",
		func() scanner.Scanner { return profilecard.New() }, Expect{Sources: []string{"Instagram profile card"}, Status: models.StatusError, MustNotHave: []string{"Instagram profile card"}}},
}

func runCase(t *testing.T, c tcase) (found []models.Finding, all map[string]models.Finding, rp *Replayer) {
	t.Helper()
	rp = Start(t, Load(t, filepath.Join("testdata", c.fixture)))
	hc, err := httpx.New(httpx.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wp := pool.New(4, 16)
	defer wp.Close()
	var mu sync.Mutex
	all = map[string]models.Finding{}
	err = c.run().Scan(context.Background(), c.target, scanner.Deps{HTTP: hc, Pool: wp}, func(f models.Finding) {
		mu.Lock()
		defer mu.Unlock()
		all[f.Source] = f
		if f.Status == models.StatusFound || f.Status == models.StatusUncertain {
			found = append(found, f)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestContracts(t *testing.T) {
	for _, c := range cases {
		t.Run(c.module+"/"+c.name, func(t *testing.T) {
			found, all, rp := runCase(t, c)
			if len(found) < c.expect.MinFound {
				t.Errorf("%d positive findings, want at least %d (asked: %v)", len(found), c.expect.MinFound, rp.Asked)
			}
			want := c.expect.Status
			if want == "" {
				want = models.StatusFound
			}
			for _, s := range c.expect.Sources {
				if f, ok := all[s]; !ok || f.Status != want {
					t.Errorf("source %q: %+v, want status %s", s, f, want)
				}
			}
			for _, s := range c.expect.MustNotHave {
				if f, ok := all[s]; ok && f.Status == models.StatusFound {
					t.Errorf("source %q must not be reported as found: %+v", s, f)
				}
			}
		})
	}
}

// Every fixture must say what it is, and a synthetic one must say so honestly.
func TestFixturesAreLabelled(t *testing.T) {
	n := 0
	_ = filepath.Walk("testdata", func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".json") {
			return nil
		}
		n++
		f := Load(t, p)
		if f.Recorded == "" || f.Source == "" || len(f.Responses) == 0 {
			t.Errorf("%s: recorded, source and responses are required", p)
		}
		return nil
	})
	if n == 0 {
		t.Fatal("no fixtures")
	}
}

// The number of collectors with at least one replay case, against the collectors that exist. Tracked in docs/COVERAGE.md.
func TestReplayCoverage(t *testing.T) {
	mods := map[string]bool{}
	for _, c := range cases {
		mods[c.module] = true
	}
	ents, _ := os.ReadDir(filepath.Join("..", "modules"))
	total := 0
	for _, e := range ents {
		if e.IsDir() {
			total++
		}
	}
	t.Logf("collectors with a replay contract case: %d of %d", len(mods), total)
}
