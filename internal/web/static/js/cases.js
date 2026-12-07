"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Saved cases (re-open, delete, compare two runs), side-by-side comparison of
// two candidate people, and the source-status (health) check.
(function () {
  const { $, el } = UI;
  const picked = new Set();

  // ----------------------------------------------------------- saved cases
  UI.showCases = async function showCases() {
    const body = UI.openDrawer("Saved cases", "stored on this machine");
    body.append(el("p", { class: "hint", text: "Every finished investigation is saved in this machine's user data folder (mode 0600). Tick two cases and press Compare to see what was added or removed between them." }));
    let list;
    try { list = await UI.api("/api/cases"); } catch (e) { body.append(UI.emptyState("alert", "Could not list cases", e.message)); return; }
    if (!list.length) { body.append(UI.emptyState("folder", "No saved cases yet", "They appear here after an investigation finishes.")); return; }
    const sq = el("input", { type: "search", class: "input", placeholder: "Search inside every saved case (a name, handle, e-mail, text)…", "aria-label": "Search inside every saved case" });
    const sres = el("div", { class: "case-search-res" });
    const doSearch = async () => {
      const q = sq.value.trim();
      if (q.length < 3) { sres.replaceChildren(); return; }
      let hits;
      try { hits = await UI.api("/api/cases/search?q=" + encodeURIComponent(q)); } catch (e) { sres.replaceChildren(el("p", { class: "hint", text: e.message })); return; }
      if (sq.value.trim() !== q) return;
      sres.replaceChildren(hits.length ? el("ul", { class: "case-list" }, ...hits.map((h) => {
        const open = UI.btn("Open", { cls: "sm" });
        open.addEventListener("click", async () => { try { const r = await UI.api("/api/cases/" + h.case + "/open", { method: "POST" }); UI.closeDrawer(); UI.openScan(r.id); } catch (e) { UI.toast(e.message); } });
        return el("li", { class: "case-row" }, el("div", { class: "cr-main" }, el("b", { text: h.title || h.case }), el("div", { class: "muted", text: UI.when(h.at) + " · " + h.where }), el("div", { text: h.snippet })), el("div", { class: "chips" }, open));
      })) : el("p", { class: "hint", text: "Not found in any saved case." }));
    };
    sq.addEventListener("input", UI.debounce(doSearch, 300));
    body.append(el("p", { class: "hint", text: "The search runs on this machine only, across the targets, accounts, people, posts, notes and findings of every saved case. It shows where else you have already met a name or handle." }), sq, sres);
    const cmp = UI.btn("Compare the two ticked cases", { cls: "sm", icon: "layers" });
    cmp.disabled = true;
    const sync = () => { cmp.disabled = picked.size !== 2; };
    cmp.addEventListener("click", () => compareCases([...picked]));
    body.append(el("div", { class: "detail-actions" }, cmp));
    const ul = el("ul", { class: "case-list" });
    for (const c of list) {
      const cb = el("input", { type: "checkbox", id: "cs-" + c.id, "aria-label": "Select for comparison" });
      cb.checked = picked.has(c.id);
      cb.addEventListener("change", () => { cb.checked ? picked.add(c.id) : picked.delete(c.id); if (picked.size > 2) { picked.delete([...picked][0]); showCases(); return; } sync(); });
      const open = UI.btn("Open", { cls: "sm" });
      open.addEventListener("click", async () => {
        try { const r = await UI.api("/api/cases/" + c.id + "/open", { method: "POST" }); UI.closeDrawer(); UI.openScan(r.id); } catch (e) { UI.toast(e.message); }
      });
      const del = UI.btn("Delete", { cls: "sm danger", icon: "trash" });
      del.addEventListener("click", async () => {
        if (!window.confirm("Delete this saved case from disk?")) return;
        try { await UI.api("/api/cases/" + c.id, { method: "DELETE" }); picked.delete(c.id); showCases(); } catch (e) { UI.toast(e.message); }
      });
      ul.append(el("li", { class: "case-row" }, cb, el("div", { class: "cr-main" },
        el("b", { text: c.title || "(no identifiers)" }),
        el("div", { class: "muted", text: `${UI.when(c.at)} · ${UI.n(c.findings)} findings · ${c.identities} people${c.best ? " · best: " + c.best : ""}` }),
        el("div", { class: "chips" }, open, del))));
    }
    body.append(ul);
    sync();
  };

  const entKey = (e) => e.type + ": " + e.value;
  const finKey = (f) => (f.module || "") + " / " + f.source + (f.url ? " · " + f.url : "");

  async function compareCases(ids) {
    const body = UI.openDrawer("Compare cases", "what changed between two runs");
    body.append(el("p", { class: "hint", text: "Loading…" }));
    let a, b;
    try { [a, b] = await Promise.all(ids.map((id) => UI.api("/api/cases/" + id))); } catch (e) { body.replaceChildren(UI.emptyState("alert", "Could not load", e.message)); return; }
    if (new Date(a.started_at) > new Date(b.started_at)) [a, b] = [b, a]; // a = older
    body.replaceChildren();
    body.append(UI.kvTable({ Older: UI.when(a.started_at), Newer: UI.when(b.started_at) }));
    const diff = (xs, ys, key) => {
      const A = new Set(xs.map(key)), B = new Set(ys.map(key));
      return { added: [...B].filter((k) => !A.has(k)), removed: [...A].filter((k) => !B.has(k)) };
    };
    const hits = (r) => (r.findings || []).filter((f) => f.status === "found" || f.status === "uncertain");
    const ga = a.geo && a.geo.consensus, gb = b.geo && b.geo.consensus;
    if (ga !== gb) body.append(el("div", { class: "callout warn" }, UI.icon("alert"), el("span", { text: `Location changed: ${ga || "none"} → ${gb || "none"}` })));
    const la = (a.identities && a.identities[0] || {}).label, lb = (b.identities && b.identities[0] || {}).label;
    if (la !== lb) body.append(el("div", { class: "callout warn" }, UI.icon("alert"), el("span", { text: `Best match changed: ${la || "none"} → ${lb || "none"}` })));
    for (const [title, d] of [["Entities (e-mails, domains, accounts…)", diff(a.entities || [], b.entities || [], entKey)], ["Findings", diff(hits(a), hits(b), finKey)]]) {
      body.append(el("h4", { class: "dsec-title" }, title, el("span", { class: "count", text: `+${d.added.length} / −${d.removed.length}` })));
      const ul = el("ul", { class: "difflist" });
      d.added.forEach((x) => ul.append(el("li", { class: "add" }, el("span", { class: "dmark", text: "+" }), x)));
      d.removed.forEach((x) => ul.append(el("li", { class: "del" }, el("span", { class: "dmark", text: "−" }), x)));
      if (!d.added.length && !d.removed.length) ul.append(el("li", { class: "muted", text: "no change" }));
      body.append(ul);
    }
  }

  // ------------------------------------------------- compare two candidates
  UI.compareIdentities = async function compareIdentities(a, b) {
    const body = UI.openDrawer("Compare people", "how likely they are one person, and what is different");
    body.append(el("div", { class: "skel skel-line" }), el("div", { class: "skel skel-line" }));
    let cmp = null;
    try { cmp = await UI.api("/api/scans/" + UI.S.id + "/compare?a=" + a.id + "&b=" + b.id); } catch (e) { cmp = null; }
    const out = [];
    const VERDICT = { same: "Almost certainly the same person", likely: "Likely the same person", possible: "Possibly the same person", unlikely: "Probably different people" };
    if (cmp) {
      const pct = Math.round(cmp.score * 100);
      out.push(el("div", { class: "cmp-verdict v-" + cmp.verdict },
        el("div", { class: "cv-t" }, el("b", { text: VERDICT[cmp.verdict] || cmp.verdict }), el("span", { class: "num", text: pct + "%" })), UI.meter(pct),
        el("p", { class: "hint", text: "From the signals below: each one is how convincing it would be alone, they are combined, and what speaks against lowers the result. A lead to check, not a verdict." })));
      if ((cmp.photos || []).length) {
        const pp = cmp.photos[0];
        const pic = (u) => el("figure", { class: "cmp-pic" }, UI.queueImg(el("img", { alt: "picture", class: "cmp-img" }, null), u, true));
        out.push(el("div", { class: "cmp-pics" }, pic(pp.a), pic(pp.b),
          el("p", { class: "hint", text: pp.kind === "identical" ? "The same picture." : pp.kind === "near" ? "Almost the same picture (a crop, resize or recolour)." : "Pictures that look alike." + " " + pp.distance + " of 64 fingerprint bits differ." })));
      }
      if ((cmp.missing || []).length) {
        const ul = el("ul", { class: "plain" });
        cmp.missing.forEach((m) => ul.append(el("li", { text: m })));
        out.push(el("div", { class: "callout" }, el("b", { text: "Evidence that is missing" }), ul));
      }
      const rows = (cmp.signals || []).map((s) => el("tr", {}, el("td", { class: "nowrap" }, el("span", { class: "tag " + (s.effect === "against" ? "bad" : ""), text: s.effect === "for" ? "for" : s.effect === "against" ? "against" : "note" })), el("td", { text: s.name }), el("td", { class: "num", text: s.weight ? Math.round(s.weight * 100) + "%" : "" }), el("td", { text: s.detail })));
      if (rows.length) out.push(el("div", { class: "tablewrap" }, el("table", { class: "ctable" }, el("thead", {}, el("tr", {}, ...["", "Signal", "Weight", "What was seen"].map((h) => el("th", { scope: "col", text: h })))), el("tbody", {}, ...rows))));
      else out.push(el("p", { class: "hint", text: "Nothing in common was found." }));
      if ((cmp.accounts || []).length) {
        out.push(el("h3", { class: "fsec-h", text: "Their accounts" }), el("div", { class: "tablewrap" }, el("table", { class: "ctable" },
          el("thead", {}, el("tr", {}, ...["Accounts", "Verdict", "Score", "Why"].map((h) => el("th", { scope: "col", text: h })))),
          el("tbody", {}, ...cmp.accounts.map((x) => el("tr", {}, el("td", { text: x.a + " ~ " + x.b }), el("td", { text: x.verdict }), el("td", { class: "num", text: Math.round(x.score * 100) + "%" }), el("td", { text: (x.signals || []).map((s) => s.reason).join("; ") })))))));
      }
      if ((cmp.advice || []).length) out.push(el("div", { class: "callout" }, UI.icon("check"), el("span", {}, el("b", { text: "To settle it: " }), cmp.advice.join(" "))));
    }
    const rows = [["headlines", "Role"], ["employers", "Employers"], ["locations", "Location"], ["education", "Education"], ["emails", "E-mail"],
      ["phones", "Phone"], ["usernames", "Accounts"], ["websites", "Websites"], ["interests", "Interests"]];
    const tbl = el("table", { class: "ctable cmp" }, el("thead", {}, el("tr", {}, el("th", { scope: "col", text: "" }), el("th", { scope: "col", text: a.label }), el("th", { scope: "col", text: b.label }))));
    const tb = el("tbody");
    const norm = (s) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, " ").trim();
    const cell = (facts, others) => {
      const td = el("td");
      const set = new Set((others || []).map((f) => norm(f.value)));
      for (const f of (facts || []).slice(0, 6)) {
        const same = set.has(norm(f.value));
        td.append(el("div", { class: same ? "same" : "differs" }, el("span", { class: "dmark", text: same ? "=" : "≠" }), f.value));
      }
      return td;
    };
    tb.append(el("tr", {}, el("th", { scope: "row", text: "Match score" }), el("td", { class: "num", text: Math.round(a.score * 100) + "%" }), el("td", { class: "num", text: Math.round(b.score * 100) + "%" })));
    for (const [k, label] of [["names", "Names"], ...rows]) {
      if (!(a[k] || []).length && !(b[k] || []).length) continue;
      tb.append(el("tr", {}, el("th", { scope: "row", text: label }), cell(a[k], b[k]), cell(b[k], a[k])));
    }
    tb.append(el("tr", {}, el("th", { scope: "row", text: "Sources" }), el("td", { text: (a.records || []).map((r) => r.platform).join(" · ") }), el("td", { text: (b.records || []).map((r) => r.platform).join(" · ") })));
    tbl.append(tb);
    out.push(el("h3", { class: "fsec-h", text: "Side by side" }), el("p", { class: "hint", text: "Lines marked = are stated by both. Values on only one side (≠) are what tells the two people apart." }), el("div", { class: "tablewrap" }, tbl));
    body.replaceChildren(...out);
  };

  // --------------------------------------------------------- source status
  UI.showHealth = async function showHealth() {
    const body = UI.openDrawer("Source status", "reachability of the public services used");
    const head = el("div", { class: "dhead" }, el("b", { class: "num", text: "Checking…" }));
    const note = el("p", { class: "hint", text: "Each service is asked once and has 8 seconds to answer; results appear as they arrive. A source that is down or blocking returns nothing, which is not the same as 'no data exists'." });
    const tbl = el("table", { class: "ctable" }, el("thead", {}, el("tr", {}, ...["Status", "Service", "Used by", "Time"].map((h) => el("th", { scope: "col", text: h })))));
    const tb = el("tbody");
    tbl.append(tb);
    const capBtn = UI.btn("Collector capabilities", { cls: "sm", icon: "list" });
    capBtn.addEventListener("click", () => UI.showCapabilities());
    const stBtn = UI.btn("Run self-test", { cls: "sm", icon: "pulse" });
    stBtn.addEventListener("click", () => UI.showSelfTest());
    body.append(head, note, el("div", { class: "row" }, capBtn, stBtn), el("div", { class: "tablewrap" }, tbl));
    const rows = [];
    const draw = (finished) => {
      const down = rows.filter((r) => !r.ok).length;
      head.replaceChildren(el("b", { class: "num", text: `${rows.length - down}/${rows.length} reachable` }),
        finished ? (down ? el("span", { class: "tag bad" }, UI.icon("alert"), `${down} not responding`) : el("span", { class: "tag" }, UI.icon("check"), "all reachable"))
          : el("span", { class: "muted", text: `${UI.n(rows.length)} checked so far…` }));
      tb.replaceChildren(...[...rows].sort((a, b) => a.ok - b.ok || a.name.localeCompare(b.name)).map((r) =>
        el("tr", { class: r.ok ? "" : "down" },
          el("td", { class: "nowrap" }, r.ok ? UI.icon("check") : UI.icon("alert"), " " + (r.ok ? "OK " + r.status : "Down")),
          el("td", {}, el("div", { text: r.name }), r.ok ? null : el("div", { class: "hint", text: UI.clip(r.error || "", 100) })),
          el("td", { class: "muted", text: r.used_by }), el("td", { class: "num", text: r.ms + " ms" }))));
    };
    try {
      const resp = await fetch("/api/health?stream=1", { credentials: "same-origin", headers: { "X-Requested-With": "argus" } });
      if (!resp.ok || !resp.body) throw new Error("HTTP " + resp.status);
      const rd = resp.body.getReader(), dec = new TextDecoder();
      let buf = "";
      for (;;) {
        const { value, done } = await rd.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let nl;
        while ((nl = buf.indexOf("\n")) >= 0) {
          const line = buf.slice(0, nl).trim();
          buf = buf.slice(nl + 1);
          if (line) { try { rows.push(JSON.parse(line)); } catch (e) { /* partial line */ } }
        }
        draw(false);
      }
      draw(true);
    } catch (e) {
      if (!rows.length) body.replaceChildren(UI.emptyState("alert", "Status check failed", e.message));
      else draw(true);
    }
  };

  // Runs each collector against a well-known public account or domain and shows pass / nothing / blocked / error per collector.
  UI.showSelfTest = async function showSelfTest() {
    const body = UI.openDrawer("Self-test", "each collector against a known public account");
    const head = el("div", { class: "dhead" }, el("b", { class: "num", text: "Running…" }));
    body.append(head, el("p", { class: "hint", text: "Reads only public pages of well-known accounts and domains (octocat, telegram, example.org, 1.1.1.1). It signs in nowhere and runs no collector that copies content. Pass: the collector returned what it should. Nothing: it answered but found nothing. Blocked: checks failed (the causes are listed). A failure here means this machine or network cannot use that collector, not that the person you search has no data." }));
    const tbl = el("table", { class: "ctable" }, el("thead", {}, el("tr", {}, ...["Result", "Collector", "Known subject", "Expected", "Found", "Why"].map((h) => el("th", { scope: "col", text: h })))));
    const tb = el("tbody");
    tbl.append(tb);
    body.append(el("div", { class: "tablewrap" }, tbl));
    const rows = [];
    const LABEL = { pass: ["Pass", "ok"], empty: ["Nothing found", "mod"], blocked: ["Blocked", "bad"], error: ["Error", "bad"] };
    const draw = (finished) => {
      const ok = rows.filter((r) => r.status === "pass").length;
      head.replaceChildren(el("b", { class: "num", text: `${ok}/${rows.length} pass` }), el("span", { class: "muted", text: finished ? "finished" : "running…" }));
      tb.replaceChildren(...[...rows].sort((a, b) => (a.status === "pass") - (b.status === "pass") || a.module.localeCompare(b.module)).map((r) => {
        const [lbl, cls] = LABEL[r.status] || [r.status, ""];
        return el("tr", {}, el("td", {}, el("span", { class: "tag " + cls, text: lbl })), el("td", { class: "mono", text: r.module }), el("td", { text: r.subject }),
          el("td", { class: "muted", text: r.want }), el("td", { class: "r num", text: UI.n(r.found) }), el("td", { class: "muted", text: r.error || r.causes || (r.status === "pass" ? "" : "no answer and no error") }));
      }));
    };
    try {
      const resp = await fetch("/api/selftest", { method: "POST", credentials: "same-origin", headers: { "X-Requested-With": "argus" } });
      if (!resp.ok || !resp.body) throw new Error("HTTP " + resp.status);
      const rd = resp.body.getReader(), dec = new TextDecoder();
      let buf = "";
      for (;;) {
        const { value, done } = await rd.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        let nl;
        while ((nl = buf.indexOf("\n")) >= 0) {
          const line = buf.slice(0, nl).trim();
          buf = buf.slice(nl + 1);
          if (line) { try { rows.push(JSON.parse(line)); } catch (e) { /* partial line */ } }
        }
        draw(false);
      }
      draw(true);
    } catch (e) {
      if (!rows.length) body.replaceChildren(UI.emptyState("alert", "Self-test failed", e.message));
      else draw(true);
    }
  };
})();
