"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The details drawer (findings, entities, pictures, saved cases, search…),
// analyst notes and the small renderers they share.
(function () {
  const { $, el } = UI;

  // ------------------------------------------------------------------ drawer
  // Items opened one after another are kept (as live nodes, so notes and pictures are exactly as they were) and the arrows
  // in the header step back and forward through them. The drawer can be dragged wider, widened with one click, and pinned
  // beside the page instead of covering it; width and pin are remembered in this browser.
  let opener = null;
  const hist = { back: [], fwd: [] };
  const MIN_W = 340, DEFAULT_W = 500;
  // pinned, the drawer leaves at least ~560 px for the page (and the case panel, when open)
  const maxW = () => {
    const room = document.documentElement.getAttribute("data-panel") === "closed" ? 0 : 344;
    const free = pinned && window.innerWidth > 1100 ? window.innerWidth - room - 560 : 1100;
    return Math.max(MIN_W, Math.min(1100, free, Math.round(window.innerWidth * 0.9)));
  };
  const snap = () => ({ title: $("drawerTitle").textContent, kicker: $("drawerKicker").textContent, nodes: [...$("drawerBody").childNodes], scroll: $("drawerBody").scrollTop });
  let width = parseInt(UI.store.get("drawer_w", ""), 10) || DEFAULT_W;
  let pinned = UI.store.get("drawer_pin", "0") === "1";

  function applyWidth(w, save) {
    width = Math.max(MIN_W, Math.min(maxW(), Math.round(w)));
    document.documentElement.style.setProperty("--drawer-w", width + "px");
    if (save) UI.store.set("drawer_w", String(width));
    const wide = $("drawerWide");
    if (wide) wide.setAttribute("aria-pressed", String(width > DEFAULT_W + 40));
  }
  function applyPin() {
    document.body.classList.toggle("drawer-pinned", pinned);
    const p = $("drawerPin");
    if (p) { p.setAttribute("aria-pressed", String(pinned)); p.title = pinned ? "Unpin: let the drawer cover the page again" : "Pin: keep the drawer beside the page"; p.setAttribute("aria-label", p.title); }
  }
  function updateNav() {
    const back = $("drawerBack"), fwd = $("drawerFwd");
    if (!back) return;
    back.disabled = !hist.back.length;
    fwd.disabled = !hist.fwd.length;
    const last = hist.back[hist.back.length - 1], next = hist.fwd[hist.fwd.length - 1];
    back.title = last ? "Back to “" + UI.clip(last.title, 40) + "” (Alt+←)" : "Nothing earlier";
    fwd.title = next ? "Forward to “" + UI.clip(next.title, 40) + "” (Alt+→)" : "Nothing later";
    back.setAttribute("aria-label", back.title);
    fwd.setAttribute("aria-label", fwd.title);
  }
  (function buildChrome() {
    const head = $("drawer").querySelector("header");
    const mk = (id, icon, title, cls) => { const b = UI.btn("", { icon, cls: "icon-btn " + (cls || ""), title }); b.id = id; return b; };
    const nav = el("div", { class: "dnav" }, mk("drawerBack", "chevron-l", "Back (Alt+←)"), mk("drawerFwd", "chevron", "Forward (Alt+→)"));
    const tools = el("div", { class: "dtools" }, mk("drawerWide", "expand", "Wider / narrower"), mk("drawerPin", "panel", "Pin"));
    head.insertBefore(nav, head.firstChild);
    head.insertBefore(tools, $("drawerClose"));
    nav.querySelector("#drawerFwd").classList.add("flip-rtl");
    nav.querySelector("#drawerBack").classList.add("flip-rtl");
    $("drawerBack").addEventListener("click", () => UI.drawerStep(-1));
    $("drawerFwd").addEventListener("click", () => UI.drawerStep(1));
    $("drawerWide").addEventListener("click", () => applyWidth(width > DEFAULT_W + 40 ? DEFAULT_W : Math.min(maxW(), 860), true));
    $("drawerPin").addEventListener("click", () => { pinned = !pinned; UI.store.set("drawer_pin", pinned ? "1" : "0"); applyPin(); applyWidth(width, false); });
    // drag the left edge
    const grip = el("div", { class: "drawer-grip", role: "separator", "aria-orientation": "vertical", tabindex: "0", title: "Drag to resize (double-click resets)", "aria-label": "Resize the details drawer" });
    $("drawer").append(grip);
    grip.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      grip.setPointerCapture(e.pointerId);
      document.body.classList.add("resizing");
      const move = (ev) => applyWidth(window.innerWidth - ev.clientX, false);
      const up = () => { grip.removeEventListener("pointermove", move); grip.removeEventListener("pointerup", up); document.body.classList.remove("resizing"); UI.store.set("drawer_w", String(width)); };
      grip.addEventListener("pointermove", move);
      grip.addEventListener("pointerup", up);
    });
    grip.addEventListener("dblclick", () => applyWidth(DEFAULT_W, true));
    grip.addEventListener("keydown", (e) => {
      const d = e.key === "ArrowLeft" ? 1 : e.key === "ArrowRight" ? -1 : 0;
      if (!d) return;
      e.preventDefault();
      applyWidth(width + d * 40, true) // the drawer sits at the right edge in both directions;
    });
    window.addEventListener("resize", () => applyWidth(width, false));
    applyWidth(width, false);
    applyPin();
    updateNav();
  })();

  /** The page behind a full-screen drawer or the phone case panel cannot be reached by Tab or a screen reader while it is open. */
  function setBackgroundInert(on) {
    for (const sel of [".topbar", "#workspace", "#casepanel"]) {
      const n = document.querySelector(sel);
      if (!n) continue;
      const panelUp = sel === "#workspace" && UI.panelOpen && UI.panelOpen() && window.matchMedia && window.matchMedia("(max-width: 1100px)").matches;
      if ((on && !(sel === "#casepanel" && !UI.panelOpen())) || panelUp) n.setAttribute("inert", ""); else n.removeAttribute("inert");
    }
  }
  UI.setBackgroundInert = setBackgroundInert;

  UI.openDrawer = function openDrawer(title, kicker) {
    const dr = $("drawer"), body = $("drawerBody");
    if (dr.hidden) { opener = document.activeElement; hist.back = []; hist.fwd = []; }
    else if (body.childNodes.length && !($("drawerTitle").textContent === title && $("drawerKicker").textContent === (kicker || ""))) {
      hist.back.push(snap());
      if (hist.back.length > 20) hist.back.shift();
      hist.fwd = [];
    }
    $("drawerTitle").textContent = title;
    $("drawerKicker").textContent = kicker || "";
    body.replaceChildren();
    body.scrollTop = 0;
    const wasHidden = dr.hidden;
    dr.hidden = false;
    document.body.classList.add("has-drawer");
    updateNav();
    if (wasHidden) {
      // keyboard and screen-reader users land in the drawer; on a narrow screen it covers the page, so the page behind is inert
      const t = $("drawerTitle");
      t.setAttribute("tabindex", "-1");
      setTimeout(() => { if (!dr.hidden && !dr.contains(document.activeElement)) t.focus({ preventScroll: true }); }, 0);
      if (window.matchMedia && window.matchMedia("(max-width: 1100px)").matches) setBackgroundInert(true);
    }
    return body;
  };
  /** dir -1 = back to the previous item, +1 = forward again. */
  UI.drawerStep = function drawerStep(dir) {
    const from = dir < 0 ? hist.back : hist.fwd, to = dir < 0 ? hist.fwd : hist.back;
    if (!from.length || $("drawer").hidden) return;
    to.push(snap());
    const e = from.pop();
    $("drawerTitle").textContent = e.title;
    $("drawerKicker").textContent = e.kicker;
    $("drawerBody").replaceChildren(...e.nodes);
    $("drawerBody").scrollTop = e.scroll;
    updateNav();
    const b = dir < 0 ? $("drawerBack") : $("drawerFwd");
    (b.disabled ? $("drawerClose") : b).focus();
  };
  UI.closeDrawer = function closeDrawer() {
    if ($("drawer").hidden) return;
    $("drawer").hidden = true;
    document.body.classList.remove("has-drawer");
    setBackgroundInert(false);
    hist.back = []; hist.fwd = [];
    updateNav();
    document.dispatchEvent(new CustomEvent("argus:drawer-closed"));
    if (opener && document.contains(opener)) opener.focus();
    opener = null;
  };
  $("drawerClose").addEventListener("click", UI.closeDrawer);
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !e.defaultPrevented && !pinned && !$("drawer").hidden && !document.querySelector(".overlay, .popover")) UI.closeDrawer(); });

  const section = (title, ...kids) => el("section", { class: "dsec" }, el("h4", { text: title }), ...kids);
  UI.section = section;

  /** Key/value list. URLs become safe links; long values wrap. */
  UI.kvTable = function kvTable(obj) {
    const dl = el("dl", { class: "kv" });
    for (const [k, v] of Object.entries(obj || {})) {
      dl.append(el("dt", { text: k }));
      const s = String(v);
      const href = /^https?:\/\/\S+$/.test(s) ? UI.safeHref(s) : null;
      dl.append(el("dd", {}, href ? el("a", { href, target: "_blank", rel: "noopener noreferrer", text: s }) : document.createTextNode(s)));
    }
    return dl;
  };

  UI.entityChip = function entityChip(e) {
    const b = el("button", { type: "button", class: "chip " + (e.strong ? "strong" : "weak"), title: (e.strong ? "Strong lead" : "Weak lead") + (e.source ? " · " + e.source : "") },
      UI.icon(UI.type(e.type).icon), el("span", { class: "k", text: e.type }), el("span", { class: "chip-v", text: e.value }));
    b.addEventListener("click", () => UI.showEntity(e));
    if (UI.tagEntity) UI.tagEntity(b, e.type, e.value);
    return b;
  };

  /** The value an analyst would copy from a finding: its URL, else its title. */
  UI.findingValue = (f) => f.url || f.source;
  UI.findingKey = (f) => [f.module, f.source, f.url || ""].join("|");

  // ---------------------------------------------------------------- finding
  UI.showFinding = function showFinding(f) {
    const body = UI.openDrawer(f.source, f.module + " · " + UI.cat(f.category).label);
    const p = UI.pct(f.confidence);
    body.append(el("div", { class: "dhead" }, UI.statusBadge(f.status), UI.meter(p, true),
      el("span", { class: "grow" }), UI.copyBtn(() => UI.findingValue(f), "value"), UI.copyBtn(() => JSON.stringify(f, null, 2), "JSON")));
    const meta = { collector: f.module, category: f.category || "—", status: f.status, confidence: p + "%" };
    if (f.via) meta["found by following"] = f.via;
    if (f.timestamp) meta.collected = f.timestamp;
    if (f.url) meta.url = f.url;
    body.append(section("Overview", UI.kvTable(meta)));
    if (f.details && Object.keys(f.details).length) body.append(section("Evidence", UI.kvTable(f.details)));
    if (f.entities && f.entities.length) {
      const chips = el("div", { class: "chips" });
      for (const e of f.entities) chips.append(UI.entityChip(e));
      body.append(section("Leads discovered here", chips));
    }
    body.append(section("Your notes", UI.notes.box("finding:" + UI.findingKey(f), "Why this matters, what you verified…")));
    body.append(section("Raw record", el("details", { class: "raw" }, el("summary", { text: "Show JSON" }), el("pre", { class: "mono", text: JSON.stringify(f, null, 2) }))));
    $("drawerClose").focus();
  };

  // ----------------------------------------------------------------- entity
  UI.showEntity = function showEntity(e) {
    if (e.type === "account" && UI.showAccountByKey && UI.showAccountByKey(e.value)) return;
    const body = UI.openDrawer(e.value, UI.type(e.type).label.replace(/s$/, ""));
    const key = e.type + ":" + e.value.toLowerCase();
    const full = (UI.S && UI.S.entities.get(key)) || e;
    body.append(el("div", { class: "dhead" }, el("span", { class: "tag " + (full.strong ? "strong" : "") }, UI.icon(full.strong ? "check" : "uncertain"), full.strong ? "Strong lead" : "Weak lead"),
      el("span", { class: "grow" }), UI.copyBtn(e.value, "value")));
    body.append(section("Entity", UI.kvTable({
      type: e.type, value: e.value,
      attribution: full.strong ? "strong lead (followed automatically)" : "weak lead (listed, not followed)",
      "first seen in": full.source || "—",
    })));
    const finder = (list) => {
      const box = el("div", { class: "chips" });
      for (const f of list) {
        const b = el("button", { type: "button", class: "chip", title: f.source }, el("span", { class: "k", text: f.module }), el("span", { class: "chip-v", text: UI.clip(f.source, 60) }));
        b.addEventListener("click", () => UI.showFinding(f));
        box.append(b);
      }
      return box;
    };
    const where = full.findings || [];
    body.append(section(`Mentioned in ${UI.n(where.length)} finding${where.length === 1 ? "" : "s"}`, finder(where)));
    const via = UI.S ? UI.S.findings.filter((f) => (f.via || "").toLowerCase() === key) : [];
    if (via.length) body.append(section("Found by investigating it", finder(via)));
    $("drawerClose").focus();
    if (UI.graphNeighbours) UI.graphNeighbours(e, body);
  };

  // UI.showPhoto and UI.showPost live in detail.js.

  // ------------------------------------------------------------------ notes
  // Analyst notes are saved with the case on the server (and appear in reports).
  const saveTimers = new Map();
  const synced = new Set();
  /** After a page reload the "done" event the page replays can predate notes and board entries saved since: read the saved ones
   *  once per case and fill in what this page does not hold. Local edits are never overwritten. */
  function syncAnalysis() {
    const S = UI.S;
    if (!S || !S.id || !S.report || S.state === "running" || synced.has(S.id)) return;
    synced.add(S.id);
    const id = S.id;
    UI.api("/api/scans/" + encodeURIComponent(id) + "/export?format=json").then((rep) => {
      if (!rep || !UI.S || UI.S.id !== id || !UI.S.report) return;
      const r = UI.S.report;
      let changed = false;
      for (const [k, v] of Object.entries(rep.notes || {})) { r.notes = r.notes || {}; if (!(k in r.notes)) { r.notes[k] = v; changed = true; } }
      if (Array.isArray(rep.hypotheses) && rep.hypotheses.length && !(r.hypotheses || []).length) { r.hypotheses = rep.hypotheses; changed = true; }
      if (changed && UI.scheduleRender) UI.scheduleRender(true);
    }).catch(() => synced.delete(id));
  }
  UI.syncAnalysis = syncAnalysis;
  // Citations: "#e12" in a note or a hypothesis names an evidence record of this case. The text stays the source of truth; chips are
  // drawn from it, and every evidence record lists the notes that cite it. Ids belong to one run, so a dangling id is marked.
  const CITE = /#(e\d{1,6})\b/g;
  const evidenceOf = (id) => ((UI.S && UI.S.report && UI.S.report.evidence) || []).find((e) => e.id === id);
  /** The evidence ids a text cites, in order, once each. */
  UI.citedIds = (text) => [...new Set([...String(text || "").matchAll(CITE)].map((m) => m[1]))];
  /** Chips for the evidence a text cites: each opens the record; an id that is not in this case says so. */
  UI.citeChips = function citeChips(text) {
    const ids = UI.citedIds(text);
    if (!ids.length) return null;
    const wrap = el("div", { class: "cites" }, el("span", { class: "muted", text: "Cites:" }));
    for (const id of ids) {
      const ev = evidenceOf(id);
      const b = el("button", { type: "button", class: "chip" + (ev ? "" : " weak"), title: ev ? ev.url : "This case has no evidence record with this id" },
        el("span", { class: "chip-v", translate: "no", text: ev ? `${id} · ${UI.host ? UI.host(ev.url) || ev.url : ev.url}` + (ev.sha256 ? ` · ${ev.sha256.slice(0, 8)}` : "") : id + " (not in this case)" }));
      if (ev) b.addEventListener("click", () => UI.showEvidence(ev)); else b.disabled = true;
      wrap.append(b);
    }
    return wrap;
  };
  /** Where an evidence id is cited: the notes and the hypothesis proofs of this case. [{ where, text, go }] */
  UI.citedBy = function citedBy(id) {
    const rep = (UI.S && UI.S.report) || {};
    const has = (t) => UI.citedIds(t).includes(id);
    const out = [];
    for (const [k, t] of Object.entries(rep.notes || {})) if (has(t)) out.push({ where: UI.fmt("Note: {}", k), text: UI.clip(t, 160) });
    for (const h of rep.hypotheses || []) {
      if (has(h.title)) out.push({ where: UI.fmt("Hypothesis: {}", UI.clip(h.title, 60)), text: "", go: ["insights", "hypotheses"] });
      for (const e of h.evidence || []) if (has(e.text) || has(e.ref)) out.push({ where: UI.fmt("Hypothesis: {}", UI.clip(h.title, 60)), text: UI.clip(e.text, 160), go: ["insights", "hypotheses"] });
    }
    return out;
  };
  UI.citedBySection = function citedBySection(id) {
    const list = UI.citedBy(id);
    if (!list.length) return null;
    return el("ul", { class: "plain" }, ...list.map((c) => { const li = el("li", {}, el("b", { text: c.where }), c.text ? el("span", { class: "muted", text: " · " + c.text }) : null); if (c.go) { const b = UI.btn("Open", { cls: "sm ghost" }); b.addEventListener("click", () => UI.go(c.go[0], c.go[1])); li.append(" ", b); } return li; }));
  };
  UI.notes = {
    get(key) { const r = UI.S && UI.S.report; return (r && r.notes && r.notes[key]) || ""; },
    ready() { return !!(UI.S && UI.S.report && UI.S.state !== "running"); },
    set(key, text, status) {
      const S = UI.S;
      if (!S || !S.report) return;
      S.report.notes = S.report.notes || {};
      if (text.trim()) S.report.notes[key] = text; else delete S.report.notes[key];
      clearTimeout(saveTimers.get(key));
      const id = S.id;
      saveTimers.set(key, setTimeout(async () => {
        try { await UI.api(`/api/scans/${id}/notes`, { method: "POST", body: JSON.stringify({ key, text }) }); if (status) status.textContent = "Saved with the case"; }
        catch (e) { if (status) status.textContent = "Could not save: " + e.message; }
      }, 700));
    },
    box(key, placeholder) {
      const wrap = el("div", { class: "notewrap" });
      if (!UI.notes.ready()) {
        wrap.append(el("div", { class: "hint", text: "Notes can be added once the scan has finished." }));
        return wrap;
      }
      syncAnalysis();
      const ta = el("textarea", { class: "notebox", maxlength: "4000", "aria-label": "Analyst note", placeholder: placeholder || "Your note (saved with the case and included in the reports)…" });
      ta.value = UI.notes.get(key);
      const st = el("span", { class: "hint" });
      const cites = el("div", { class: "cites-host" });
      const drawCites = () => { cites.replaceChildren(); const c = UI.citeChips(ta.value); if (c) cites.append(c); };
      ta.addEventListener("input", () => { st.textContent = "Saving…"; UI.notes.set(key, ta.value, st); drawCites(); });
      wrap.append(ta, st, cites);
      drawCites();
      return wrap;
    },
  };
})();
