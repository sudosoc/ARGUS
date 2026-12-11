"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Runs synchronously from <head> so the saved theme, density and appearance choices are applied
// before first paint (no flash of the wrong theme). The keys share the "argus_" prefix used by the
// rest of the front end (see core.js).
//
// Themes (Settings > Appearance): the dark and the light mode each have a slot holding a full set of
// colour tokens plus a few details (corners, borders, font, shadow, glow). The slot of the current
// mode is written onto :root as CSS custom properties; with nothing saved, tokens.css applies as is.
// Saved data is checked here as strictly as an imported file: only the names in THEME_VARS, only
// #hex colours and only the listed detail values are applied; anything else is ignored.
(function () {
  window.UI = window.UI || {};
  const root = document.documentElement;
  const get = (k, d) => { try { return localStorage.getItem("argus_" + k) || d; } catch (e) { return d; } };
  const json = (k) => { try { return JSON.parse(localStorage.getItem("argus_" + k) || "null"); } catch (e) { return null; } };

  // Every colour token a theme sets (the semantic tokens of tokens.css). Templates in /themes.json carry exactly these.
  const THEME_VARS = ["--bg", "--well", "--surface-1", "--surface-2", "--surface-3", "--sel", "--danger-bg", "--scrim",
    "--text", "--text-2", "--text-3", "--text-4",
    "--accent", "--accent-hi", "--accent-ink", "--emph", "--emph-strong", "--focus", "--glow",
    "--line", "--line-strong",
    "--ok", "--warn", "--bad", "--info",
    "--chart-bar", "--chart-mark", "--chart-hi", "--chart-mid", "--chart-lo",
    "--graph-bg", "--graph-edge", "--graph-subject", "--graph-mark", "--graph-node-1", "--graph-node-2", "--graph-node-3", "--graph-node-4",
    "--map-land", "--map-sea"];
  const HEX = /^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$/i;
  // Non-colour details and the values each may take; the first value is the default.
  const DETAILS = { font: ["sans", "mono"], radius: ["normal", "square", "small", "round"], borders: ["1", "2"], shadow: ["normal", "none", "soft", "strong"], glow: ["on", "off"] };
  const RADIUS = { square: [0, 0, 0], small: [2, 3, 5], normal: [3, 5, 8], round: [6, 10, 14] };
  const SHADOW = { dark: ["0 10px 30px rgba(0, 0, 0, ", { soft: 0.35, normal: 0.55, strong: 0.8 }], light: ["0 10px 28px rgba(23, 23, 26, ", { soft: 0.1, normal: 0.18, strong: 0.3 }] };
  const FS = { "--fs-xs": 11, "--fs-sm": 12, "--fs-base": 13, "--fs-md": 14, "--fs-lg": 16, "--fs-xl": 20, "--fs-2xl": 28 };
  const SIZES = [90, 100, 110, 120, 130];
  const OWN = [...THEME_VARS, "--r-sm", "--r-md", "--r-lg", "--shadow", "--sans"]; // every property a theme may write on :root

  /** A theme reduced to what may be applied: known colour names with #hex values, known detail values. Null when unusable. */
  function clean(t) {
    if (!t || typeof t !== "object" || !t.vars || typeof t.vars !== "object" || Array.isArray(t.vars)) return null;
    const vars = {};
    for (const k of THEME_VARS) { const v = t.vars[k]; if (typeof v === "string" && HEX.test(v.trim())) vars[k] = v.trim().toLowerCase(); }
    const details = {};
    for (const [k, allowed] of Object.entries(DETAILS)) { const v = t.details && t.details[k]; details[k] = allowed.includes(String(v)) ? String(v) : allowed[0]; }
    const str = (v, n) => (typeof v === "string" ? v.slice(0, n) : "");
    return { id: str(t.id, 80), name: str(t.name, 60), mode: t.mode === "light" ? "light" : "dark", base: str(t.base, 80), vars, details };
  }

  /** Writes a theme onto :root for a mode; null clears every theme property, so tokens.css applies. */
  function apply(theme, mode) {
    const st = root.style;
    for (const k of OWN) st.removeProperty(k);
    root.removeAttribute("data-borders");
    const t = clean(theme);
    if (!t) return;
    for (const [k, v] of Object.entries(t.vars)) st.setProperty(k, v);
    const d = t.details;
    if (d.radius !== "normal") RADIUS[d.radius].forEach((px, i) => st.setProperty(["--r-sm", "--r-md", "--r-lg"][i], px + "px"));
    if (d.font === "mono") st.setProperty("--sans", "var(--mono)");
    if (d.borders === "2") root.setAttribute("data-borders", "2");
    const sh = SHADOW[mode === "light" ? "light" : "dark"];
    if (d.shadow === "none") st.setProperty("--shadow", "none");
    else if (d.shadow !== "normal") st.setProperty("--shadow", sh[0] + sh[1][d.shadow] + ")");
    if (d.glow === "off") st.setProperty("--glow", "transparent");
  }

  /** Interface preferences that change the page itself: text size, motion, table rows. */
  function applyPrefs(p) {
    p = p && typeof p === "object" ? p : {};
    const size = SIZES.includes(Number(p.textSize)) ? Number(p.textSize) : 100;
    for (const [k, px] of Object.entries(FS)) {
      if (size === 100) root.style.removeProperty(k); else root.style.setProperty(k, Math.round(px * size) / 100 + "px");
    }
    if (p.motion === "reduce") root.setAttribute("data-motion", "reduce"); else root.removeAttribute("data-motion");
    if (p.tableRows === "compact" || p.tableRows === "comfortable") root.setAttribute("data-rows", p.tableRows); else root.removeAttribute("data-rows");
  }

  const mode = get("theme", "dark") === "light" ? "light" : "dark";
  root.setAttribute("data-theme", mode);
  root.setAttribute("data-density", get("density", "compact") === "comfortable" ? "comfortable" : "compact");
  if (get("panel", "open") === "closed") root.setAttribute("data-panel", "closed");
  try {
    const saved = json("themes_v1");
    const slot = saved && saved.slots ? clean(saved.slots[mode]) : null;
    if (slot && slot.mode === mode) apply(slot, mode);
  } catch (e) { apply(null, mode); }
  try { applyPrefs(json("prefs")); } catch (e) { /* defaults */ }

  UI.THEME_VARS = THEME_VARS;
  UI.THEME_DETAILS = DETAILS;
  UI.TEXT_SIZES = SIZES;
  UI.cleanTheme = clean;
  UI.applyThemeVars = apply;
  UI.applyPagePrefs = applyPrefs;
})();
