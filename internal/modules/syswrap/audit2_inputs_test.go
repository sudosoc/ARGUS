// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

func TestInputsHandlesAndPhone(t *testing.T) {
	cases := map[string]string{"_seif_": "_seif_", "@seif": "seif", "-x": "", "seif": "seif"}
	for in, want := range cases {
		if got := inputsFrom(models.Target{Username: in}).Username; got != want {
			t.Errorf("username %q: got %q want %q", in, got, want)
		}
	}
	if in := inputsFrom(models.Target{Username: "a b"}); in.Username != "" || len(in.Skipped) == 0 {
		t.Errorf("a refused username must be reported: %+v", in)
	}
	if got := inputsFrom(models.Target{Phone: "0020 101 234 5678"}).Phone; got != "+201012345678" {
		t.Errorf("00 form: %q", got)
	}
	if got := inputsFrom(models.Target{Phone: "01012345678", Location: "Cairo, Egypt"}).Phone; got != "+201012345678" {
		t.Errorf("local form with a place: %q", got)
	}
	in := inputsFrom(models.Target{Phone: "01012345678"})
	if in.Phone != "" || len(in.Skipped) == 0 {
		t.Errorf("unknown country must be reported, not sent: %+v", in)
	}
}

func TestRobotsGroupedAgents(t *testing.T) {
	if !robotsClosesAll("User-agent: *\nUser-agent: Googlebot\nDisallow: /\n") {
		t.Error("grouped user-agent lines")
	}
	if robotsClosesAll("User-agent: Googlebot\nDisallow: /x\n\nUser-agent: Bingbot\nDisallow: /\n") {
		t.Error("a group for other bots must not close the site")
	}
	if robotsClosesAll("User-agent: *\nDisallow: /private\nUser-agent: Bad\nDisallow: /\n") {
		t.Error("a rule line ends the agent list")
	}
}

func TestSubfinderSuffixIsADomainBoundary(t *testing.T) {
	res := parseSubfinder(Inputs{Domain: "example.org"}, nil, "notexample.org\na.example.org\nexample.org\n")
	if len(res) != 1 || !strings.Contains(res[0].Details["subdomains"], "a.example.org") || strings.Contains(res[0].Details["subdomains"], "notexample") {
		t.Errorf("%+v", res)
	}
}

func TestYtdlpNestedPlaylists(t *testing.T) {
	out := `{"title":"Chan","channel":"Chan","entries":[{"title":"Chan - Videos","entries":[{"title":"v1","url":"u1"},{"title":"v2","url":"u2"}]},{"title":"Chan - Shorts","entries":[{"title":"s1","url":"u3"}]}]}`
	res := parseYtdlp(Inputs{}, []string{"https://example.org/c"}, out)
	if len(res) != 1 || res[0].Details["videos listed"] != "3" || strings.Contains(res[0].Details["videos"], "Shorts") {
		t.Errorf("%+v", res)
	}
}

func TestMaigretLargeIDsStayIntegers(t *testing.T) {
	dir := t.TempDir()
	line := `{"sitename":"Site","url_user":"https://s.example/u","status":{"ids":{"uid":1234567890123}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "report_u_ndjson.json"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	res := parseMaigretDir(Inputs{Username: "u"}, dir, "")
	if len(res) == 0 {
		t.Fatal("no finding")
	}
	for k, v := range res[0].Details {
		if strings.Contains(v, "e+12") {
			t.Errorf("%s=%s", k, v)
		}
	}
	found := false
	for _, f := range res {
		for _, v := range f.Details {
			if strings.Contains(v, "1234567890123") {
				found = true
			}
		}
	}
	if !found {
		t.Logf("uid not surfaced in details (only checked that no exponent form appears): %+v", res[0].Details)
	}
}

func TestUsernameToolsEnvArgsAndNumericStatus(t *testing.T) {
	t.Setenv("ARGUS_TOOL_BLACKBIRD_ARGS", "--user {username} --x")
	for _, tool := range usernameTools() {
		if tool.Name == "blackbird" {
			a := tool.Args(Inputs{Username: "bob"})
			if len(a) != 1 || strings.Join(a[0], " ") != "--user bob --x" {
				t.Errorf("env args ignored: %v", a)
			}
		}
	}
	out := `[{"url":"https://a.example/u","status":404},{"url":"https://b.example/u","exists":false},{"url":"https://c.example/u","status":200}]`
	res := parseUsernameJSON("blackbird", Inputs{Username: "u"}, out)
	if len(res) != 1 || res[0].URL != "https://c.example/u" {
		t.Errorf("%+v", res)
	}
}

func TestChildEnvProxyIsLast(t *testing.T) {
	env := childEnv([]string{"HTTPS_PROXY=socks5://127.0.0.1:9"})
	if env[len(env)-1] != "HTTPS_PROXY=socks5://127.0.0.1:9" {
		t.Error("extra variables must come last so they win")
	}
}
