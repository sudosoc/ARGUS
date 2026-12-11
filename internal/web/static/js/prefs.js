"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Browser-side preferences set in Settings, and the small readers other files use. Everything here is
// kept in this browser's localStorage (never sent to the server):
//   argus_prefs         general interface choices (start screen, dates, rows per page, motion, text size…)
//   argus_notify_prefs  what the notification centre shows; read it with UI.notifyPrefs()
// A change dispatches a window event ("argus:prefs" or "argus:notify-prefs") so open views can follow it.
(function () {
  const PREFS_KEY = "prefs";
  const DEFAULTS = {
    start: "last",        // what opens on start: last (the case open last time) | new (the form) | cases (saved cases)
    confirmClose: false,  // ask before closing or reloading the page while an investigation runs
    exportFirst: [],      // export formats listed first in the Export menu and the command palette
    timeStyle: "absolute", // absolute | relative
    clock: "auto",        // auto (the browser's habit) | 12 | 24
    rowsPerPage: "auto",  // auto (tables 100, finding lists 50) | 50 | 100 | 200 | 500
    motion: "system",     // system (follow the operating system) | reduce (always reduce motion)
    textSize: 100,        // percent: 90, 100, 110, 120, 130
    tableRows: "auto",    // auto (follow density) | compact | comfortable
  };
  const ALLOWED = {
    start: ["last", "new", "cases"], timeStyle: ["absolute", "relative"], clock: ["auto", "12", "24"],
    rowsPerPage: ["auto", "50", "100", "200", "500"], motion: ["system", "reduce"], tableRows: ["auto", "compact", "comfortable"],
  };
  const read = (k) => { try { return JSON.parse(localStorage.getItem("argus_" + k) || "null"); } catch (e) { return null; } };
  const write = (k, v) => { try { localStorage.setItem("argus_" + k, JSON.stringify(v)); return true; } catch (e) { return false; } };

  /** Saved preferences merged over the defaults; values that are not allowed fall back to the default. */
  function all() {
    const s = read(PREFS_KEY);
    const out = { ...DEFAULTS, exportFirst: [] };
    if (!s || typeof s !== "object") return out;
    for (const k of Object.keys(DEFAULTS)) {
      const v = s[k];
      if (ALLOWED[k]) { if (ALLOWED[k].includes(String(v))) out[k] = String(v); }
      else if (k === "confirmClose") out[k] = v === true;
      else if (k === "textSize") { if ((UI.TEXT_SIZES || [100]).includes(Number(v))) out[k] = Number(v); }
      else if (k === "exportFirst" && Array.isArray(v)) out[k] = v.filter((x) => typeof x === "string" && /^[a-z]{2,12}$/.test(x)).slice(0, 20);
    }
    return out;
  }
  UI.prefs = {
    DEFAULTS,
    all,
    get: (k) => all()[k],
    /** Saves one preference, applies what changes the page at once and tells open views. Returns false when the browser refused to store it. */
    set(k, v) {
      const p = all();
      p[k] = v;
      const ok = write(PREFS_KEY, p);
      if (UI.applyPagePrefs) UI.applyPagePrefs(p);
      if (k === "exportFirst") orderExports();
      window.dispatchEvent(new CustomEvent("argus:prefs", { detail: { key: k, value: v } }));
      return ok;
    },
    reset() {
      try { localStorage.removeItem("argus_" + PREFS_KEY); } catch (e) { /* ignore */ }
      if (UI.applyPagePrefs) UI.applyPagePrefs({});
      orderExports();
      window.dispatchEvent(new CustomEvent("argus:prefs", { detail: { key: "*" } }));
    },
  };

  // ------------------------------------------------------------ notifications
  // The notification centre reads these. Shape: {enabled, sound, browser, toastFor:{runs, errors, leads, updates, system}, keepDays}.
  const NOTIFY_KEY = "notify_prefs";
  const NOTIFY_DEFAULTS = { enabled: true, sound: false, browser: false, toastFor: { runs: true, errors: true, leads: true, updates: true, system: true }, keepDays: 30 };
  UI.NOTIFY_KEEP_DAYS = [1, 7, 30, 90, 365];
  /** Notification preferences: the defaults merged with what was saved (unknown keys and wrong types are ignored). */
  UI.notifyPrefs = function notifyPrefs() {
    const s = read(NOTIFY_KEY);
    const out = { ...NOTIFY_DEFAULTS, toastFor: { ...NOTIFY_DEFAULTS.toastFor } };
    if (!s || typeof s !== "object") return out;
    for (const k of ["enabled", "sound", "browser"]) if (typeof s[k] === "boolean") out[k] = s[k];
    if (s.toastFor && typeof s.toastFor === "object") for (const k of Object.keys(out.toastFor)) if (typeof s.toastFor[k] === "boolean") out.toastFor[k] = s.toastFor[k];
    if (UI.NOTIFY_KEEP_DAYS.includes(Number(s.keepDays))) out.keepDays = Number(s.keepDays);
    return out;
  };
  /** Saves a change (a partial object; toastFor is merged key by key) and dispatches "argus:notify-prefs" with the full result. */
  UI.setNotifyPrefs = function setNotifyPrefs(patch) {
    const cur = UI.notifyPrefs();
    const next = { ...cur, ...patch, toastFor: { ...cur.toastFor, ...((patch && patch.toastFor) || {}) } };
    const ok = write(NOTIFY_KEY, next);
    const merged = UI.notifyPrefs();
    window.dispatchEvent(new CustomEvent("argus:notify-prefs", { detail: merged }));
    return ok;
  };
  UI.resetNotifyPrefs = function resetNotifyPrefs() {
    try { localStorage.removeItem("argus_" + NOTIFY_KEY); } catch (e) { /* ignore */ }
    window.dispatchEvent(new CustomEvent("argus:notify-prefs", { detail: UI.notifyPrefs() }));
  };

  // -------------------------------------------------------------- dates
  // UI.when (core.js) shows a date and time; it now follows the chosen style and clock.
  const UNITS = [["year", 31536000], ["month", 2592000], ["week", 604800], ["day", 86400], ["hour", 3600], ["minute", 60], ["second", 1]];
  UI.when = function when(iso) {
    const d = new Date(iso);
    if (isNaN(d)) return "";
    const p = all();
    if (p.timeStyle === "relative" && typeof Intl !== "undefined" && Intl.RelativeTimeFormat) {
      const s = (d.getTime() - Date.now()) / 1000;
      const [unit, sec] = UNITS.find(([, n]) => Math.abs(s) >= n) || ["second", 1];
      return new Intl.RelativeTimeFormat(UI.lang === "ar" ? "ar" : "en", { numeric: "auto" }).format(Math.round(s / sec), unit);
    }
    const o = { dateStyle: "medium", timeStyle: "short" };
    if (p.clock === "12") o.hour12 = true; else if (p.clock === "24") o.hour12 = false;
    try { return d.toLocaleString(undefined, o); } catch (e) { return d.toLocaleString(); }
  };

  // ------------------------------------------------------------ other readers
  /** True when motion should be reduced: the operating system asks for it, or Settings says always. */
  UI.reducedMotion = () => document.documentElement.getAttribute("data-motion") === "reduce" || !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  /** How many rows a table or list shows before "Show more": the default given, unless Settings chose a number. */
  UI.rowsPerPage = (fallback) => { const v = all().rowsPerPage; return v === "auto" ? fallback : Number(v); };

  // Export formats chosen in Settings come first in the Export menu and the command palette (both read UI.EXPORTS when they open).
  let exportOrder = null;
  function orderExports() {
    if (!Array.isArray(UI.EXPORTS)) return;
    if (!exportOrder) exportOrder = UI.EXPORTS.map((x) => x[0]);
    const first = all().exportFirst;
    const rank = (id) => { const i = first.indexOf(id); return i >= 0 ? i : first.length + exportOrder.indexOf(id); };
    UI.EXPORTS.sort((a, b) => rank(a[0]) - rank(b[0]));
  }
  UI.orderExports = orderExports;
  document.addEventListener("DOMContentLoaded", orderExports);

  // Ask before leaving while an investigation runs (the server keeps running it either way).
  window.addEventListener("beforeunload", (e) => {
    if (!all().confirmClose) return;
    const running = (UI.S && UI.S.state === "running") || (UI.runningCount || 0) > 0;
    if (running) { e.preventDefault(); e.returnValue = ""; }
  });
})();
