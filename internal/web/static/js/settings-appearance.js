"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Settings > Appearance: themes and customisation.
//
// The dark and the light mode each have a slot holding a theme: every colour token of tokens.css (the
// list is UI.THEME_VARS in theme.js) plus a few details (font, corners, borders, shadow, glow). The
// moon/sun button on the main screen switches between the two slots. A slot starts from a ready-made
// template (/themes.json) or from a theme the user saved, and every edit is applied to the real
// interface at once and kept. theme.js applies the slot of the current mode before first paint.
//
// Storage (localStorage "argus_themes_v1"): { slots: { dark, light }, saved: [theme…] }, where a theme is
// { id, name, mode, base, vars, details } and base is the id of the template or saved theme it came from.
// Everything read back, and every imported file, goes through UI.cleanTheme: only known token names,
// only #hex colours and only the listed detail values are kept.
(function () {
  const { el } = UI;
  const T = (s) => (UI.tr ? UI.tr(s) : s);
  const KEY = "themes_v1";
  const MAX_SAVED = 50, MAX_IMPORT = 64 * 1024, MAX_NAME = 60;
  const HEX = /^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;
  const root = document.documentElement;
  const mode = () => (root.getAttribute("data-theme") === "light" ? "light" : "dark");

  // The editor's groups. Every token in UI.THEME_VARS appears exactly once (a Go test checks this list against theme.js).
  const GROUPS = [
    ["Backgrounds and surfaces", [
      ["--bg", "Page background"], ["--well", "Sunken areas and fields"], ["--surface-1", "Panels"], ["--surface-2", "Raised controls"],
      ["--surface-3", "Hover and strong surfaces"], ["--sel", "Selected row"], ["--danger-bg", "Danger background"], ["--scrim", "Dimming behind dialogs"]]],
    ["Text", [["--text", "Main text"], ["--text-2", "Secondary text"], ["--text-3", "Muted text"], ["--text-4", "Faint text and placeholders"]]],
    ["Accent and buttons", [
      ["--accent", "Primary button"], ["--accent-hi", "Primary button, hover"], ["--accent-ink", "Text on primary buttons"], ["--emph", "Emphasis and danger text"],
      ["--emph-strong", "Strong marks (active tab, highlights)"], ["--focus", "Keyboard focus ring"], ["--glow", "Glow around the logo"]]],
    ["Borders", [["--line", "Lines and borders"], ["--line-strong", "Strong borders"]]],
    ["Status", [["--ok", "Success"], ["--warn", "Warning"], ["--bad", "Error"], ["--info", "Information"]]],
    ["Charts", [["--chart-bar", "Bars"], ["--chart-mark", "Progress and highlighted marks"], ["--chart-hi", "Meter: high"], ["--chart-mid", "Meter: medium"], ["--chart-lo", "Meter: low"]]],
    ["Graph and map", [
      ["--graph-bg", "Graph background"], ["--graph-edge", "Graph links"], ["--graph-subject", "Subject node"], ["--graph-mark", "Selected node"],
      ["--graph-node-1", "Nodes, strongest"], ["--graph-node-2", "Nodes, strong"], ["--graph-node-3", "Nodes, faint"], ["--graph-node-4", "Nodes, faintest"],
      ["--map-land", "Map land"], ["--map-sea", "Map sea"]]],
  ];
  const LABEL = Object.fromEntries(GROUPS.flatMap(([, vs]) => vs));
  const DETAIL_UI = [
    ["font", "Font", { sans: "Sans-serif (default)", mono: "Monospace everywhere" }],
    ["radius", "Corners", { normal: "Rounded (default)", square: "Square", small: "Slightly rounded", round: "Very rounded" }],
    ["borders", "Border width", { 1: "1 px (default)", 2: "2 px" }],
    ["shadow", "Shadows", { normal: "Normal (default)", none: "None", soft: "Soft", strong: "Strong" }],
    ["glow", "Glow around the logo", { on: "On (default)", off: "Off" }],
  ];

  // ------------------------------------------------------------- data
  let catalog = null; // { checks, templates } from /themes.json
  let loadingCatalog = null;
  function loadCatalog() {
    if (!loadingCatalog) {
      loadingCatalog = UI.api("/themes.json").then((d) => {
        const templates = (d.templates || []).map((t) => ({ ...UI.cleanTheme(t), template: true })).filter((t) => t && t.id && Object.keys(t.vars).length === UI.THEME_VARS.length);
        catalog = { checks: Array.isArray(d.checks) ? d.checks : [], templates };
        return catalog;
      }).catch((e) => { loadingCatalog = null; throw e; });
    }
    return loadingCatalog;
  }
  const template = (id) => catalog && catalog.templates.find((t) => t.id === id);
  const defaultFor = (m) => template("argus-" + m);

  function load() {
    let s = null;
    try { s = JSON.parse(localStorage.getItem("argus_" + KEY) || "null"); } catch (e) { s = null; }
    const out = { slots: { dark: null, light: null }, saved: [] };
    if (!s || typeof s !== "object") return out;
    for (const m of ["dark", "light"]) {
      const t = s.slots && UI.cleanTheme(s.slots[m]);
      if (t && t.mode === m) out.slots[m] = t;
    }
    if (Array.isArray(s.saved)) for (const x of s.saved.slice(0, MAX_SAVED)) { const t = UI.cleanTheme(x); if (t && t.id && t.name) out.saved.push(t); }
    return out;
  }
  function store(s) {
    try { localStorage.setItem("argus_" + KEY, JSON.stringify(s)); return true; } catch (e) { return false; }
  }
  const copy = (t) => JSON.parse(JSON.stringify(t));
  const full = (t) => t && Object.keys(t.vars).length === UI.THEME_VARS.length;
  /** The theme a slot shows: the saved slot, or the default template of that mode. */
  function slotTheme(s, m) {
    if (s.slots[m] && full(s.slots[m])) return s.slots[m];
    const d = defaultFor(m);
    return d ? { ...copy(d), template: undefined, base: d.id } : null;
  }
  /** The theme a slot came from (for per-colour reset and "edited"). */
  function sourceOf(s, t) {
    if (!t) return null;
    return s.saved.find((x) => x.id === t.base) || template(t.base) || defaultFor(t.mode);
  }
  const sameTheme = (a, b) => !!a && !!b && UI.THEME_VARS.every((k) => a.vars[k] === b.vars[k]) && Object.keys(UI.THEME_DETAILS).every((k) => a.details[k] === b.details[k]);
  const newId = () => "u-" + Date.now().toString(36) + Math.random().toString(36).slice(2, 6);

  /** Applies the slot of a mode to the page (theme.js does the same before first paint). Called by the moon/sun button. */
  UI.applyThemeSlot = function applyThemeSlot(m) {
    const s = load();
    UI.applyThemeVars(s.slots[m] && s.slots[m].mode === m ? s.slots[m] : null, m);
  };
  /** Both slots back to the default themes (saved themes are kept). */
  UI.resetThemeSlots = function resetThemeSlots() {
    const s = load();
    s.slots = { dark: null, light: null };
    store(s);
    UI.applyThemeVars(null, mode());
  };

  let redrawQueued = false;
  function redraw() {
    if (redrawQueued) return;
    redrawQueued = true;
    requestAnimationFrame(() => {
      redrawQueued = false;
      if (UI.graphRedraw) UI.graphRedraw();
      if (UI.S && UI.scheduleRender) UI.scheduleRender(true);
      window.dispatchEvent(new CustomEvent("argus:theme", { detail: { mode: mode() } }));
    });
  }

  // ------------------------------------------------------------- contrast (WCAG 2)
  function rgba(hex) {
    let h = hex.slice(1);
    if (h.length <= 4) h = h.split("").map((c) => c + c).join("");
    const n = (i) => parseInt(h.slice(i, i + 2), 16);
    return [n(0), n(2), n(4), h.length === 8 ? n(6) / 255 : 1];
  }
  const over = (fg, bg) => [0, 1, 2].map((i) => fg[i] * fg[3] + bg[i] * (1 - fg[3]));
  function lum(rgb) {
    const c = rgb.map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
    return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
  }
  /** Contrast ratio of two token values (a translucent colour is laid over the page background first). */
  function ratio(fgHex, bgHex, pageHex) {
    const page = rgba(pageHex);
    const bg = over(rgba(bgHex), page.slice(0, 3).concat([1]));
    const fg = over(rgba(fgHex), bg.concat([1]));
    const a = lum(fg), b = lum(bg);
    return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  }
  /** The weakest pair of a foreground token in the given theme: { r, min, bg }; null when no check names it. */
  function weakest(t, fg) {
    let worst = null;
    for (const c of (catalog && catalog.checks) || []) {
      if (c.fg !== fg || !t.vars[c.bg]) continue;
      const r = ratio(t.vars[fg], t.vars[c.bg], t.vars["--bg"]);
      if (!worst || r / c.min < worst.r / worst.min) worst = { r, min: c.min, bg: c.bg };
    }
    return worst;
  }
  UI.themeContrast = { ratio, weakest };

  // ------------------------------------------------------------- the editor
  UI.settingsSection({ id: "appearance", label: "Appearance", icon: "eye", order: 30,
    keywords: "theme themes colour color colours colors dark light night day template custom font size density table rows corners radius border shadow glow import export contrast",
    intro: "Every change shows at once on the real interface and is kept in this browser. The dark and the light mode each keep their own theme: the moon and sun button on the main screen switches between them.",
    build(host) {
      const body = el("div", { class: "ap" }, el("p", { class: "hint", text: "Loading…" }));
      host.append(body);
      loadCatalog().then(() => drawEditor(body)).catch((e) => body.replaceChildren(el("p", { class: "hint bad", text: "Could not load the ready-made themes: " + e.message })));
    } });

  function drawEditor(body) {
    let s = load();
    const undo = [];
    let pendingUndo = null; // the state before a colour drag started
    const ui = { rows: new Map(), cards: null, slotInfo: null, undoBtn: null, detailSel: {} };

    const cur = () => slotTheme(s, mode());
    /** Remembers the state for Undo, writes the slot, applies it and says Saved. */
    function commit(next, before) {
      undo.push(before || JSON.stringify(s.slots));
      if (undo.length > 50) undo.shift();
      s.slots[mode()] = next;
      persist();
    }
    function persist() {
      const ok = store(s);
      UI.applyThemeVars(s.slots[mode()], mode());
      redraw();
      refresh();
      if (ok) UI.settingsSaved(); else UI.toast("This browser did not let the page store the theme (private window or storage turned off).", "error");
    }
    /** Live edit without an undo step (a colour being dragged). */
    function live(next) {
      s.slots[mode()] = next;
      UI.applyThemeVars(next, mode());
      redraw();
      refreshRows();
    }

    // ---- modes: which slot is edited (switching it switches the interface, so the edit is always seen live)
    const segDark = el("button", { type: "button", class: "seg", "data-mode": "dark" }, UI.icon("moon"), el("span", { text: "Dark mode" }));
    const segLight = el("button", { type: "button", class: "seg", "data-mode": "light" }, UI.icon("sun"), el("span", { text: "Light mode" }));
    for (const b of [segDark, segLight]) b.addEventListener("click", () => { if (mode() !== b.dataset.mode) { pendingUndo = null; UI.toggleTheme(); refresh(); } });
    ui.slotInfo = el("p", { class: "hint ap-slot", role: "status" });
    const modes = el("div", { class: "set-block ap-modes", "data-search": "dark light mode night day slot toggle" },
      el("h3", { class: "set-h3", id: "ap_modes_l", text: "Theme for each mode" }),
      el("div", { class: "segmented", role: "group", "aria-labelledby": "ap_modes_l" }, segDark, segLight),
      ui.slotInfo);

    // ---- theme gallery: templates and saved themes of the current mode
    ui.cards = el("div", { class: "ap-cards", role: "list" });
    const gallery = el("div", { class: "set-block", "data-search": "templates ready made saved themes midnight graphite solarized high contrast desert terminal green purple dusk" },
      el("h3", { class: "set-h3", text: "Ready-made and saved themes" }),
      el("p", { class: "hint", text: "Pick one for this mode. Your own saved themes come after the ready-made ones." }),
      ui.cards);

    // ---- actions
    const btn = (label, icon, on, cls) => UI.btn(label, { icon, cls: "sm" + (cls ? " " + cls : ""), on });
    ui.undoBtn = btn("Undo last change", "chevron-l", () => {
      if (!undo.length) return;
      s.slots = JSON.parse(undo.pop());
      persist();
    });
    const saveNew = btn("Save as a new theme…", "plus", () => {
      const t = cur();
      const name = askName(T("Name of the new theme"), suggestName(t.name));
      if (!name) return;
      if (s.saved.length >= MAX_SAVED) { UI.toast(T("You already have 50 saved themes. Delete one first."), "error"); return; }
      const nt = { ...copy(t), id: newId(), name, base: "" };
      nt.base = nt.id;
      s.saved.push(nt);
      commit({ ...copy(nt) });
    });
    const saveOver = btn("Save changes to this theme", "check", () => {
      const t = cur();
      const i = s.saved.findIndex((x) => x.id === t.base);
      if (i < 0) return;
      s.saved[i] = { ...copy(t), id: s.saved[i].id, name: s.saved[i].name, base: s.saved[i].id };
      persist();
    });
    const resetMode = btn("Reset this mode to the default theme", "x", () => {
      if (!window.confirm(T("Put the default ARGUS theme back for this mode? Undo can bring your theme back while this page is open."))) return;
      commit(null);
    });
    const resetAll = btn("Reset both modes", "trash", () => {
      if (!window.confirm(T("Put the default ARGUS themes back for both modes? Your saved themes are kept."))) return;
      undo.push(JSON.stringify(s.slots));
      s.slots = { dark: null, light: null };
      persist();
    }, "danger");
    const exportBtn = btn("Export this theme", "download", () => exportTheme(cur()));
    const fileIn = el("input", { type: "file", accept: ".json,application/json", class: "sr-only", tabindex: "-1", "aria-hidden": "true" });
    const importBtn = btn("Import a theme…", "file", () => fileIn.click());
    fileIn.addEventListener("change", async () => {
      const f = fileIn.files && fileIn.files[0];
      fileIn.value = "";
      if (!f) return;
      if (f.size > MAX_IMPORT) { UI.toast(T("That file is too large for a theme (64 KB at most)."), "error"); return; }
      let res;
      try { res = parseImport(await f.text()); } catch (e) { UI.toast(T("Not imported:") + " " + e.message, "error"); return; }
      if (s.saved.length >= MAX_SAVED) { UI.toast(T("You already have 50 saved themes. Delete one first."), "error"); return; }
      let name = res.theme.name;
      while (s.saved.some((x) => x.name === name)) name = suggestName(name);
      const nt = { ...res.theme, id: newId(), name };
      nt.base = nt.id;
      s.saved.push(nt);
      if (res.theme.mode === mode()) commit(copy(nt));
      else persist();
      if (UI.notify) UI.notify({ kind: "system", severity: "ok", read: true, quiet: true, title: "Theme imported: " + name, action: { go: "settings", sec: "appearance" } });
      UI.toast(T("Imported:") + " " + name + (res.filled ? " · " + T("{} colours missing from the file were taken from the default theme").replace("{}", res.filled) : "") + (res.theme.mode !== mode() ? " · " + T("it is a theme for the other mode") : ""));
    });
    ui.saveOver = saveOver;
    const actions = el("div", { class: "set-block ap-actions", "data-search": "save undo reset export import duplicate rename delete json file" },
      el("div", { class: "rep-actions" }, ui.undoBtn, saveNew, saveOver, exportBtn, importBtn, fileIn),
      el("div", { class: "rep-actions" }, resetMode, resetAll));

    // ---- preview
    const preview = buildPreview();

    // ---- colours
    const colours = el("div", { class: "set-block ap-colours", "data-search": "colours colors editor picker hex" },
      el("h3", { class: "set-h3", text: "Colours" }),
      el("p", { class: "hint", text: "Each colour has a picker and a hex field. Text colours show their contrast against the backgrounds they are used on: AA is the minimum for easy reading, AAA is better." }));
    GROUPS.forEach(([title, vars], gi) => {
      const list = el("div", { class: "ap-grid" });
      for (const [v, label] of vars) list.append(colourRow(v, label));
      colours.append(el("details", { class: "ap-group", open: gi < 2 ? "" : null }, el("summary", { class: "ap-gh", text: title }), list));
    });

    // ---- details
    const details = el("div", { class: "set-block ap-details", "data-search": "font corners radius border width shadows glow text size density table rows" },
      el("h3", { class: "set-h3", text: "Details" }));
    for (const [k, label, names] of DETAIL_UI) {
      const sel = UI.setSelect("ap_d_" + k, UI.THEME_DETAILS[k].map((v) => [v, names[v] || v]), "", (v) => {
        const t = copy(cur());
        t.details[k] = v;
        commit(t);
      });
      ui.detailSel[k] = sel;
      details.append(UI.setRow(label, sel, { hint: k === "borders" ? "Applies to buttons, fields, panels, tables and cards." : k === "font" ? "Monospace is the font used for data and code." : null, keywords: "theme detail" }));
    }
    const P = UI.prefs;
    details.append(UI.setRow("Text size", UI.setSelect("ap_size", UI.TEXT_SIZES.map((n) => [String(n), n + "%" + (n === 100 ? " (default)" : "")]), String(P.get("textSize")), (v) => { if (P.set("textSize", Number(v))) UI.settingsSaved(); redraw(); }),
      { hint: "For the whole interface, in both modes.", keywords: "font size zoom larger smaller" }));
    const den = UI.setSelect("ap_density", [["compact", "Compact (default)"], ["comfortable", "Comfortable"]], root.getAttribute("data-density"), (v) => { if (root.getAttribute("data-density") !== v) UI.toggleDensity(); UI.settingsSaved(); });
    details.append(UI.setRow("Density", den, { hint: "Spacing of the whole interface. The D key switches it too.", keywords: "spacing compact comfortable" }));
    details.append(UI.setRow("Table rows", UI.setSelect("ap_rows", [["auto", "Follow density (default)"], ["compact", "Compact"], ["comfortable", "Comfortable"]], P.get("tableRows"), (v) => { if (P.set("tableRows", v)) UI.settingsSaved(); }),
      { hint: "Height of table rows, separately from the rest of the interface.", keywords: "table density row height" }));

    body.replaceChildren(modes, gallery, actions, el("div", { class: "ap-split" }, el("div", { class: "ap-main" }, colours, details), preview));
    refresh();
    document.addEventListener("argus:settings-closed", () => { pendingUndo = null; }, { once: true });

    // ------------------------------------------------ pieces
    function colourRow(v, label) {
      const pick = el("input", { type: "color", class: "ap-pick", id: "ap_c" + v, "aria-label": T(label) + " · " + T("colour picker") });
      const hex = el("input", { type: "text", class: "input ap-hex", maxlength: "9", spellcheck: "false", autocomplete: "off", translate: "no", "aria-label": T(label) + " · " + T("hex value") });
      const reset = UI.btn("", { icon: "x", cls: "icon-btn xs", title: "Back to the theme's own colour" });
      const badge = el("span", { class: "ap-badge", hidden: "" });
      const sw = el("span", { class: "ap-sw", "aria-hidden": "true" });
      const set = (val, commitNow) => {
        const t = copy(cur());
        t.vars[v] = val.toLowerCase();
        if (commitNow) { commit(t, pendingUndo || undefined); pendingUndo = null; } else live(t);
      };
      pick.addEventListener("input", () => {
        if (!pendingUndo) pendingUndo = JSON.stringify(s.slots);
        const old = cur().vars[v];
        set(pick.value + (old.length === 9 ? old.slice(7) : ""), false);
      });
      pick.addEventListener("change", () => { const old = cur().vars[v]; set(pick.value + (old.length === 9 ? old.slice(7) : ""), true); });
      hex.addEventListener("input", () => {
        let val = hex.value.trim();
        if (val && val[0] !== "#") val = "#" + val;
        const ok = HEX.test(val);
        hex.setAttribute("aria-invalid", ok ? "false" : "true");
        if (!ok) return;
        if (!pendingUndo) pendingUndo = JSON.stringify(s.slots);
        set(val, false);
      });
      hex.addEventListener("change", () => {
        let val = hex.value.trim();
        if (val && val[0] !== "#") val = "#" + val;
        if (HEX.test(val)) set(val, true);
        else { pendingUndo = null; hex.value = cur().vars[v]; hex.setAttribute("aria-invalid", "false"); }
      });
      reset.addEventListener("click", () => {
        const src = sourceOf(s, cur());
        if (!src || src.vars[v] === cur().vars[v]) return;
        set(src.vars[v], true);
      });
      const row = el("div", { class: "set-row ap-row", "data-search": (label + " " + v).toLowerCase() },
        el("div", { class: "set-label" }, el("label", { class: "set-name", for: "ap_c" + v, text: label }), el("code", { class: "ap-var", translate: "no", text: v })),
        el("div", { class: "set-control ap-ctl" }, sw, pick, hex, badge, reset));
      ui.rows.set(v, { pick, hex, reset, badge, sw });
      return row;
    }

    function refreshRows() {
      const t = cur();
      if (!t) return;
      const src = sourceOf(s, t);
      for (const [v, r] of ui.rows) {
        const val = t.vars[v];
        if (document.activeElement !== r.hex) { r.hex.value = val; r.hex.setAttribute("aria-invalid", "false"); }
        const six = rgba(val).slice(0, 3).map((n) => Math.round(n).toString(16).padStart(2, "0")).join("");
        if (r.pick.value !== "#" + six) r.pick.value = "#" + six;
        r.sw.style.setProperty("background", val);
        r.reset.disabled = !src || src.vars[v] === val;
        const w = weakest(t, v);
        if (!w) { r.badge.hidden = true; continue; }
        const level = w.r >= (w.min >= 4.5 ? 7 : 4.5) ? "AAA" : w.r >= w.min ? "AA" : "fails";
        r.badge.hidden = false;
        r.badge.className = "ap-badge " + (level === "fails" ? "bad" : level === "AAA" ? "best" : "ok");
        r.badge.textContent = (Math.floor(w.r * 10) / 10).toFixed(1) + ":1 " + (level === "fails" ? T("fails") : level);
        r.badge.title = T("Lowest contrast, against") + " " + T(LABEL[w.bg] || w.bg) + " (" + T("needs") + " " + w.min + ":1)";
      }
    }

    function refresh() {
      s = load();
      const m = mode();
      const t = cur();
      for (const b of [segDark, segLight]) { const on = b.dataset.mode === m; b.classList.toggle("on", on); b.setAttribute("aria-pressed", String(on)); }
      const src = sourceOf(s, t);
      const edited = src && !sameTheme(t, src);
      const savedSrc = s.saved.find((x) => x.id === t.base);
      ui.slotInfo.textContent = T(m === "dark" ? "The dark mode uses:" : "The light mode uses:") + " " + (src ? T(src.name) : t.name) + (edited ? " · " + T("with your changes") : "");
      ui.undoBtn.disabled = !undo.length;
      ui.saveOver.hidden = !(savedSrc && edited);
      for (const [k, sel] of Object.entries(ui.detailSel)) sel.value = t.details[k];
      drawCards(t);
      refreshRows();
    }

    function drawCards(t) {
      const m = mode();
      const list = [...catalog.templates.filter((x) => x.mode === m), ...s.saved.filter((x) => x.mode === m)];
      ui.cards.replaceChildren(...list.map((x) => {
        const on = x.id === t.base;
        const swatches = el("span", { class: "ap-card-sw", "aria-hidden": "true" }, ...["--bg", "--surface-2", "--text", "--accent", "--emph-strong"].map((k) => { const sp = el("span"); sp.style.setProperty("background", x.vars[k]); return sp; }));
        const pick = el("button", { type: "button", class: "ap-card-pick", "aria-pressed": String(on) }, swatches, el("span", { class: "ap-card-n", text: x.name }), x.template ? null : el("span", { class: "tag", text: "saved" }));
        pick.addEventListener("click", () => {
          if (on && sameTheme(t, x)) return;
          if (on && !window.confirm(T("Drop your changes and go back to this theme as it was saved?"))) return;
          commit({ ...copy(x), template: undefined, base: x.id });
        });
        const tools = el("span", { class: "ap-card-tools" },
          UI.btn("", { icon: "copy", cls: "icon-btn xs", title: "Duplicate", on: () => duplicate(x) }),
          UI.btn("", { icon: "download", cls: "icon-btn xs", title: "Export", on: () => exportTheme(x) }),
          x.template ? null : UI.btn("", { icon: "tag", cls: "icon-btn xs", title: "Rename", on: () => rename(x) }),
          x.template ? null : UI.btn("", { icon: "trash", cls: "icon-btn xs", title: "Delete", on: () => remove(x) }));
        tools.querySelectorAll("button").forEach((b) => b.setAttribute("aria-label", T(b.title) + ": " + x.name));
        return el("div", { class: "ap-card" + (on ? " on" : ""), role: "listitem" }, pick, tools);
      }));
    }

    function duplicate(x) {
      const name = askName(T("Name of the copy"), suggestName(x.name));
      if (!name) return;
      if (s.saved.length >= MAX_SAVED) { UI.toast(T("You already have 50 saved themes. Delete one first."), "error"); return; }
      const nt = { ...copy(x), template: undefined, id: newId(), name };
      nt.base = nt.id;
      s.saved.push(nt);
      persist();
    }
    function rename(x) {
      const name = askName(T("New name"), x.name);
      if (!name || name === x.name) return;
      const i = s.saved.findIndex((y) => y.id === x.id);
      if (i < 0) return;
      s.saved[i].name = name;
      for (const m of ["dark", "light"]) if (s.slots[m] && s.slots[m].base === x.id) s.slots[m].name = name;
      persist();
    }
    function remove(x) {
      if (!window.confirm(T("Delete the saved theme") + " “" + x.name + "”?")) return;
      s.saved = s.saved.filter((y) => y.id !== x.id);
      // A mode that uses it keeps its colours; it now counts as edited from the default theme.
      for (const m of ["dark", "light"]) if (s.slots[m] && s.slots[m].base === x.id) { s.slots[m].base = "argus-" + m; s.slots[m].name = x.name; }
      persist();
    }
  }

  function askName(question, def) {
    const v = window.prompt(question, def || "");
    if (v == null) return "";
    const name = v.replace(/[\u0000-\u001f\u007f]/g, "").trim().slice(0, MAX_NAME);
    if (!name) UI.toast(T("A theme needs a name."), "error");
    return name;
  }
  const suggestName = (n) => { const m = /^(.*) (\d+)$/.exec(n || ""); return m ? m[1] + " " + (Number(m[2]) + 1) : (n || "Theme") + " 2"; };

  function exportTheme(t) {
    const out = { format: "argus-theme", version: 1, name: t.name, mode: t.mode, vars: {}, details: { ...t.details } };
    for (const k of UI.THEME_VARS) out.vars[k] = t.vars[k];
    const file = "argus-theme-" + (t.name || "theme").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 40) + ".json";
    UI.download(file, JSON.stringify(out, null, 2) + "\n", "application/json");
  }

  /** Checks an imported file strictly: the format and version, a name, a mode, only known tokens with #hex values, only known details. */
  function parseImport(text) {
    if (text.length > MAX_IMPORT) throw new Error(T("the file is larger than 64 KB"));
    let d;
    try { d = JSON.parse(text); } catch (e) { throw new Error(T("the file is not valid JSON")); }
    if (!d || typeof d !== "object" || Array.isArray(d)) throw new Error(T("the file is not an ARGUS theme"));
    if (d.format !== "argus-theme" || d.version !== 1) throw new Error(T("the file is not an ARGUS theme (format argus-theme, version 1)"));
    const name = typeof d.name === "string" ? d.name.replace(/[\u0000-\u001f\u007f]/g, "").trim() : "";
    if (!name || name.length > MAX_NAME) throw new Error(T("the theme needs a name of 1 to 60 characters"));
    if (d.mode !== "dark" && d.mode !== "light") throw new Error(T("the mode must be dark or light"));
    if (!d.vars || typeof d.vars !== "object" || Array.isArray(d.vars)) throw new Error(T("the file has no colours"));
    const known = new Set(UI.THEME_VARS);
    const vars = {};
    for (const [k, v] of Object.entries(d.vars)) {
      if (!known.has(k)) throw new Error(T("unknown colour name:") + " " + String(k).slice(0, 40));
      if (typeof v !== "string" || !HEX.test(v.trim())) throw new Error(T("not a #hex colour:") + " " + k);
      vars[k] = v.trim().toLowerCase();
    }
    if (!Object.keys(vars).length) throw new Error(T("the file has no colours"));
    const details = {};
    if (d.details != null) {
      if (typeof d.details !== "object" || Array.isArray(d.details)) throw new Error(T("the details are not valid"));
      for (const [k, v] of Object.entries(d.details)) {
        if (!UI.THEME_DETAILS[k] || !UI.THEME_DETAILS[k].includes(String(v))) throw new Error(T("unknown detail:") + " " + String(k).slice(0, 40));
        details[k] = String(v);
      }
    }
    const base = defaultFor(d.mode);
    let filled = 0;
    for (const k of UI.THEME_VARS) if (!vars[k]) { vars[k] = base.vars[k]; filled++; }
    const theme = UI.cleanTheme({ name, mode: d.mode, vars, details });
    return { theme, filled };
  }
  /** Loads the ready-made themes (a promise of { checks, templates }). */
  UI.themeCatalog = loadCatalog;
  /** Checks an imported theme file; throws an Error that says what is wrong. Needs the catalog loaded. */
  UI.parseThemeImport = (text) => (catalog ? parseImport(text) : null);

  // ------------------------------------------------------------- preview card
  function buildPreview() {
    const svgNS = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(svgNS, "svg");
    svg.setAttribute("viewBox", "0 0 160 70");
    svg.setAttribute("class", "pv-graph");
    svg.setAttribute("aria-hidden", "true");
    const mk = (tag, attrs) => { const n = document.createElementNS(svgNS, tag); for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, v); svg.append(n); return n; };
    for (const [x, y] of [[30, 20], [30, 52], [128, 16], [130, 54], [92, 60]]) mk("line", { x1: 80, y1: 35, x2: x, y2: y, class: "pv-edge" });
    mk("circle", { cx: 80, cy: 35, r: 11, class: "pv-subject" });
    mk("circle", { cx: 30, cy: 20, r: 7, class: "pv-n1" });
    mk("circle", { cx: 30, cy: 52, r: 6, class: "pv-n2" });
    mk("circle", { cx: 128, cy: 16, r: 6, class: "pv-n3" });
    mk("circle", { cx: 130, cy: 54, r: 5, class: "pv-n4" });
    mk("circle", { cx: 92, cy: 60, r: 6, class: "pv-mark" });
    const bars = el("div", { class: "pv-bars", "aria-hidden": "true" }, ...[60, 85, 40, 100, 70, 30].map((h, i) => { const b = el("span", { class: "pv-bar" + (i === 3 ? " mark" : "") }); b.style.setProperty("height", h + "%"); return b; }));
    const meter = (cls, w, label) => { const f = el("span", { class: "meter-fill" }); f.style.setProperty("width", w + "%"); return el("div", { class: "pv-meter" }, el("span", { class: "pv-ml", text: label }), el("div", { class: "meter " + cls }, f)); };
    return el("aside", { class: "ap-preview", "aria-label": "Preview" },
      el("div", { class: "pv-sticky" },
        el("h3", { class: "set-h3", text: "Preview" }),
        el("p", { class: "hint", text: "Samples of buttons, fields, a table, badges, a chip, graph nodes and chart colours in the theme being edited. The whole interface changes too." }),
        el("div", { class: "pv-card panel", inert: "" }, // a picture of controls: not focusable, not clickable
          el("div", { class: "pv-text" },
            el("b", { text: "Main text" }), el("span", { class: "pv-t2", text: "Secondary text" }), el("span", { class: "pv-t3", text: "Muted text" }), el("span", { class: "pv-t4", text: "Faint text" }), el("span", { class: "pv-emph", text: "Emphasis" })),
          el("div", { class: "rep-actions" },
            UI.btn("Primary", { cls: "sm primary", icon: "search" }), UI.btn("Button", { cls: "sm" }), UI.btn("Danger", { cls: "sm danger" }), el("span", { class: "btn sm pv-focus", text: "Focused" })),
          el("div", { class: "sel-row" }, el("input", { type: "text", class: "input", placeholder: "A field", "aria-label": "Sample field" }), el("select", { "aria-label": "Sample list" }, el("option", { text: "A list" }))),
          el("table", { class: "ctable pv-table" },
            el("thead", {}, el("tr", {}, el("th", { text: "Site" }), el("th", { text: "Status" }))),
            el("tbody", {},
              el("tr", {}, el("td", { text: "example.org" }), el("td", {}, el("span", { class: "status s-found", text: "found" }))),
              el("tr", { class: "pv-sel" }, el("td", { text: "Selected row" }), el("td", {}, el("span", { class: "status s-error", text: "error" }))))),
          el("div", { class: "chips" },
            el("span", { class: "chip" }, UI.icon("user"), el("span", { text: "A chip" })), el("span", { class: "tag", text: "tag" }), el("span", { class: "tag bad", text: "bad" }), el("span", { class: "count warn", text: "3" })),
          el("p", { class: "pv-status" }, el("span", { class: "pv-ok", text: "Success" }), el("span", { class: "pv-warn", text: "Warning" }), el("span", { class: "pv-bad", text: "Error" }), el("span", { class: "pv-info", text: "Information" })),
          el("div", { class: "pv-charts" },
            el("div", { class: "pv-graphbox" }, svg),
            bars),
          meter("t-hi", 85, "High"), meter("t-mid", 55, "Medium"), meter("t-lo", 25, "Low"),
          el("div", { class: "callout warn" }, UI.icon("alert"), el("span", { text: "A warning box" })),
          el("div", { class: "pv-danger" }, el("span", { text: "Danger background" })))));
  }
})();
