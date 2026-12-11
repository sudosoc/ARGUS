// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The ready-made themes of Settings > Appearance (static/themes.json) are checked here: each one sets exactly the
// colour tokens theme.js knows, with valid colours, and passes every contrast check listed in the file (WCAG 2
// ratios: 4.5:1 for text, 3:1 for marks, focus rings and graph nodes). The two ARGUS templates must equal
// tokens.css, so choosing them changes nothing; the editor must offer every token; and every token must be used.

type themeFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Checks  []struct {
		FG  string  `json:"fg"`
		BG  string  `json:"bg"`
		Min float64 `json:"min"`
	} `json:"checks"`
	Templates []struct {
		ID   string            `json:"id"`
		Name string            `json:"name"`
		Mode string            `json:"mode"`
		Vars map[string]string `json:"vars"`
	} `json:"templates"`
}

var hexColour = regexp.MustCompile(`^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$`)

// themeVars reads THEME_VARS from theme.js.
func themeVars(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("static/js/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)const THEME_VARS = \[(.*?)\];`).FindSubmatch(b)
	if m == nil {
		t.Fatal("THEME_VARS not found in theme.js")
	}
	var out []string
	for _, v := range regexp.MustCompile(`"(--[a-z0-9-]+)"`).FindAllSubmatch(m[1], -1) {
		out = append(out, string(v[1]))
	}
	if len(out) < 30 {
		t.Fatalf("THEME_VARS looks truncated: %d", len(out))
	}
	return out
}

func loadThemes(t *testing.T) themeFile {
	t.Helper()
	b, err := os.ReadFile("static/themes.json")
	if err != nil {
		t.Fatal(err)
	}
	var f themeFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatalf("themes.json: %v", err)
	}
	return f
}

// rgba parses #rgb, #rgba, #rrggbb or #rrggbbaa.
func rgba(h string) [4]float64 {
	h = strings.TrimPrefix(h, "#")
	if len(h) <= 4 {
		var b strings.Builder
		for _, c := range h {
			b.WriteRune(c)
			b.WriteRune(c)
		}
		h = b.String()
	}
	n := func(i int) float64 { v, _ := strconv.ParseUint(h[i:i+2], 16, 8); return float64(v) }
	out := [4]float64{n(0), n(2), n(4), 1}
	if len(h) == 8 {
		out[3] = n(6) / 255
	}
	return out
}

func over(fg, bg [4]float64) [4]float64 {
	return [4]float64{fg[0]*fg[3] + bg[0]*(1-fg[3]), fg[1]*fg[3] + bg[1]*(1-fg[3]), fg[2]*fg[3] + bg[2]*(1-fg[3]), 1}
}

func luminance(c [4]float64) float64 {
	ch := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c[0]) + 0.7152*ch(c[1]) + 0.0722*ch(c[2])
}

// contrast is the WCAG ratio of fg on bg; translucent colours are laid over the page background first (as the editor does).
func contrast(fg, bg, page string) float64 {
	b := over(rgba(bg), rgba(page))
	f := over(rgba(fg), b)
	a, c := luminance(f), luminance(b)
	return (math.Max(a, c) + 0.05) / (math.Min(a, c) + 0.05)
}

func TestThemeTemplatesAreCompleteAndReadable(t *testing.T) {
	vars := themeVars(t)
	f := loadThemes(t)
	if f.Format != "argus-themes" || f.Version != 1 {
		t.Fatalf("format %q version %d", f.Format, f.Version)
	}
	known := map[string]bool{}
	for _, v := range vars {
		known[v] = true
	}
	for _, c := range f.Checks {
		if !known[c.FG] || !known[c.BG] || (c.Min != 3 && c.Min != 4.5) {
			t.Errorf("bad check %+v", c)
		}
	}
	if len(f.Templates) < 8 {
		t.Fatalf("only %d templates", len(f.Templates))
	}
	ids, modes := map[string]bool{}, map[string]int{}
	for _, tp := range f.Templates {
		if tp.ID == "" || ids[tp.ID] || tp.Name == "" || (tp.Mode != "dark" && tp.Mode != "light") {
			t.Errorf("template %q: bad id, name or mode", tp.ID)
		}
		ids[tp.ID] = true
		modes[tp.Mode]++
		if len(tp.Vars) != len(vars) {
			t.Errorf("%s: %d colours, want %d", tp.ID, len(tp.Vars), len(vars))
		}
		for k, v := range tp.Vars {
			if !known[k] {
				t.Errorf("%s: unknown token %s", tp.ID, k)
			}
			if !hexColour.MatchString(v) {
				t.Errorf("%s: %s = %q is not a lower-case #hex colour", tp.ID, k, v)
			}
		}
		lowText, lowMark := 99.0, 99.0
		for _, c := range f.Checks {
			fg, bg := tp.Vars[c.FG], tp.Vars[c.BG]
			if fg == "" || bg == "" {
				continue
			}
			r := contrast(fg, bg, tp.Vars["--bg"])
			if r+1e-9 < c.Min {
				t.Errorf("%s: %s on %s is %.2f:1, needs %.1f:1", tp.ID, c.FG, c.BG, r, c.Min)
			}
			if c.Min >= 4.5 {
				lowText = math.Min(lowText, r)
			} else {
				lowMark = math.Min(lowMark, r)
			}
		}
		t.Logf("%-20s lowest text %.2f:1, lowest mark %.2f:1", tp.Name, lowText, lowMark)
	}
	if !ids["argus-dark"] || !ids["argus-light"] || modes["dark"] < 2 || modes["light"] < 2 {
		t.Fatalf("templates: %v %v", ids, modes)
	}
}

