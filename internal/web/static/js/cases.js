"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Saved cases (re-open, delete, compare two runs), side-by-side comparison of
// two candidate people, and the source-status (health) check.
(function () {
  const { $, el } = UI;
  const picked = new Set();

  // ----------------------------------------------------------- saved cases
  /** q: start with this text in the search across saved cases (the value menu's "Search the saved cases"). */
  UI.showCases = async function showCases(q) {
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
    if (typeof q === "string" && q.trim()) { sq.value = q.trim().slice(0, 120); doSearch(); }
    // Per-browser extras (a display name, tags, a pin) are kept next to the case id in this browser; the case file itself is not changed.
    const metaAll = () => { try { return JSON.parse(UI.store.get("case_meta", "{}")) || {}; } catch (e) { return {}; } };
    const metaOf = (id) => metaAll()[id] || {};
    const setMeta = (id, patch) => { const m = metaAll(); m[id] = { ...(m[id] || {}), ...patch }; UI.store.set("case_meta", JSON.stringify(m)); };
    const bytes = (n) => (!n ? "" : n < 1024 ? n + " B" : n < 1048576 ? Math.round(n / 1024) + " KB" : (n / 1048576).toFixed(1) + " MB");
    const nameOf = (c) => metaOf(c.id).name || c.title || "(no identifiers)";

    const cmp = UI.btn("Compare the two ticked cases", { cls: "sm", icon: "layers" });
    cmp.disabled = true;
    const pickNote = el("span", { class: "hint", role: "status" });
    const sync = () => {
      cmp.disabled = picked.size !== 2;
      const names = [...picked].map((id) => { const c = list.find((x) => x.id === id); return c ? nameOf(c) : id; });
      pickNote.textContent = picked.size === 0 ? "Tick two cases to compare what changed between them." : picked.size === 1 ? "1 of 2 chosen: " + UI.clip(names[0], 40) + ". Tick one more." : "Ready: " + UI.clip(names[0], 30) + " and " + UI.clip(names[1], 30);
    };
    cmp.addEventListener("click", () => compareCases([...picked]));
    body.append(el("div", { class: "detail-actions" }, cmp, pickNote));

    // filter and sort
    const filt = el("input", { type: "search", class: "input", placeholder: "Filter by name, tag or identifier…", "aria-label": "Filter saved cases" });
    const sortSel = el("select", { "aria-label": "Sort saved cases" },
      el("option", { value: "new", text: "Newest first" }), el("option", { value: "old", text: "Oldest first" }),
      el("option", { value: "name", text: "Name A to Z" }), el("option", { value: "find", text: "Most findings" }));
    try { const sv = UI.store.get("case_sort", "new"); if (["new", "old", "name", "find"].includes(sv)) sortSel.value = sv; } catch (e) { /* ignore */ }
    const count = el("span", { class: "hint", role: "status" });
    body.append(el("div", { class: "case-tools" }, filt, sortSel, count));
    const ul = el("ul", { class: "case-list" });
    body.append(ul);
    const pending = new Set(); // deleted in this drawer, waiting out the undo time

    const openCase = async (c, newTab) => {
      try {
        const r = await UI.api("/api/cases/" + c.id + "/open", { method: "POST" });
        if (newTab) { window.open("/#/" + encodeURIComponent(r.id) + "/pg-summary/", "_blank", "noopener"); return; }
        UI.closeDrawer(); UI.openScan(r.id);
      } catch (e) { UI.toast(e.message); }
    };
    const undoToast = (text, onUndo) => {
      const box = $("toasts");
      if (!box) return;
      const u = el("button", { type: "button", class: "btn xs", text: "Undo" });
      const t = el("div", { class: "toast undo" }, el("span", { text }), u);
      box.append(t);
      let off = false;
      u.addEventListener("click", () => { off = true; t.remove(); onUndo(); });
      setTimeout(() => { if (!off) t.remove(); }, 7000);
    };
    const removeCase = (c) => {
      if (!window.confirm(UI.tr ? UI.tr("Delete this saved case from disk? You can undo for a few seconds.") : "Delete this saved case from disk? You can undo for a few seconds.")) return;
      pending.add(c.id); picked.delete(c.id); draw();
      let undone = false;
      undoToast("Case deleted", () => { undone = true; pending.delete(c.id); draw(); });
      setTimeout(async () => {
        if (undone) return;
        try { await UI.api("/api/cases/" + c.id, { method: "DELETE" }); } catch (e) { UI.toast(e.message); }
        pending.delete(c.id);
        const i = list.findIndex((x) => x.id === c.id); if (i >= 0) list.splice(i, 1);
        draw();
      }, 7000);
    };

    function row(c) {
      const m = metaOf(c.id);
      const cb = el("input", { type: "checkbox", id: "cs-" + c.id, "aria-label": "Select for comparison" });
      cb.checked = picked.has(c.id);
      cb.addEventListener("change", () => { cb.checked ? picked.add(c.id) : picked.delete(c.id); if (picked.size > 2) { picked.delete([...picked][0]); draw(); return; } sync(); });
      const pin = UI.btn("", { cls: "sm pin-btn" + (m.pin ? " on" : ""), icon: "pin", title: m.pin ? "Unpin" : "Pin to the top", aria: m.pin ? "Unpin" : "Pin to the top" });
      pin.setAttribute("aria-pressed", String(!!m.pin));
      pin.addEventListener("click", () => { setMeta(c.id, { pin: !m.pin }); draw(); });
      const open = UI.btn("Open", { cls: "sm" });
      open.addEventListener("click", () => openCase(c, false));
      const tab = UI.btn("New tab", { cls: "sm", icon: "external", title: "Open this case in a new browser tab" });
      tab.addEventListener("click", () => openCase(c, true));
      const edit = UI.btn("Rename / tag", { cls: "sm", icon: "tag" });
      const del = UI.btn("Delete", { cls: "sm danger", icon: "trash" });
      del.addEventListener("click", () => removeCase(c));
      const li = el("li", { class: "case-row" + (m.pin ? " pinned" : "") }, cb);
      const meta = [UI.when(c.at), UI.n(c.findings) + " findings", c.identities + " people"];
      if (c.size) meta.push(bytes(c.size));
      const main = el("div", { class: "cr-main" },
        el("div", { class: "cr-title" }, el("b", { text: nameOf(c) }), pin),
        m.name && c.title ? el("div", { class: "muted", text: c.title }) : null,
        el("div", { class: "muted", text: meta.join(" · ") + (c.best ? " · best: " + c.best : "") }),
        (c.kinds || []).length || (m.tags || []).length ? el("div", { class: "chips" }, ...(c.kinds || []).map((k) => el("span", { class: "tag", text: k })),
          ...(m.tags || []).map((t) => { const b = el("button", { type: "button", class: "tag tag-btn", title: "Filter by this tag" }, UI.icon("tag"), el("span", { text: t })); b.addEventListener("click", () => { filt.value = t; draw(); }); return b; })) : null);
      const form = el("form", { class: "case-edit", hidden: "" });
      const nm = el("input", { type: "text", class: "input", value: m.name || "", maxlength: "80", placeholder: "Display name (this browser only)", "aria-label": "Display name" });
      const tg = el("input", { type: "text", class: "input", value: (m.tags || []).join(", "), maxlength: "120", placeholder: "Tags, separated by commas", "aria-label": "Tags" });
      const ok = UI.btn("Save", { cls: "sm primary", icon: "check" }); ok.type = "submit";
      form.append(nm, tg, ok);
      form.addEventListener("submit", (e) => {
        e.preventDefault();
        setMeta(c.id, { name: nm.value.trim(), tags: tg.value.split(",").map((x) => x.trim()).filter(Boolean).slice(0, 6) });
        draw();
      });
      edit.addEventListener("click", () => { form.hidden = !form.hidden; if (!form.hidden) nm.focus(); });
      main.append(form, el("div", { class: "chips" }, open, tab, edit, del));
      li.append(main);
      return li;
    }
    function draw() {
      const q = filt.value.trim().toLowerCase();
      const by = sortSel.value;
      UI.store.set("case_sort", by);
      let rows = list.filter((c) => !pending.has(c.id));
      if (q) rows = rows.filter((c) => (nameOf(c) + " " + c.title + " " + (metaOf(c.id).tags || []).join(" ") + " " + (c.kinds || []).join(" ")).toLowerCase().includes(q));
      const cmpf = { new: (a, b) => (a.at < b.at ? 1 : -1), old: (a, b) => (a.at > b.at ? 1 : -1), name: (a, b) => nameOf(a).localeCompare(nameOf(b)), find: (a, b) => b.findings - a.findings }[by];
      rows.sort((a, b) => (!!metaOf(b.id).pin - !!metaOf(a.id).pin) || cmpf(a, b));
      ul.replaceChildren(...(rows.length ? rows.map(row) : [el("li", { class: "empty-line", text: "No saved case matches this filter." })]));
      count.textContent = rows.length + " of " + (list.length - pending.size) + " shown";
      sync();
    }
    filt.addEventListener("input", UI.debounce(draw, 120));
    sortSel.addEventListener("change", draw);
    draw();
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
    const swap = UI.btn("Swap", { cls: "sm", icon: "sort", title: "Swap the two people (left and right)" });
    swap.addEventListener("click", () => UI.compareIdentities(b, a));
    out.push(el("div", { class: "cmp-picker" },
      el("div", { class: "cmp-side" }, el("span", { class: "muted", text: "Person A" }), el("b", { text: a.label })),
      swap,
      el("div", { class: "cmp-side" }, el("span", { class: "muted", text: "Person B" }), el("b", { text: b.label }))));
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
