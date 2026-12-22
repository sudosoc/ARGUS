// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sanctions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

const sdnCSV = `1001,"PETROV, Ivan Sergeevich","individual","RUSSIA-EO14024","-0-","-0-","-0-","-0-","-0-","-0-","-0-","DOB 05 Mar 1970; nationality Russia"
1002,"ACME TRADING FZE","-0-","SDGT","-0-","-0-","-0-","-0-","-0-","-0-","-0-","-0-"
1003,"SMITH, John","individual","IRAN","-0-","-0-","-0-","-0-","-0-","-0-","-0-","-0-"
`
const altCSV = `1001,1,"aka","PETROV, Vanya","-0-"
1002,2,"aka","ACME TRADING LIMITED","-0-"
`
const unXML = `<?xml version="1.0"?><CONSOLIDATED_LIST><INDIVIDUALS>
<INDIVIDUAL><REFERENCE_NUMBER>QDi.001</REFERENCE_NUMBER><FIRST_NAME>Abdul</FIRST_NAME><SECOND_NAME>Rahman</SECOND_NAME><THIRD_NAME>Khan</THIRD_NAME><UN_LIST_TYPE>Al-Qaida</UN_LIST_TYPE>
<INDIVIDUAL_ALIAS><ALIAS_NAME>Abu Khan</ALIAS_NAME></INDIVIDUAL_ALIAS><NATIONALITY><VALUE>Afghanistan</VALUE></NATIONALITY></INDIVIDUAL>
</INDIVIDUALS><ENTITIES><ENTITY><REFERENCE_NUMBER>QDe.009</REFERENCE_NUMBER><FIRST_NAME>Northern Lights Foundation</FIRST_NAME><UN_LIST_TYPE>ISIL</UN_LIST_TYPE></ENTITY></ENTITIES></CONSOLIDATED_LIST>`

func TestParseOFAC(t *testing.T) {
	e := parseOFAC(strings.NewReader(sdnCSV), strings.NewReader(altCSV))
	if len(e) != 5 {
		t.Fatalf("%d entries: %+v", len(e), e)
	}
	if e[0].Name != "Ivan Sergeevich PETROV" || e[0].Kind != "individual" || !strings.Contains(e[0].Remarks, "1970") {
		t.Errorf("%+v", e[0])
	}
	if e[1].Kind != "entity" || e[1].Remarks != "" {
		t.Errorf("-0- must become empty: %+v", e[1])
	}
	if !e[3].Alias || e[3].Name != "Vanya PETROV" || e[3].ID != "1001" {
		t.Errorf("alias: %+v", e[3])
	}
}

func TestParseUN(t *testing.T) {
	e := parseUN(strings.NewReader(unXML))
	if len(e) != 3 || e[0].Name != "Abdul Rahman Khan" || !e[1].Alias || e[1].Name != "Abu Khan" || e[2].Kind != "entity" {
		t.Fatalf("%+v", e)
	}
	if !strings.Contains(e[0].Remarks, "Afghanistan") {
		t.Errorf("remarks: %q", e[0].Remarks)
	}
}

func TestMatching(t *testing.T) {
	ix := buildIndex(append(parseOFAC(strings.NewReader(sdnCSV), strings.NewReader(altCSV)), parseUN(strings.NewReader(unXML))...))
	if h := ix.matchPerson("Petrov Ivan"); len(h) == 0 {
		t.Error("order-insensitive person match")
	}
	if h := ix.matchPerson("Ivan Petrov"); len(h) == 0 {
		t.Error("person match")
	}
	if h := ix.matchPerson("Ivan Ivanov"); len(h) != 0 {
		t.Errorf("different surname must not match: %+v", h)
	}
	if h := ix.matchPerson("John"); h != nil {
		t.Error("single word names are too ambiguous to screen")
	}
	if h := ix.matchOrg("Acme Trading Ltd."); len(h) == 0 {
		t.Error("company match must ignore legal forms")
	}
	if h := ix.matchOrg("Acme Bakery"); len(h) != 0 {
		t.Error("different company")
	}
	if h := ix.matchOrg("Northern Lights Foundation"); len(h) == 0 {
		t.Error("UN entity")
	}
}

func TestScanEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sdn.csv":
			_, _ = w.Write([]byte(sdnCSV + strings.Repeat(" ", 100)))
		case "/alt.csv":
			_, _ = w.Write([]byte(altCSV + strings.Repeat(" ", 100)))
		case "/un.xml":
			_, _ = w.Write([]byte(unXML))
		case "/eu.xml":
			_, _ = w.Write([]byte(`<export><sanctionEntity logicalId="9"><subjectType code="person"/><nameAlias wholeName="Karl Example"/></sanctionEntity></export>` + strings.Repeat(" ", 100)))
		case "/uk.csv":
			_, _ = w.Write([]byte("Last Updated,01/03/2026\nName 6,Name 1,Group Type,Alias Type,Group ID,Regime\nEXAMPLE,Lena,Individual,Primary name,7,Test regime\n" + strings.Repeat(" ", 100)))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	oS, oA, oU := ofacSDN, ofacAlt, unList
	ofacSDN, ofacAlt, unList = []string{srv.URL + "/sdn.csv"}, []string{srv.URL + "/alt.csv"}, []string{srv.URL + "/un.xml"}
	oE, oK := euList, ukList
	euList, ukList = []string{srv.URL + "/eu.xml"}, []string{srv.URL + "/uk.csv"}
	defer func() { ofacSDN, ofacAlt, unList, euList, ukList = oS, oA, oU, oE, oK }()

	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(2, 2)
	defer p.Close()
	var got []models.Finding
	s := New()
	err := s.Scan(context.Background(), models.Target{FullName: "Ivan Petrov", Company: "Totally Clean Ltd"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { got = append(got, f) })
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Status != models.StatusUncertain || !strings.Contains(got[0].Details["listed entries"], "PETROV") || got[0].Details["important"] == "" {
		t.Errorf("hit: %+v", got[0])
	}
	if got[1].Status != models.StatusNotFound || !strings.Contains(got[1].Details["lists checked"], "OFAC SDN (") {
		t.Errorf("clean company: %+v", got[1])
	}
	if !strings.Contains(got[1].Details["lists checked"], "EU consolidated list (1 names)") || !strings.Contains(got[1].Details["lists checked"], "UK consolidated list (1 names)") {
		t.Errorf("EU and UK lists must be checked too: %v", got[1].Details["lists checked"])
	}
	// second scan must come from the cache even if the server is gone
	srv.Close()
	got = nil
	_ = s.Scan(context.Background(), models.Target{FullName: "Abdul Rahman Khan"}, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusUncertain {
		t.Errorf("cache: %+v", got)
	}
}

func TestScanReportsDownloadFailure(t *testing.T) {
	oS, oA, oU := ofacSDN, ofacAlt, unList
	ofacSDN, ofacAlt, unList = []string{"http://127.0.0.1:1/x"}, []string{"http://127.0.0.1:1/y"}, []string{"http://127.0.0.1:1/z"}
	oE, oK := euList, ukList
	euList, ukList = []string{"http://127.0.0.1:1/e"}, []string{"http://127.0.0.1:1/k"}
	defer func() { ofacSDN, ofacAlt, unList, euList, ukList = oS, oA, oU, oE, oK }()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	_ = New().Scan(context.Background(), models.Target{FullName: "Ivan Petrov"}, scanner.Deps{HTTP: c}, func(f models.Finding) { got = append(got, f) })
	if len(got) != 4 || got[0].Status != models.StatusError {
		t.Errorf("coverage gaps must be reported as errors: %+v", got)
	}
}

func TestCanRun(t *testing.T) {
	s := New()
	if !s.CanRun(models.Target{FullName: "A B"}) || !s.CanRun(models.Target{Company: "X"}) || s.CanRun(models.Target{FullName: "Madonna"}) {
		t.Error("CanRun")
	}
}

func TestParseEU(t *testing.T) {
	x := `<export><sanctionEntity logicalId="12"><regulation programme="UKR"/><subjectType code="person"/>
	<nameAlias wholeName="Ivan Ivanov"/><nameAlias wholeName="Ivan I. Ivanov"/><nameAlias wholeName="ivan ivanov"/></sanctionEntity>
	<sanctionEntity logicalId="13"><subjectType code="enterprise"/><nameAlias wholeName="Acme Arms LLC"/></sanctionEntity></export>`
	e := parseEU(strings.NewReader(x))
	if len(e) != 3 || e[0].Kind != "individual" || e[0].Alias || !e[1].Alias || e[0].Programs != "UKR" || e[2].Kind != "entity" || e[2].List != "EU consolidated list" {
		t.Fatalf("%+v", e)
	}
}

func TestParseUKFindsHeaderAfterDateLine(t *testing.T) {
	x := "Last Updated,01/03/2026\nName 6,Name 1,Name 2,Group Type,Alias Type,Group ID,Regime,Other Information\n" +
		"IVANOV,Ivan,,Individual,Primary name,555,Russia,born 1970\nIVANOV,Vanya,,Individual,AKA,555,Russia,\nACME ARMS LTD,,,Entity,Primary name,556,Russia,\n"
	e := parseUK(strings.NewReader(x))
	if len(e) != 3 || e[0].Name != "Ivan IVANOV" || e[0].Alias || !e[1].Alias || e[2].Kind != "entity" || e[0].ID != "555" {
		t.Fatalf("%+v", e)
	}
	if got := parseUK(strings.NewReader("a,b\n1,2\n")); len(got) != 0 {
		t.Fatal("a file without the expected headers must read nothing")
	}
}

func TestMatchingSpellingVariants(t *testing.T) {
	ix := buildIndex([]Entry{{List: "t", ID: "1", Name: "Seif Alsayed", Kind: "individual"}, {List: "t", ID: "2", Name: "Omar Hassan", Kind: "individual"}})
	if h := ix.matchPerson("Seif Elsayed"); len(h) != 1 || h[0].ID != "1" {
		t.Errorf("Elsayed must reach Alsayed: %+v", h)
	}
	if h := ix.matchPerson("Seif El Sayed"); len(h) != 1 {
		t.Errorf("spaced article: %+v", h)
	}
	if h := ix.matchPerson("Seif Hassan"); len(h) != 0 {
		t.Errorf("a different family name must not match: %+v", h)
	}
}
