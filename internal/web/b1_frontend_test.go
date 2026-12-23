// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"encoding/json"
	"testing"
)

// "What next" merges offers, failures, ambiguity, walls and insight actions into one list in a fixed order; citations
// (#e12) are read from the text of a note.
func TestWhatNextAndCitations(t *testing.T) {
	out := runNode(t, `
const fs=require("fs"),vm=require("vm");global.window=global;
const el=()=>({append(){},addEventListener(){}});
global.UI={el,kit:{panel(){},opts(){},hint(){}},fmt:(t,...a)=>{let i=0;return t.replace(/\{\}/g,()=>a[i++]);},word:(s)=>s,n:(x)=>String(x),clip:(s)=>s,
  BY_DESIGN:new Set(["bot_check","sign_in","forbidden"]),CAUSE:{},causeOf:(f)=>f.cause||"other",safeHref:(u)=>/^https?:/.test(u)?u:"",btn(){return el()}};
global.document={};
vm.runInThisContext(fs.readFileSync(JS+"/sec-next.js","utf8"));
const rep={target:{username:"x"},offers:[{type:"email",value:"a@b.c",why:"w",trust:"weak"},{type:"domain",value:"d.example",why:"stated twice",collector:"domain"},{type:"domain",value:"D.example",why:"dup"}],
 failures:[{module:"social",source:"A",cause:"timeout"},{module:"social",source:"B",cause:"timeout"},{module:"social",source:"A",cause:"timeout"},{module:"domain",source:"doh",cause:"timeout"},
  {module:"social",source:"W",cause:"bot_check",url:"https://w.example/x"},{module:"social",source:"J",cause:"bot_check",url:"javascript:alert(1)"}],
 ambiguity:"two fit",insights:{actions:[{priority:50,kind:"verify",title:"Look wider",why:"y",gain:"g"},{priority:90,kind:"rerun",title:"skip me"}]}};
const M={ids:[{score:0.6},{score:0.55}]};
const list=UI.nextSteps(rep,M);
console.log(JSON.stringify(list.map(s=>[s.kind,s.title])));
console.log(JSON.stringify(UI.nextSteps({},{ids:[]})));
// citations
const drawer=fs.readFileSync(JS+"/drawer.js","utf8");
const m=drawer.match(/const CITE = (\/.*\/g);/);
const CITE=eval(m[1]);
const ids=(t)=>[...new Set([...String(t).matchAll(CITE)].map(x=>x[1]))];
console.log(JSON.stringify([ids("see #e12 and #e3, again #e12; not #x1 or #e"),ids("")]));`)
	var lines [3]json.RawMessage
	i := 0
	for _, l := range splitLines(out) {
		if i < 3 {
			lines[i] = json.RawMessage(l)
			i++
		}
	}
	var list [][2]string
	if err := json.Unmarshal(lines[0], &list); err != nil {
		t.Fatal(err, out)
	}
	order := []string{}
	for _, x := range list {
		order = append(order, x[0])
	}
	exp := []string{"lead", "retry", "retry", "compare", "lead", "walls", "action"}
	if len(order) != len(exp) {
		t.Fatalf("order %v (want %v)\n%s", order, exp, out)
	}
	for i := range exp {
		if order[i] != exp[i] {
			t.Fatalf("order %v (want %v)", order, exp)
		}
	}
	if string(lines[1]) != "[]" {
		t.Errorf("empty case: %s", lines[1])
	}
	var cites [][]string
	if err := json.Unmarshal(lines[2], &cites); err != nil || len(cites[0]) != 2 || cites[0][0] != "e12" || cites[0][1] != "e3" || len(cites[1]) != 0 {
		t.Errorf("citations: %s %v", lines[2], err)
	}
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return append(out, cur)
}
