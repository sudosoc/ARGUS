"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The notification centre: a bell in the top bar with the number of unread notifications, and a panel with one
// section per kind (Runs, Leads, Errors and blocks, Updates, System) plus All. Every part of the interface reports
// through one call:
//
//   UI.notify({ kind, title, body, severity, scanId, caseId, target, action, key, ifNew, group, sub, more, quiet, read })
//
//   kind      runs | leads | errors | updates | system
//   severity  info | ok | warn | error (the icon and the word, never colour alone)
//   action    where "Open" goes: { go: "case" | "section" | "findings" | "collector" | "settings", tab, sec, q, name }
//   key       one notification per key: a second call with the same key updates it in place (no second pop-up), or does
//             nothing with ifNew; a key the person deleted is not brought back
//   group     calls with the same group within ten minutes are counted on one notification instead of filling the list
//   sub       detail lines shown when the notification is expanded: [{ t, b, act }] (at most 30; `more` counts the rest)
//   quiet     record it without a pop-up, a sound or a desktop notification
//   read      record it as already read (something the person just did themselves)
//
// Everything is kept in this browser's localStorage (argus_notify_v1, at most 500, older than the "keep" setting removed,
// pinned ones kept), and every open tab follows changes through the storage event. Settings > Notifications decides what
// pops up: with "Show notifications" off nothing pops up, sounds or reaches the desktop and the bell shows no count, but
// everything is still listed here.
(function () {
  const { $, el } = UI;
  const T = (s) => (UI.tr ? UI.tr(s) : s);
  const STORE = "argus_notify_v1", GONE = "argus_notify_gone_v1", RUNS = "argus_notify_runs_v1";
  const MAX = 500, MAX_SUB = 30, MAX_GONE = 300, GROUP_MS = 10 * 60 * 1000;
  const KINDS = [
    { id: "runs", label: "Runs", icon: "pulse" },
    { id: "leads", label: "Leads", icon: "link" },
    { id: "errors", label: "Errors and blocks", icon: "alert" },
    { id: "updates", label: "Updates", icon: "download" },
    { id: "system", label: "System", icon: "server" },
  ];
  const KIND = Object.fromEntries(KINDS.map((k) => [k.id, k]));
  /** A cause of failure in words (the same words as Collection coverage), each in its own element so it is translated. */
  const causeWord = (c) => ((UI.CAUSE && UI.CAUSE[c]) || c);
  const causesEl = (list, cls) => el("span", { class: cls }, ...list.flatMap(([c, n], i) => [i ? el("span", { "aria-hidden": "true", text: " · " }) : null,
    el("span", { class: "nt-cause" }, el("span", { text: causeWord(c) }), el("span", { class: "num", translate: "no", text: " ×" + UI.n(n) }))]));
  const SEV = { info: ["circle", "Information"], ok: ["check", "Done"], warn: ["alert", "Warning"], error: ["alert", "Error"] };
  const prefs = () => (UI.notifyPrefs ? UI.notifyPrefs() : { enabled: true, sound: false, browser: false, toastFor: {}, keepDays: 30 });

  // ------------------------------------------------------------------ storage
  const readJSON = (k, d) => { try { const v = JSON.parse(localStorage.getItem(k) || "null"); return v == null ? d : v; } catch (e) { return d; } };
  const str = (v, n) => (typeof v === "string" ? v.slice(0, n) : "");
  /** Keeps only well-formed items (the stored list may come from an older version or another tab mid-write). */
  function clean(list) {
    if (!Array.isArray(list)) return [];
    const out = [];
    for (const x of list) {
      if (!x || typeof x !== "object" || typeof x.id !== "string" || !KIND[x.k] || typeof x.at !== "number") continue;
      out.push(x);
    }
    return out;
  }
  let items = clean(readJSON(STORE, []));
  let gone = readJSON(GONE, []);
  if (!Array.isArray(gone)) gone = [];

  /** Removes what is older than the kept days (pinned ones stay) and keeps at most MAX, pinned and newest first. */
  function prune(list, now, keepDays) {
    const limit = now - keepDays * 86400000;
    const kept = list.filter((x) => x.pin || x.at >= limit);
    kept.sort((a, b) => (b.pin ? 1 : 0) - (a.pin ? 1 : 0) || b.at - a.at);
    return kept.slice(0, MAX);
  }
  function save() {
    items = prune(items, Date.now(), prefs().keepDays);
    let list = items;
    for (let i = 0; i < 4; i++) {
      try { localStorage.setItem(STORE, JSON.stringify(list)); break; } catch (e) {
        // storage full: drop the older half of what is not pinned and try again
        const pinned = list.filter((x) => x.pin), rest = list.filter((x) => !x.pin);
        list = pinned.concat(rest.slice(0, Math.floor(rest.length / 2)));
        items = list;
      }
    }
    changed();
  }
  const saveGone = () => { try { localStorage.setItem(GONE, JSON.stringify(gone.slice(-MAX_GONE))); } catch (e) { /* ignore */ } };
  const forget = (x) => { if (x && x.key && !gone.includes(x.key)) { gone.push(x.key); if (gone.length > MAX_GONE) gone = gone.slice(-MAX_GONE); } };

  const newId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  const causesOf = (c) => (Array.isArray(c) ? c.slice(0, 8).filter((x) => Array.isArray(x) && typeof x[0] === "string").map((x) => [x[0].slice(0, 40), Number(x[1]) || 1]) : undefined);
  const subOf = (sub) => (Array.isArray(sub) ? sub.slice(0, MAX_SUB).map((s) => ({ t: str(s.t, 200), b: str(s.b, 300) || undefined, c: causesOf(s.c), act: s.act || undefined })) : undefined);

  // ------------------------------------------------------------------ the API
  /** Record a notification; returns its id (null when nothing was recorded). */
  UI.notify = function notify(o) {
    if (!o || !o.title) return null;
    const kind = KIND[o.kind] ? o.kind : "system";
    const now = Date.now();
    const key = o.key ? String(o.key).slice(0, 200) : "";
    if (key && gone.includes(key)) return null;
    items = clean(readJSON(STORE, items)); // another tab may have written since
    const fields = {
      t: str(o.title, 200), b: str(o.body, 600) || undefined, sev: SEV[o.severity] ? o.severity : "info",
      scan: o.scanId || undefined, case: o.caseId || undefined, target: str(o.target, 120) || undefined, act: o.action || undefined, bc: causesOf(o.causes),
    };
    if (key) {
      const have = items.find((x) => x.key === key);
      if (have) {
        if (o.ifNew) return have.id;
        Object.assign(have, fields, { sub: subOf(o.sub) || have.sub, more: o.more != null ? o.more : have.more });
        save();
        return have.id;
      }
    }
    if (o.group) {
      const have = items.find((x) => x.grp === o.group && x.k === kind && !x.read && now - x.at < GROUP_MS);
      if (have) {
        have.n = (have.n || 1) + 1;
        have.sub = have.sub || [{ t: have.t, b: have.b }];
        if (have.sub.length < MAX_SUB) have.sub.unshift({ t: fields.t, b: fields.b }); else have.more = (have.more || 0) + 1;
        Object.assign(have, fields, { at: now });
        save();
        pop(have, o);
        return have.id;
      }
    }
    const it = Object.assign({ id: newId(), k: kind, at: o.at || now, read: !!o.read, pin: false, key: key || undefined, grp: o.group || undefined, n: 1 }, fields,
      { sub: subOf(o.sub), more: o.more || undefined });
    items.unshift(it);
    save();
    pop(it, o);
    return it.id;
  };

  const find = (id) => items.find((x) => x.id === id);
  const visibleKinds = (kind) => (kind && kind !== "all" ? (x) => x.k === kind : () => true);
  UI.notifications = {
    KINDS,
    list: () => items.slice(),
    unread: (kind) => items.filter((x) => !x.read && visibleKinds(kind)(x)).length,
    setRead(id, read) { const x = find(id); if (x) { x.read = read; save(); } },
    toggleRead(id) { const x = find(id); if (x) { x.read = !x.read; save(); } },
    markAll(kind) { let n = 0; for (const x of items) if (!x.read && visibleKinds(kind)(x)) { x.read = true; n++; } if (n) save(); return n; },
    togglePin(id) { const x = find(id); if (x) { x.pin = !x.pin; save(); } },
    remove(id) {
      const x = find(id);
      if (!x) return null;
      items = items.filter((y) => y !== x);
      forget(x); saveGone(); save();
      return x;
    },
    /** Puts back what remove/clear took away (the Undo of a toast). */
    restore(list) {
      for (const x of list) { if (!find(x.id)) items.push(x); if (x.key) gone = gone.filter((k) => k !== x.key); }
      saveGone(); save();
    },
    clear(kind) {
      const out = items.filter((x) => visibleKinds(kind)(x));
      if (!out.length) return [];
      items = items.filter((x) => !visibleKinds(kind)(x));
      out.forEach(forget); saveGone(); save();
      return out;
    },
    open: (id) => openItem(id),
    prune,
  };

  // ------------------------------------------------------------------ pop-ups: toast, sound, desktop
  let lastSound = 0, actx = null;
  /** A short tone made on the spot with WebAudio (no sound file): lower for errors. */
  function tone(sev) {
    const now = Date.now();
    if (now - lastSound < 1200) return;
    lastSound = now;
    try {
      const AC = window.AudioContext || window.webkitAudioContext;
      if (!AC) return;
      actx = actx || new AC();
      if (actx.state === "suspended" && actx.resume) actx.resume();
      const t = actx.currentTime, f = sev === "error" ? 392 : sev === "warn" ? 523 : 784;
      const o = actx.createOscillator(), g = actx.createGain();
      o.type = "sine";
      o.frequency.setValueAtTime(f, t);
      o.frequency.exponentialRampToValueAtTime(sev === "error" ? f * 0.8 : f * 1.25, t + 0.12);
      g.gain.setValueAtTime(0.0001, t);
      g.gain.exponentialRampToValueAtTime(0.12, t + 0.015);
      g.gain.exponentialRampToValueAtTime(0.0001, t + 0.24);
      o.connect(g); g.connect(actx.destination);
      o.start(t); o.stop(t + 0.26);
    } catch (e) { /* audio unavailable: stay silent */ }
  }
  function pop(it, o) {
    if (o.quiet || o.read) return;
    const p = prefs();
    if (!p.enabled || p.toastFor[it.k] === false) return;
    if (p.sound) tone(it.sev);
    const hidden = typeof document !== "undefined" && document.hidden;
    if (hidden && p.browser && typeof Notification !== "undefined" && Notification.permission === "granted") {
      try {
        const n = new Notification(T(it.t), { body: it.b ? T(it.b) : "", tag: it.key || it.id, icon: "/img/favicon.png" });
        n.onclick = () => { try { window.focus(); } catch (e) { /* ignore */ } n.close(); openItem(it.id); };
      } catch (e) { /* the browser refused: the list still has it */ }
    }
    if (!hidden && UI.toast) UI.toast(it.t, { kind: it.sev === "error" ? "error" : it.sev === "ok" ? "ok" : "", action: it.act ? { label: "Open", run: () => openItem(it.id) } : null });
  }

  // ------------------------------------------------------------------ actions: where "Open" goes
  /** Make the notification's case the open one (it may only exist as a saved case after a restart). */
  async function ensureCase(it) {
    if (!it.scan && !it.case) return true;
    if (UI.S && it.scan && UI.S.id === it.scan) return true;
    if (it.scan) {
      try { await UI.api("/api/scans/" + encodeURIComponent(it.scan)); UI.openScan(it.scan); return true; } catch (e) { /* gone with a restart */ }
    }
    if (it.case && /^[0-9_a-f]+$/.test(it.case)) {
      try { const r = await UI.api("/api/cases/" + it.case + "/open", { method: "POST" }); UI.openScan(r.id); return true; } catch (e) { /* deleted */ }
    }
    UI.toast("That case is no longer available.", "error");
    return false;
  }
  /** Calls fn once the open case has its final report (the details of a collector need it), for at most 15 seconds. */
  function whenReport(fn) {
    const t0 = Date.now();
    const tick = () => { if (UI.S && UI.S.report) fn(); else if (Date.now() - t0 < 15000) setTimeout(tick, 250); };
    tick();
  }
  async function runAction(it, act) {
    act = act || it.act;
    if (!act) return;
    if (act.go === "settings") { if (UI.showSettings) UI.showSettings(act.sec); return; }
    if (!(await ensureCase(it))) return;
    if (UI.showPanel && window.innerWidth < 1100) UI.showPanel(false);
    if (act.go === "case") UI.go(act.tab || "pg-summary", act.sec || null);
    else if (act.go === "section") UI.go(act.tab, act.sec || null);
    else if (act.go === "findings") UI.gotoFindings({ q: act.q || "" });
    else if (act.go === "collector") { UI.go("evidence", "coverage"); whenReport(() => UI.showCollector && UI.showCollector(act.name)); }
  }
  function openItem(id, act) {
    const it = find(id);
    if (!it) return;
    if (!it.read) { it.read = true; save(); }
    closePanel(false);
    runAction(it, act);
  }

  // ------------------------------------------------------------------ time
  const RT = typeof Intl !== "undefined" && Intl.RelativeTimeFormat ? new Intl.RelativeTimeFormat(UI.lang === "ar" ? "ar" : "en", { numeric: "auto" }) : null;
  const UNITS = [["day", 86400], ["hour", 3600], ["minute", 60], ["second", 1]];
  /** "5 minutes ago"; a week or older shows the date. */
  function ago(ms) {
    const s = (ms - Date.now()) / 1000;
    if (!RT || Math.abs(s) >= 7 * 86400) return absolute(ms, true);
    if (Math.abs(s) < 45) return RT.format(0, "second");
    const [unit, n] = UNITS.find(([, n]) => Math.abs(s) >= n) || ["second", 1];
    return RT.format(Math.round(s / n), unit);
  }
  /** The exact time, in the 12- or 24-hour clock chosen in Settings > General. */
  function absolute(ms, dateOnly) {
    const o = dateOnly ? { dateStyle: "medium" } : { dateStyle: "medium", timeStyle: "medium" };
    const clock = UI.prefs ? UI.prefs.get("clock") : "auto";
    if (!dateOnly && clock === "12") o.hour12 = true; else if (!dateOnly && clock === "24") o.hour12 = false;
    try { return new Date(ms).toLocaleString(UI.lang === "ar" ? "ar" : undefined, o); } catch (e) { return new Date(ms).toISOString(); }
  }

  // ------------------------------------------------------------------ the bell
  function paintBell() {
    const b = $("notifyBtn"), badge = $("notifyBadge");
    if (!b || !badge) return;
    const n = UI.notifications.unread();
    const show = n > 0 && prefs().enabled;
    badge.hidden = !show;
    badge.textContent = n > 99 ? "99+" : String(n);
    // English here: the page translator turns the attribute into Arabic in Arabic mode
    const label = show ? "Notifications: " + (n > 99 ? "99+" : String(n)) + " unread ( b )" : "Notifications ( b )";
    if (b.dataset.label !== label) { b.dataset.label = label; b.setAttribute("aria-label", label); b.title = label; }
  }
  function changed() {
    paintBell();
    if (P) drawPanel();
  }

  // ------------------------------------------------------------------ the panel
  let P = null; // the open panel: { root, tabs, search, list, kind, q, open:Set, opener, live }
  const narrow = () => window.matchMedia ? window.matchMedia("(max-width: 700px)").matches : window.innerWidth <= 700;

  function place() {
    if (!P) return;
    const r = P.root;
    if (narrow()) { r.style.left = r.style.right = r.style.top = ""; r.classList.add("sheet"); return; }
    r.classList.remove("sheet");
    const b = $("notifyBtn").getBoundingClientRect();
    const rtl = document.documentElement.dir === "rtl";
    const w = Math.min(440, window.innerWidth - 16);
    let left = rtl ? b.left : b.right - w;
    left = Math.max(8, Math.min(left, window.innerWidth - w - 8));
    r.style.left = left + "px";
    r.style.right = "";
    r.style.top = Math.round(b.bottom + 6) + "px";
  }

  function announce(msg) { if (P) { P.live.textContent = ""; setTimeout(() => { if (P) P.live.textContent = T(msg); }, 30); } }

  function openPanel(kind) {
    if (P) { if (kind) { P.kind = kind; drawPanel(); } focusTab(); return; }
    if (UI.closePopover) UI.closePopover();
    const opener = document.activeElement;
    const live = el("p", { class: "sr-only", role: "status", "aria-live": "polite" });
    const title = el("h2", { class: "nt-title-h", id: "ntTitle" }, UI.icon("bell"), el("span", { text: "Notifications" }));
    const close = UI.btn("", { icon: "x", cls: "icon-btn", title: "Close (Esc)" });
    close.addEventListener("click", () => closePanel(true));
    const tabs = el("div", { class: "nt-tabs", role: "tablist", "aria-label": "Kinds of notification" });
    const search = el("input", { type: "search", class: "nt-search", placeholder: "Filter notifications…", "aria-label": "Filter notifications", autocomplete: "off", spellcheck: "false" });
    const tools = el("div", { class: "nt-tools" });
    const list = el("ul", { class: "nt-list", id: "ntList", role: "list", "aria-label": "Notifications" });
    const body = el("div", { class: "nt-body", role: "tabpanel", id: "ntPanelBody" }, list);
    const foot = el("div", { class: "nt-foot" });
    const root = el("div", { class: "nt-panel", id: "notifyPanel", role: "dialog", "aria-labelledby": "ntTitle" },
      el("header", { class: "nt-head" }, title, el("span", { class: "grow" }), close),
      tabs, el("div", { class: "nt-bar" }, el("div", { class: "searchbox nt-searchbox" }, UI.icon("search"), search), tools), body, foot, live);
    P = { root, tabs, search, tools, list, body, foot, live, opener, kind: UI.store.get("notify_tab", "all"), q: "", open: new Set() };
    if (P.kind !== "all" && !KIND[P.kind]) P.kind = "all";
    document.body.append(root);
    const bell = $("notifyBtn");
    bell.setAttribute("aria-expanded", "true");
    root.setAttribute("aria-modal", narrow() ? "true" : "false");
    place();
    search.addEventListener("input", UI.debounce(() => { P && (P.q = search.value.trim().toLowerCase()); drawPanel(); }, 120));
    search.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && search.value) { e.stopPropagation(); e.preventDefault(); search.value = ""; P.q = ""; drawPanel(); }
      else if (e.key === "ArrowDown") { e.preventDefault(); focusItem(0); }
    });
    root.addEventListener("keydown", onPanelKey);
    list.addEventListener("keydown", onListKey);
    list.addEventListener("click", onListClick);
    drawPanel();
    focusTab();
    clock = setInterval(() => { if (P) P.list.querySelectorAll("time[data-at]").forEach((t) => { t.textContent = ago(Number(t.dataset.at)); }); }, 30000);
  }
  let clock = 0;

  function closePanel(restoreFocus) {
    if (!P) return;
    const { root, opener } = P;
    const had = root.contains(document.activeElement);
    root.remove();
    P = null;
    clearInterval(clock);
    const bell = $("notifyBtn");
    if (bell) bell.setAttribute("aria-expanded", "false");
    if (restoreFocus || had) (opener && document.contains(opener) && opener !== document.body ? opener : bell).focus({ preventScroll: true });
  }
  UI.toggleNotify = (force) => (force === false || (P && force !== true) ? closePanel(true) : openPanel());
  UI.showNotifications = (kind) => openPanel(kind);

  function focusTab() { if (!P) return; const t = P.tabs.querySelector('[aria-selected="true"]'); if (t) t.focus(); }
  const itemEls = () => (P ? [...P.list.querySelectorAll(":scope > li.nt-item")] : []);
  function focusItem(i) {
    const els = itemEls();
    if (!els.length) return;
    const n = els[Math.max(0, Math.min(els.length - 1, i))];
    els.forEach((x) => { x.tabIndex = x === n ? 0 : -1; });
    n.focus();
    n.scrollIntoView({ block: "nearest" });
  }

  function onPanelKey(e) {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closePanel(true); return; }
    if (e.key === "Tab" && P && P.root.getAttribute("aria-modal") === "true") UI.trapTab(e, P.root);
  }
  function onListKey(e) {
    const li = e.target.closest && e.target.closest("li.nt-item");
    if (!li) return;
    const onButton = e.target.tagName === "BUTTON";
    const els = itemEls(), i = els.indexOf(li), id = li.dataset.id;
    const k = e.key;
    if (k === "ArrowDown" || k === "ArrowUp") { e.preventDefault(); focusItem(i + (k === "ArrowDown" ? 1 : -1)); }
    else if (k === "Home" && !onButton) { e.preventDefault(); focusItem(0); }
    else if (k === "End" && !onButton) { e.preventDefault(); focusItem(els.length - 1); }
    else if ((k === "Enter" || k === " ") && !onButton) { e.preventDefault(); activate(id); }
    else if (k === "Delete" || (k === "Backspace" && !onButton)) { e.preventDefault(); del(id, i); }
    else if ((k === "r" || k === "R") && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); UI.notifications.toggleRead(id); announce(find(id) && find(id).read ? "Marked as read" : "Marked as unread"); refocus(id); }
    else if ((k === "p" || k === "P") && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); UI.notifications.togglePin(id); announce(find(id) && find(id).pin ? "Pinned to the top" : "Unpinned"); refocus(id); }
  }
  function refocus(id) { const els = itemEls(); const j = els.findIndex((x) => x.dataset.id === id); if (j >= 0) focusItem(j); }
  function onListClick(e) {
    const b = e.target.closest("button[data-do]");
    const li = e.target.closest("li.nt-item");
    if (!li) return;
    const id = li.dataset.id;
    if (!b) { if (!e.target.closest("a, button, input")) activate(id); return; }
    e.stopPropagation();
    const what = b.dataset.do;
    if (what === "open") openItem(id);
    else if (what === "read") { UI.notifications.toggleRead(id); announce(find(id) && find(id).read ? "Marked as read" : "Marked as unread"); refocusButton(id, "read"); }
    else if (what === "pin") { UI.notifications.togglePin(id); announce(find(id) && find(id).pin ? "Pinned to the top" : "Unpinned"); refocusButton(id, "pin"); }
    else if (what === "del") del(id, itemEls().indexOf(li));
    else if (what === "more") { if (P.open.has(id)) P.open.delete(id); else P.open.add(id); drawPanel(); refocusButton(id, "more"); }
    else if (what === "sub") { const it = find(id); const s = it && it.sub && it.sub[Number(b.dataset.i)]; if (s && s.act) openItem(id, s.act); }
  }
  function refocusButton(id, what) {
    if (!P) return;
    const li = P.list.querySelector('li[data-id="' + CSS.escape(id) + '"]');
    const b = li && li.querySelector('button[data-do="' + what + '"]');
    if (b) b.focus(); else if (li) refocus(id);
  }
  /** Enter or a click on the notification: open where it points; without a place, show its details or mark it read. */
  function activate(id) {
    const it = find(id);
    if (!it) return;
    if (it.act) { openItem(id); return; }
    if (it.sub && it.sub.length) { if (P.open.has(id)) P.open.delete(id); else P.open.add(id); }
    if (!it.read) it.read = true;
    save();
    refocus(id);
  }
  function del(id, i) {
    const x = UI.notifications.remove(id);
    if (!x) return;
    announce("Notification deleted");
    UI.toast("Notification deleted", { undo: () => UI.notifications.restore([x]) });
    focusItem(Math.max(0, i));
  }

  // ------------------------------------------------------------------ drawing the panel
  function counts() {
    const c = { all: 0 };
    for (const k of KINDS) c[k.id] = 0;
    for (const x of items) if (!x.read) { c.all++; c[x.k]++; }
    return c;
  }
  function drawTabs(c) {
    const tabs = [{ id: "all", label: "All", icon: "list" }, ...KINDS];
    P.tabs.replaceChildren(...tabs.map((k) => {
      const on = P.kind === k.id;
      const b = el("button", { type: "button", role: "tab", class: "nt-tab" + (on ? " on" : ""), id: "ntTab-" + k.id, "aria-selected": String(on), "aria-controls": "ntPanelBody", tabindex: on ? "0" : "-1", "data-kind": k.id },
        UI.icon(k.icon), el("span", { class: "nt-tab-l", text: k.label }), c[k.id] ? el("span", { class: "count warn nt-tab-n", text: c[k.id] > 99 ? "99+" : String(c[k.id]) }) : null);
      if (c[k.id]) b.append(el("span", { class: "sr-only" }, ", ", el("span", { text: "Unread" }), ": " + c[k.id]));
      b.addEventListener("click", () => { P.kind = k.id; UI.store.set("notify_tab", k.id); drawPanel(); focusTab(); });
      b.addEventListener("keydown", (e) => {
        const all = [...P.tabs.querySelectorAll("[role=tab]")], i = all.indexOf(b);
        const rtl = getComputedStyle(P.tabs).direction === "rtl";
        let j = -1;
        if (e.key === "ArrowRight") j = i + (rtl ? -1 : 1);
        else if (e.key === "ArrowLeft") j = i + (rtl ? 1 : -1);
        else if (e.key === "Home") j = 0;
        else if (e.key === "End") j = all.length - 1;
        else if (e.key === "ArrowDown") { e.preventDefault(); focusItem(0); return; }
        if (j < 0) return;
        e.preventDefault();
        const t = all[(j + all.length) % all.length];
        P.kind = t.dataset.kind; UI.store.set("notify_tab", P.kind); drawPanel(); focusTab();
      });
      return b;
    }));
    P.body.setAttribute("aria-labelledby", "ntTab-" + P.kind);
  }
  function drawTools(c, shown) {
    const inKind = P.kind !== "all";
    const markAll = UI.btn(inKind ? "Mark this section read" : "Mark all read", { icon: "check", cls: "sm" });
    markAll.disabled = !c[P.kind];
    markAll.addEventListener("click", () => { const n = UI.notifications.markAll(P.kind); if (n) announce("Marked as read"); });
    const clearSec = UI.btn(inKind ? "Clear this section" : "Clear all", { icon: "trash", cls: "sm" });
    clearSec.disabled = !shown;
    clearSec.addEventListener("click", () => {
      if (!inKind) { clearAll(); return; }
      const out = UI.notifications.clear(P.kind);
      if (out.length) { announce("Section cleared"); UI.toast("Section cleared", { undo: () => UI.notifications.restore(out) }); }
    });
    P.tools.replaceChildren(markAll, clearSec);
  }
  function clearAll() {
    if (!items.length) return;
    if (!window.confirm(T("Delete every notification in every section? Pinned ones are deleted too."))) return;
    UI.notifications.clear("all");
    announce("All notifications deleted");
  }
  function drawFoot(c) {
    const keep = prefs().keepDays;
    const set = UI.btn("Notification settings", { icon: "sliders", cls: "xs ghost" });
    set.addEventListener("click", () => { closePanel(false); UI.showSettings && UI.showSettings("notifications"); });
    const parts = [el("span", { class: "hint", text: keep === 1 ? "Kept for 1 day" : "Kept for " + keep + " days" }), el("span", { class: "grow" })];
    if (P.kind !== "all") {
      const all = UI.btn("Mark everything read", { cls: "xs ghost" });
      all.disabled = !c.all;
      all.addEventListener("click", () => { if (UI.notifications.markAll("all")) announce("Marked as read"); });
      const clr = UI.btn("Clear all", { cls: "xs ghost" });
      clr.disabled = !items.length;
      clr.addEventListener("click", clearAll);
      parts.push(all, clr);
    }
    if (!prefs().enabled) parts.unshift(el("span", { class: "hint nt-off", text: "Pop-ups are off" }));
    parts.push(set);
    P.foot.replaceChildren(...parts);
  }
  const hay = (x) => [x.t, x.b, x.target, ...(x.bc || []).map((c) => causeWord(c[0])), ...(x.sub || []).map((s) => s.t + " " + (s.b || "") + " " + (s.c || []).map((c) => causeWord(c[0])).join(" "))].join(" ").toLowerCase() + " " + (UI.tr ? [x.t, x.b].map((s) => (s ? UI.tr(s) : "")).join(" ").toLowerCase() : "");

  function drawPanel() {
    if (!P) return;
    const focusId = P.list.contains(document.activeElement) ? (document.activeElement.closest("li.nt-item") || {}).dataset : null;
    const focusDo = focusId && document.activeElement.dataset ? document.activeElement.dataset.do : null;
    const scroll = P.body.scrollTop;
    const c = counts();
    drawTabs(c);
    let list = items.filter(visibleKinds(P.kind));
    const total = list.length;
    if (P.q) list = list.filter((x) => hay(x).includes(P.q));
    list.sort((a, b) => (b.pin ? 1 : 0) - (a.pin ? 1 : 0) || b.at - a.at);
    drawTools(c, total);
    drawFoot(c);
    P.list.replaceChildren();
    if (!list.length) {
      P.list.append(el("li", { class: "nt-empty" }, UI.icon(P.q ? "search" : "bell", "big"),
        el("p", { text: P.q ? "Nothing matches this filter." : total ? "" : P.kind === "all" ? "No notifications yet." : "Nothing in this section." }),
        P.q ? null : el("p", { class: "hint", text: "Finished and stopped runs, leads waiting for you, sites that blocked or failed, updates and connection messages are listed here." })));
    }
    let pinnedHead = false, restHead = false;
    list.forEach((x, i) => {
      if (x.pin && !pinnedHead) { pinnedHead = true; P.list.append(el("li", { class: "nt-group-h", "aria-hidden": "true", text: "Pinned" })); }
      if (!x.pin && pinnedHead && !restHead) { restHead = true; P.list.append(el("li", { class: "nt-group-h", "aria-hidden": "true", text: "Earlier" })); }
      P.list.append(itemEl(x, i === 0));
    });
    P.body.scrollTop = scroll;
    if (focusId && focusId.id) {
      const li = P.list.querySelector('li[data-id="' + CSS.escape(focusId.id) + '"]');
      const b = li && focusDo ? li.querySelector('button[data-do="' + focusDo + '"]') : null;
      if (b) b.focus(); else if (li) { itemEls().forEach((y) => { y.tabIndex = y === li ? 0 : -1; }); li.focus(); }
    }
    place();
  }

  function itemEl(x, first) {
    const kind = KIND[x.k], sev = SEV[x.sev] || SEV.info;
    const tid = "nt-t-" + x.id, bid = "nt-b-" + x.id;
    const li = el("li", { class: "nt-item sev-" + x.sev + (x.read ? "" : " unread") + (x.pin ? " pinned" : ""), "data-id": x.id, tabindex: first ? "0" : "-1", "aria-labelledby": tid, "aria-describedby": x.b ? bid : null });
    const top = el("div", { class: "nt-top" },
      x.read ? null : el("span", { class: "nt-dot", title: "Unread" }, el("span", { class: "sr-only", text: "Unread" })),
      el("span", { class: "nt-t", id: tid, text: x.t }),
      x.n > 1 ? el("span", { class: "count nt-n", title: "Repeated " + x.n + " times", text: "×" + x.n }) : null,
      x.pin ? el("span", { class: "nt-pinmark", title: "Pinned" }, UI.icon("pushpin"), el("span", { class: "sr-only", text: "Pinned" })) : null);
    const meta = el("div", { class: "nt-meta" },
      el("span", { class: "nt-sev" }, UI.icon(sev[0]), el("span", { text: sev[1] })),
      el("time", { datetime: new Date(x.at).toISOString(), "data-at": String(x.at), title: absolute(x.at), text: ago(x.at) }),
      P.kind === "all" ? el("span", { class: "nt-kind", text: kind.label }) : null,
      x.target ? el("span", { class: "nt-target", translate: "no", text: x.target }) : null);
    const main = el("div", { class: "nt-main" }, top, x.b ? el("p", { class: "nt-b", id: bid, text: x.b }) : null, x.bc && x.bc.length ? causesEl(x.bc, "nt-b nt-causes") : null, meta);
    if (x.sub && x.sub.length) {
      const open = P.open.has(x.id);
      const n = x.sub.length + (x.more || 0);
      main.append(el("button", { type: "button", class: "btn xs ghost nt-more", "data-do": "more", "aria-expanded": String(open), "aria-controls": "nt-s-" + x.id },
        UI.icon("chevron", "caret"), el("span", { text: (open ? "Hide the " : "Show the ") + n + " details" })));
      if (open) {
        const ul = el("ul", { class: "nt-sub", id: "nt-s-" + x.id });
        x.sub.forEach((s, i) => {
          const line = [el("span", { class: "nt-sub-t", translate: "no", text: s.t }), s.b ? el("span", { class: "nt-sub-b", text: s.b }) : null, s.c && s.c.length ? causesEl(s.c, "nt-sub-b") : null];
          ul.append(el("li", {}, s.act ? el("button", { type: "button", class: "nt-subbtn", "data-do": "sub", "data-i": String(i), title: "Open" }, ...line) : el("span", { class: "nt-subline" }, ...line)));
        });
        if (x.more) ul.append(el("li", { class: "hint", text: "and " + UI.n(x.more) + " more" }));
        main.append(ul);
      }
    }
    const act = (what, icon, label, pressed) => {
      const b = el("button", { type: "button", class: "btn icon-btn xs", "data-do": what, title: label, "aria-label": label }, UI.icon(icon));
      if (pressed != null) b.setAttribute("aria-pressed", String(pressed));
      return b;
    };
    const acts = el("div", { class: "nt-acts" },
      x.act ? act("open", "external", "Open") : null,
      act("read", x.read ? "circle" : "check", x.read ? "Mark as unread (r)" : "Mark as read (r)"),
      act("pin", "pushpin", x.pin ? "Unpin (p)" : "Pin to the top (p)", x.pin),
      act("del", "trash", "Delete (Delete)"));
    li.append(el("span", { class: "nt-ico", "aria-hidden": "true" }, UI.icon(kind.icon)), main, acts);
    return li;
  }

  // ------------------------------------------------------------------ wiring
  const bell = $("notifyBtn");
  if (bell) bell.addEventListener("click", () => UI.toggleNotify());
  document.addEventListener("mousedown", (e) => { if (P && !P.root.contains(e.target) && !(bell && bell.contains(e.target)) && !e.target.closest(".toasts")) closePanel(false); });
  window.addEventListener("resize", () => { if (P) { P.root.setAttribute("aria-modal", narrow() ? "true" : "false"); place(); } });
  window.addEventListener("storage", (e) => {
    if (e.key === STORE) { items = clean(readJSON(STORE, [])); changed(); }
    else if (e.key === GONE) { const g = readJSON(GONE, []); gone = Array.isArray(g) ? g : []; }
  });
  window.addEventListener("argus:notify-prefs", () => { save(); });
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", paintBell); else paintBell();

  // =================================================================== events
  // Where the notifications come from. Each one is a real event of the interface or the server; nothing is invented.

  const plural = (n, one, many) => (n === 1 ? one : many.replace("{}", UI.n(n)));
  const durText = (ms) => (UI.dur ? UI.dur(ms) : Math.round(ms / 1000) + "s");

  // ---- runs: the list of investigations (polled every few seconds) says when one starts, ends, or is saved as a case.
  // What was seen running is kept, so a run that ended while the page was closed is still reported when it reopens.
  let runs = readJSON(RUNS, {});
  if (!runs || typeof runs !== "object" || Array.isArray(runs)) runs = {};
  let baselined = false;
  const saveRuns = () => { try { localStorage.setItem(RUNS, JSON.stringify(runs)); } catch (e) { /* ignore */ } };
  /** True when this browser saw the investigation running (its end is news; the end of a reopened saved case is not). */
  UI.notifySawRunning = (id) => !!(runs[id] && runs[id].r);
  /** A run is (still) running: its end is news. fresh: this browser just started it, so its start is listed too. */
  UI.notifyMarkRunning = (id, fresh) => { runs[id] = Object.assign(runs[id] || {}, { r: true, s: "running" }, fresh ? { f: true } : null); saveRuns(); };

  UI.notifyRuns = function notifyRuns(list) {
    if (!Array.isArray(list)) return;
    runs = Object.assign(readJSON(RUNS, {}) || {}, runs);
    const next = {};
    for (const s of list) {
      const p = runs[s.id];
      const label = (UI.targetLabel && UI.targetLabel(s.target)) || s.id;
      const r = (p && p.r) || s.state === "running";
      if (s.state === "running" && !(p && p.st) && ((!p && baselined) || (p && p.f))) {
        UI.notify({ kind: "runs", key: "run:" + s.id + ":start", ifNew: true, read: true, title: "Investigation started: " + label, target: label, scanId: s.id, action: { go: "case" } });
      }
      if (p && p.r && p.s === "running" && s.state !== "running") {
        runEnded(s.id, s.state, label, { hits: s.hits, error: s.error, caseId: s.case }, null);
        // the open case gets its report through its own stream (UI.onDone); for another one, read the finished report
        // once, so its leads and blocked sites are reported too
        if (s.state !== "failed" && !(UI.S && UI.S.id === s.id)) {
          const id = s.id, target = s.target;
          UI.api("/api/scans/" + encodeURIComponent(id) + "/export?format=json").then((rep) => UI.notifyRunDone({ id, target }, rep)).catch(() => {});
        }
      }
      if (r && s.case && !(p && p.c)) {
        UI.notify({ kind: "system", key: "case:" + s.id, ifNew: true, quiet: true, title: "Case saved: " + label, body: "Saved on this machine. It can be reopened after a restart from Saved cases.",
          target: label, scanId: s.id, caseId: s.case, action: { go: "case" } });
      }
      next[s.id] = { s: s.state, r, c: s.case || (p && p.c) || "", st: s.state === "running" || !!(p && p.st), d: !!(p && p.d) };
    }
    runs = next; // investigations the server no longer lists (it restarted) are forgotten
    baselined = true;
    saveRuns();
  };

  /** The end of a run: from the list (counts only) or from the finished report (rep: the full counts). */
  function runEnded(id, state, label, info, rep) {
    const word = { done: "Investigation finished: {}", cancelled: "Investigation stopped: {}", failed: "Investigation failed: {}" }[state] || "Investigation finished: {}";
    let body = "";
    if (state === "failed") body = info.error || "";
    else if (rep) {
      const people = (rep.identities || []).length, accounts = (rep.accounts || []).length;
      const gaps = rep.coverage ? rep.coverage.real : (rep.failures || []).length;
      const took = Date.parse(rep.finished_at) - Date.parse(rep.started_at);
      body = [plural((rep.findings || []).length, "1 finding", "{} findings"), plural(people, "1 person", "{} people"), plural(accounts, "1 account", "{} accounts"),
        gaps ? plural(gaps, "1 coverage gap", "{} coverage gaps") : null, took > 0 ? "Took: " + durText(took) : null].filter(Boolean).join(" · ");
      if (state === "cancelled") body = "What was found so far is kept. · " + body;
    } else if (info.hits != null) body = plural(info.hits, "1 finding", "{} findings") + (state === "cancelled" ? " · What was found so far is kept." : "");
    UI.notify({ kind: "runs", key: "run:" + id + ":end", ifNew: !rep, severity: state === "failed" ? "error" : state === "cancelled" ? "warn" : "ok",
      title: word.replace("{}", label), body, target: label, scanId: id, caseId: info.caseId, action: { go: "case" } });
  }

  const siteOf = (f) => (f.source || f.module || "unknown").replace(/ (profile card|public posts|posts|channel)$/i, "");
  const causeOf = (f) => (UI.causeOf ? UI.causeOf(f) : f.cause || "other");
  const missingTool = (f) => /not installed|not in PATH/i.test(f.error || "");

  /** Per-site lines of a set of failed checks, busiest site first. */
  function siteLines(list) {
    const by = new Map();
    for (const f of list) {
      const k = siteOf(f);
      const e = by.get(k) || { n: 0, causes: new Map() };
      e.n++;
      const c = causeOf(f);
      e.causes.set(c, (e.causes.get(c) || 0) + 1);
      by.set(k, e);
    }
    const rows = [...by.entries()].sort((a, b) => b[1].n - a[1].n || a[0].localeCompare(b[0]));
    return {
      sites: rows.length,
      sub: rows.slice(0, MAX_SUB).map(([site, e]) => ({ t: site, c: [...e.causes.entries()].sort((a, b) => b[1] - a[1]) })),
      more: Math.max(0, rows.length - MAX_SUB),
    };
  }

  /** The finished report of a run this browser saw running: the end of the run, its leads and its errors. */
  UI.notifyRunDone = function notifyRunDone(S, rep) {
    if (!S || !rep || !UI.notifySawRunning(S.id) || runs[S.id].d) return; // d: its report was already read (reopening the case later says nothing)
    runs[S.id].d = true;
    saveRuns();
    const id = S.id, label = (UI.targetLabel && UI.targetLabel(rep.target || S.target)) || id;
    const caseId = runs[id] && runs[id].c;
    runEnded(id, rep.interrupted ? "cancelled" : "done", label, { caseId }, rep);
    const base = { scanId: id, caseId, target: label };
    const toCoverage = { go: "section", tab: "evidence", sec: "coverage" };

    // ---- leads that need the analyst
    let toast = true;
    const lead = (o) => { UI.notify(Object.assign({ kind: "leads", ifNew: true, quiet: !toast }, base, o)); toast = false; };
    const offers = rep.offers || [];
    if (offers.length) {
      lead({ key: "leads:" + id + ":offers", title: plural(offers.length, "1 lead waits for your approval", "{} leads wait for your approval"),
        body: "Found but not followed: nothing was sent to them. Each one can be checked with one click after its plan is shown.", action: toCoverage,
        sub: offers.map((o) => ({ t: o.type + ": " + o.value, b: o.why, act: { go: "findings", q: o.value } })), more: Math.max(0, offers.length - MAX_SUB) });
    }
    const steps = (rep.discovery && rep.discovery.steps) || [];
    const early = steps.filter((s) => s.early && s.action === "followed");
    if (early.length) {
      lead({ key: "leads:" + id + ":early", title: plural(early.length, "1 lead was followed while the first pass ran", "{} leads were followed while the first pass ran"),
        body: "Strong leads (an address or site the person states) were followed at once instead of waiting for the first pass.", action: toCoverage,
        sub: early.map((s) => ({ t: s.type + ": " + s.value, b: (s.findings || 0) + " found, " + (s.entities || 0) + " new", act: { go: "findings", q: s.value } })), more: Math.max(0, early.length - MAX_SUB) });
    }
    const retracted = steps.filter((s) => s.action === "retracted");
    if (retracted.length) {
      lead({ key: "leads:" + id + ":retracted", severity: "warn", title: plural(retracted.length, "1 early lead was kept apart", "{} early leads were kept apart"),
        body: "The full results tie them to another candidate: what they found is quarantined, not merged into the person, and offered for your approval.", action: toCoverage,
        sub: retracted.map((s) => ({ t: s.type + ": " + s.value, b: s.reason, act: { go: "findings", q: s.value } })), more: Math.max(0, retracted.length - MAX_SUB) });
    }
    if (rep.ambiguity) {
      lead({ key: "leads:" + id + ":ambiguity", severity: "warn", title: "Several people match this search", body: rep.ambiguity, action: { go: "section", tab: "identity" } });
    }

    // ---- errors and blocks
    toast = true;
    const err = (o) => { UI.notify(Object.assign({ kind: "errors", ifNew: true, quiet: !toast }, base, o)); toast = false; };
    const broken = (rep.modules || []).filter((m) => m.error);
    if (broken.length) {
      err({ key: "errors:" + id + ":collectors", severity: "error", title: plural(broken.length, "1 collector stopped with an error", "{} collectors stopped with an error"),
        body: broken.slice(0, 3).map((m) => m.name).join(", ") + (broken.length > 3 ? "…" : ""), action: toCoverage,
        sub: broken.map((m) => ({ t: m.name + (m.via ? " ↳ " + m.via : ""), b: String(m.error).split("\n")[0].slice(0, 200), act: { go: "collector", name: m.name } })), more: Math.max(0, broken.length - MAX_SUB) });
    }
    const fails = rep.failures || [];
    const tools = fails.filter(missingTool);
    if (tools.length) {
      const names = [...new Set(tools.map((f) => f.source))];
      err({ key: "errors:" + id + ":tools", severity: "warn", title: plural(names.length, "1 external tool is not installed", "{} external tools are not installed"),
        body: "Install them, or point ARGUS_TOOL_<NAME>_BIN at them, to use them in the next run. argus -doctor lists what is missing.", action: toCoverage,
        sub: names.map((n) => ({ t: n, b: (tools.find((f) => f.source === n) || {}).error })), more: Math.max(0, names.length - MAX_SUB) });
    }
    const rest = fails.filter((f) => !missingTool(f) && causeOf(f) !== "dead_definition");
    const byDesign = (f) => (UI.BY_DESIGN || new Set()).has(causeOf(f));
    const blocked = rest.filter(byDesign);
    if (blocked.length) {
      const s = siteLines(blocked);
      err({ key: "errors:" + id + ":blocked", severity: "info", title: plural(s.sites, "1 site blocked during this run", "{} sites blocked during this run"),
        body: "Bot checks, sign-in walls and refusals. ARGUS does not get past them: open these by hand.", action: toCoverage, sub: s.sub, more: s.more });
    }
    const failed = rest.filter((f) => !byDesign(f));
    if (failed.length) {
      const s = siteLines(failed);
      const tally = new Map();
      for (const f of failed) { const c = causeOf(f); tally.set(c, (tally.get(c) || 0) + 1); }
      err({ key: "errors:" + id + ":failed", severity: "warn", title: plural(s.sites, "1 site failed during this run", "{} sites failed during this run"),
        causes: [...tally.entries()].sort((a, b) => b[1] - a[1]).slice(0, 4), action: toCoverage, sub: s.sub, more: s.more });
    }
  };

  /** A run that failed before it produced a report. */
  UI.notifyRunFailed = function notifyRunFailed(S, msg) {
    if (!S || !UI.notifySawRunning(S.id)) return;
    const label = (UI.targetLabel && UI.targetLabel(S.target)) || S.id;
    runEnded(S.id, "failed", label, { error: msg || "", caseId: runs[S.id] && runs[S.id].c }, { failed: true });
  };
})();
