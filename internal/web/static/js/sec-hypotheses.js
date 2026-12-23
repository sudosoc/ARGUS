"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Hypothesis board: the analyst's own claims ("these two accounts are one person"), each with evidence for and against.
// ARGUS computes nothing from it; it keeps the reasoning beside the evidence and carries it into the saved case and the reports.
(function () {
  const { el } = UI;
  const K = UI.kit;
  let timer = null;

  const list = () => { const r = UI.S && UI.S.report; if (!r) return []; r.hypotheses = r.hypotheses || []; return r.hypotheses; };
  const save = (status) => {
    clearTimeout(timer);
    if (status) status.textContent = "Saving…";
    const id = UI.S.id;
    timer = setTimeout(async () => {
      try { await UI.api(`/api/scans/${id}/hypotheses`, { method: "POST", body: JSON.stringify({ hypotheses: list() }) }); if (status) status.textContent = "Saved with the case"; }
      catch (e) { if (status) status.textContent = "Could not save: " + e.message; }
    }, 600);
  };
  const newId = () => "h" + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);

  const board = { id: "hypotheses", label: "Hypothesis board", icon: "layers", group: "Your analysis", always: true, count: () => list().length,
    render(page) {
      if (!UI.notes.ready()) { page.append(K.hint("The board can be used once the scan has finished.")); return; }
      if (UI.syncAnalysis) UI.syncAnalysis(); // a reload may have shown an older board than the one saved
      const status = el("span", { class: "hint" });
      const host = el("div", {});
      const draw = () => {
        host.replaceChildren();
        const hs = list();
        if (!hs.length) host.append(K.empty("layers", "No hypotheses yet", "A hypothesis is a claim you are testing, for example “the Example Code and Example Blog accounts are one person”.", "add one, then attach what supports it and what speaks against it."));
        for (const h of hs) host.append(card(h, draw, status));
      };
      const add = UI.btn("Add a hypothesis", { cls: "sm", icon: "plus" });
      add.addEventListener("click", () => { if (list().length >= 30) { UI.toast("At most 30 hypotheses"); return; } list().push({ id: newId(), title: "", status: "open", evidence: [] }); draw(); });
      page.append(K.panel("Hypothesis board", "layers", K.hint("Your own working claims. Each one keeps what supports it and what speaks against it, with a pointer to the page or account. Similarity is never proof: write down what would settle it."), el("div", { class: "detail-actions" }, add, status)), host);
      draw();
    } };

  function card(h, redraw, status) {
    const title = el("input", { type: "text", class: "input", maxlength: "200", placeholder: "The claim you are testing…", "aria-label": "Hypothesis", value: h.title });
    title.addEventListener("input", () => { h.title = title.value; save(status); });
    const st = el("select", { "aria-label": "Status" }, ...[["open", "Open"], ["supported", "Supported"], ["refuted", "Refuted"]].map(([v, l]) => el("option", { value: v, text: l, selected: v === h.status ? "" : null })));
    st.addEventListener("change", () => { h.status = st.value; save(status); });
    const del = UI.btn("Remove", { cls: "sm" });
    del.addEventListener("click", () => { const hs = list(); hs.splice(hs.indexOf(h), 1); save(status); redraw(); });
    const side = (kind, label) => {
      const items = h.evidence.filter((e) => e.side === kind);
      const ul = el("ul", { class: "hyp-ev" }, ...items.map((e) => {
        const rm = UI.btn("×", { cls: "sm" }); rm.setAttribute("aria-label", "Remove this evidence");
        rm.addEventListener("click", () => { h.evidence.splice(h.evidence.indexOf(e), 1); save(status); redraw(); });
        const safe = e.ref && UI.safeHref ? UI.safeHref(e.ref) : "";
        return el("li", {}, el("span", { text: e.text }), UI.citeChips ? UI.citeChips(e.text + " " + (e.ref || "")) : null, safe ? el("a", { href: safe, target: "_blank", rel: "noopener noreferrer", text: " ↗" }) : (e.ref ? el("span", { class: "muted", text: " (" + e.ref + ")" }) : ""), rm);
      }));
      const t = el("input", { type: "text", class: "input", maxlength: "500", placeholder: kind === "for" ? "What supports it…" : "What speaks against it…", "aria-label": label });
      const r = el("input", { type: "text", class: "input", maxlength: "300", placeholder: "Address, account or #e12 (optional)", "aria-label": "Reference" });
      const ad = UI.btn("Add", { cls: "sm" });
      ad.addEventListener("click", () => { if (!t.value.trim()) return; if (h.evidence.length >= 40) { UI.toast("At most 40 items per hypothesis"); return; } h.evidence.push({ side: kind, text: t.value.trim(), ref: r.value.trim() }); save(status); redraw(); });
      return el("div", { class: "hyp-side" }, el("h4", { class: "dsec-title", text: label }), ul, el("div", { class: "sel-row" }, t, r, ad));
    };
    return K.panel(h.title || "New hypothesis", "layers", el("div", { class: "sel-row" }, title, st, del), el("div", { class: "hyp-cols" }, side("for", "Supports it"), side("against", "Speaks against it")));
  }

  // Used by the value menu (entmenu.js): add a value to a hypothesis from wherever it is shown.
  UI.hypotheses = {
    list,
    create(title) {
      if (!UI.notes.ready() || list().length >= 30) { UI.toast("At most 30 hypotheses"); return null; }
      const h = { id: newId(), title: String(title || "").slice(0, 200), status: "open", evidence: [] };
      list().push(h);
      save();
      return h;
    },
    add(h, side, text, ref) {
      if (!UI.notes.ready()) return false;
      if (h.evidence.length >= 40) { UI.toast("At most 40 items per hypothesis"); return false; }
      h.evidence.push({ side, text: String(text).slice(0, 500), ref: String(ref || "").slice(0, 300) });
      save();
      if (UI.currentSection && UI.currentSection() === "insights.hypotheses") UI.scheduleRender(true);
      return true;
    },
  };

  UI.extendTab("insights", [board]);
})();
