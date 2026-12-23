// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func staticJS(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("static", "js", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func arabicDict(t *testing.T) map[string]string {
	t.Helper()
	s := staticJS(t, "i18n-ar.js")
	i := strings.Index(s, "UI.AR = ")
	j := strings.Index(s, ";\n  // Short labels")
	var d map[string]string
	if err := json.Unmarshal([]byte(s[i+len("UI.AR = "):j]), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// A key with a space around it can never match: the translator looks up the trimmed text of a node.
func TestAudit2DictionaryKeysAreTrimmed(t *testing.T) {
	for k := range arabicDict(t) {
		if k != strings.TrimSpace(k) {
			t.Errorf("key has leading or trailing space: %q", k)
		}
	}
}

// Strings the audit found without an Arabic entry (concatenated prefixes became templates).
func TestAudit2NewArabicEntries(t *testing.T) {
	d := arabicDict(t)
	for _, k := range []string{"Could not save: {}", "Could not stop: {}", "Could not list saved cases: {}", "Copy {}", "via {}", "Against: {}", "Earliest seen: {}",
		"Events per hour (UTC)", "Weekday × hour", "Filter this table", "Select for comparison", "Only Bitcoin and Ethereum addresses are supported.", "Check the details",
		"Delete this saved case from disk? You can undo for a few seconds."} {
		if strings.TrimSpace(d[k]) == "" {
			t.Errorf("no Arabic entry for %q", k)
		}
	}
}

func runNode(t *testing.T, script string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir, _ := filepath.Abs(filepath.Join("static", "js"))
	f := filepath.Join(t.TempDir(), "t.js")
	if err := os.WriteFile(f, []byte("const JS="+jsString(dir)+";\n"+script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, f).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func jsString(s string) string { b, _ := json.Marshal(s); return string(b) }

// Generic templates ("{} of {}", "{} photos") must not rewrite data text; numbers still translate; "$$" in data survives.
func TestAudit2TranslatorLeavesDataAlone(t *testing.T) {
	out := runNode(t, `
const fs=require("fs"),vm=require("vm");global.window=global;global.UI={};
const dom={documentElement:{},readyState:"complete",addEventListener(){},body:{nodeType:1,tagName:"BODY",hasAttribute:()=>false,firstChild:null}};global.document=dom;
global.localStorage={getItem:()=>"ar"};global.location={};global.MutationObserver=function(){this.observe=()=>{}};
vm.runInThisContext(fs.readFileSync(JS+"/i18n-ar.js","utf8"));vm.runInThisContext(fs.readFileSync(JS+"/i18n.js","utf8"));
const r={};for(const s of ["Bank of America","Lord of the Rings","I love photos","3 of 9","12 photos","Sends to:","Could not save: disk full","Open Instagram"])r[s]=UI.tr(s);
console.log(JSON.stringify(r));`)
	var r map[string]string
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err, out)
	}
	for _, s := range []string{"Bank of America", "Lord of the Rings", "I love photos"} {
		if r[s] != s {
			t.Errorf("%q was rewritten to %q", s, r[s])
		}
	}
	for _, s := range []string{"3 of 9", "12 photos", "Sends to:", "Could not save: disk full", "Open Instagram"} {
		if r[s] == s {
			t.Errorf("%q was not translated", s)
		}
	}
}

func TestAudit2StatNumberDecimalComma(t *testing.T) {
	out := runNode(t, `
const fs=require("fs"),vm=require("vm");global.window=global;global.UI={el:()=>({}),lang:"en"};global.document={};
vm.runInThisContext(fs.readFileSync(JS+"/acctblock.js","utf8"));
console.log(JSON.stringify(["1,5 K","1,234","12,5","1,2M","123456789012345678901234567890"].map(UI.statNumber)));`)
	if out != "[1500,1234,12.5,1200000,null]" {
		t.Errorf("statNumber = %s", out)
	}
}

// The form accepts exactly what the server accepts: Bitcoin and Ethereum.
func TestAudit2WalletRuleMatchesServer(t *testing.T) {
	src := staticJS(t, "form-assist.js")
	m := regexp.MustCompile(`const WALLET = (/.*/);`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("WALLET rule not found")
	}
	out := runNode(t, `const W=`+m[1]+`;
console.log(JSON.stringify(["0x`+strings.Repeat("a", 40)+`","1BoatSLRHtKNngkdXEeobR76b53LETtpyT","bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq","7EcDhSYGxXyscszYEp35KHN8vvw3svAuLKTzXwCFLtV","TQn9Y2khEsLJW1ChVWFMSMeRDow5KcbLSE"].map(a=>W.test(a))));`)
	if out != "[true,true,true,false,false]" {
		t.Errorf("wallet rule = %s", out)
	}
}

func TestAudit2SourceGuards(t *testing.T) {
	// motion preference applies to explicit smooth scrolls
	for _, f := range []string{"sec-posts.js", "v-overview.js"} {
		for _, line := range strings.Split(staticJS(t, f), "\n") {
			if strings.Contains(line, `behavior: "smooth"`) && !strings.Contains(line, "reducedMotion") {
				t.Errorf("%s: smooth scroll ignores reduced motion: %s", f, strings.TrimSpace(line))
			}
		}
	}
	// a windowed table set aside by the drawer is not destroyed
	if strings.Contains(staticJS(t, "vlist.js"), "!table.isConnected && rowH) destroy()") {
		t.Error("vlist destroys a detached table")
	}
	// zoom buttons that disable themselves must not drop the viewer's keyboard focus
	if !strings.Contains(staticJS(t, "lightbox.js"), "document.activeElement.disabled) root.focus()") {
		t.Error("lightbox does not take focus back from a disabled zoom button")
	}
	// one Escape closes one thing
	if !strings.Contains(staticJS(t, "core.js"), "e.preventDefault(); return; } // preventDefault: the drawer") || !strings.Contains(staticJS(t, "drawer.js"), "!e.defaultPrevented") {
		t.Error("Escape closes the popover and the drawer together")
	}
	// the picture group of a known photo survives group: 0 from a caller
	for _, f := range []string{"detail.js", "lightbox.js"} {
		if !strings.Contains(staticJS(t, f), "group: ") || !strings.Contains(staticJS(t, f), ".group || known.group") {
			t.Errorf("%s lets group:0 wipe the known group", f)
		}
	}
	// the posts page does not repeat one empty message four times
	posts := staticJS(t, "sec-posts.js")
	if n := strings.Count(posts, "always: true"); n != 1 {
		t.Errorf("sec-posts.js has %d always-sections, want 1", n)
	}
	// the image queue keeps no element for a finished picture
	if !strings.Contains(staticJS(t, "state.js"), "e.imgs = [];") {
		t.Error("queueImg keeps finished elements")
	}
	// the plan drawer says when aggressive mode is on, and keeps opt-in ticks from the form
	plan := staticJS(t, "plan.js")
	if !strings.Contains(plan, "body.aggressive") || !strings.Contains(plan, "allowed.has(c.name)))") {
		t.Error("plan drawer misses the aggressive note or the opt-in ticks")
	}
}

func TestAudit2CSSMobileAndRTL(t *testing.T) {
	b, _ := os.ReadFile("static/css/layout.css")
	css := string(b)
	for _, want := range []string{".topbar .btn, .topbar .scan-pill { flex: none; }", "@media (pointer: coarse)", "font-size: 16px", "unicode-bidi: isolate; }"} {
		if !strings.Contains(css, want) {
			t.Errorf("layout.css lacks %q", want)
		}
	}
	if strings.Contains(css, "unicode-bidi: plaintext") {
		t.Error(".ar still uses plaintext bidi")
	}
	if regexp.MustCompile(`\.sub \{[^}]*text-align: left`).MatchString(css) {
		t.Error(".sub is left-aligned in RTL")
	}
}
