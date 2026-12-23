// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package sanctions

import (
	"fmt"
	"strings"
	"testing"
)

func TestExactEntryNotHiddenBehindEight(t *testing.T) {
	var es []Entry
	for i := 0; i < 20; i++ {
		es = append(es, Entry{Name: fmt.Sprintf("Mohamed Xx%c Ali", 'a'+i), Kind: "individual", List: "OFAC", ID: fmt.Sprint(i)})
	}
	es = append(es, Entry{Name: "Mohamed Ali", Kind: "individual", List: "UN", ID: "999"})
	ix := buildIndex(es)
	hits := ix.matchPerson("Mohamed Ali")
	f := hitFinding("person", "Mohamed Ali", hits, nil)
	if f.Details["matches"] != "21" || !strings.Contains(f.Details["listed entries"], "#999") || f.Details["not shown"] == "" {
		t.Errorf("%+v", f.Details)
	}
	if !strings.Contains(strings.Split(f.Details["listed entries"], "\n")[0], "#999") || !strings.Contains(f.Details["listed entries"], "identical name") {
		t.Errorf("exact entry must lead and be labelled: %s", f.Details["listed entries"])
	}
}

func TestSpellingLabelAndConfidence(t *testing.T) {
	f := hitFinding("person", "Youssef Khalid", []Entry{{Name: "YUSUF KHALED", Kind: "individual", List: "UN", ID: "1"}}, nil)
	if !strings.Contains(f.Details["listed entries"], "different spelling") || f.Confidence != 0.4 {
		t.Errorf("%v %v", f.Details, f.Confidence)
	}
}