// cssTokens reads the custom properties of one rule block of tokens.css.
func cssTokens(t *testing.T, css, selector string) map[string]string {
	t.Helper()
	i := strings.Index(css, selector+" {")
	if i < 0 {
		t.Fatalf("%s not found in tokens.css", selector)
	}
	j := strings.Index(css[i:], "\n}")
	block := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css[i:i+j], "")
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(--[a-z0-9-]+):\s*([^;]+);`).FindAllStringSubmatch(block, -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

// resolve follows var() references and turns rgba() into #rrggbbaa, as a browser would compute the token.
func resolve(t *testing.T, tok map[string]string, name string, depth int) string {
	t.Helper()
	v, ok := tok[name]
	if !ok || depth > 10 {
		t.Fatalf("token %s cannot be resolved", name)
	}
	if m := regexp.MustCompile(`^var\((--[a-z0-9-]+)\)$`).FindStringSubmatch(v); m != nil {
		return resolve(t, tok, m[1], depth+1)
	}
	if m := regexp.MustCompile(`^rgba\((\d+),\s*(\d+),\s*(\d+),\s*([0-9.]+)\)$`).FindStringSubmatch(v); m != nil {
		r, _ := strconv.Atoi(m[1])
		g, _ := strconv.Atoi(m[2])
		b, _ := strconv.Atoi(m[3])
		a, _ := strconv.ParseFloat(m[4], 64)
		return fmt.Sprintf("#%02x%02x%02x%02x", r, g, b, int(math.Round(a*255)))
	}
	return strings.ToLower(v)
}

func TestArgusTemplatesMatchTokensCSS(t *testing.T) {
	b, err := os.ReadFile("static/css/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	dark := cssTokens(t, css, ":root")
	light := map[string]string{}
	for k, v := range dark {
		light[k] = v
	}
	for k, v := range cssTokens(t, css, `:root[data-theme="light"]`) {
		light[k] = v
	}
	f := loadThemes(t)
	for _, tp := range f.Templates {
		tok := map[string]map[string]string{"argus-dark": dark, "argus-light": light}[tp.ID]
		if tok == nil {
			continue
		}
		for _, v := range themeVars(t) {
			if got := resolve(t, tok, v, 0); got != tp.Vars[v] {
				t.Errorf("%s: %s is %s in tokens.css but %s in themes.json", tp.ID, v, got, tp.Vars[v])
			}
		}
	}
}

func TestThemeEditorCoversEveryTokenAndEveryTokenIsUsed(t *testing.T) {
	vars := themeVars(t)
	b, err := os.ReadFile("static/js/settings-appearance.js")
	if err != nil {
		t.Fatal(err)
	}
	groups := regexp.MustCompile(`(?s)const GROUPS = \[(.*?)\n  \];`).FindSubmatch(b)
	if groups == nil {
		t.Fatal("GROUPS not found in settings-appearance.js")
	}
	seen := map[string]int{}
	for _, m := range regexp.MustCompile(`\["(--[a-z0-9-]+)", "`).FindAllSubmatch(groups[1], -1) {
		seen[string(m[1])]++
	}
	for _, v := range vars {
		if seen[v] != 1 {
			t.Errorf("the editor lists %s %d times, want once", v, seen[v])
		}
		delete(seen, v)
	}
	for v := range seen {
		t.Errorf("the editor lists %s, which theme.js does not know", v)
	}

	// A token that nothing reads would be a setting that does nothing.
	var corpus strings.Builder
	for _, glob := range []string{"static/css/*.css", "static/js/*.js"} {
		files, _ := filepath.Glob(glob)
		for _, p := range files {
			switch filepath.Base(p) {
			case "tokens.css", "theme.js", "settings-appearance.js", "settings.css":
				continue
			}
			c, _ := os.ReadFile(p)
			corpus.Write(c)
		}
	}
	all := corpus.String()
	for _, v := range vars {
		if !strings.Contains(all, "var("+v+")") && !strings.Contains(all, `"`+v+`"`) {
			t.Errorf("nothing in the interface uses %s", v)
		}
	}
}

func TestThemeNamesAreTranslated(t *testing.T) {
	b, err := os.ReadFile("static/js/i18n-ar.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	var d map[string]string
	if err := json.Unmarshal([]byte(s[strings.Index(s, "UI.AR = ")+len("UI.AR = "):strings.Index(s, ";\n  // Short labels")]), &d); err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, tp := range loadThemes(t).Templates {
		if d[tp.Name] == "" {
			missing = append(missing, tp.Name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("template names without an Arabic entry: %v", missing)
	}
}
