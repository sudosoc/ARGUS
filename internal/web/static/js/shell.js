"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The application shell: top bar controls (theme, density, status pill), the
// command palette / global search, keyboard shortcuts and their help overlay,
// and the first-use notice.
(function () {
  const { $, el } = UI;
  const root = document.documentElement;

  // ------------------------------------------------------------ theme/density
  function applyTheme(t) {
    root.setAttribute("data-theme", t);
    UI.store.set("theme", t);
    if (UI.applyThemeSlot) UI.applyThemeSlot(t); // the theme chosen for this mode in Settings > Appearance
    const b = $("themeBtn");
    b.replaceChildren(UI.icon(t === "dark" ? "moon" : "sun"));
    b.title = `Theme: ${t} (t). Switch to ${t === "dark" ? "light" : "dark"}`;
    b.setAttribute("aria-label", b.title);
    if (UI.S) { UI.scheduleRender(true); UI.graphRedraw && UI.graphRedraw(); }
  }
  UI.toggleTheme = () => applyTheme(root.getAttribute("data-theme") === "dark" ? "light" : "dark");
  function applyDensity(d) {
    root.setAttribute("data-density", d);
    UI.store.set("density", d);
    const b = $("densityBtn");
    b.title = `Density: ${d} (d). Switch to ${d === "compact" ? "comfortable" : "compact"}`;
    b.setAttribute("aria-label", b.title);
    b.setAttribute("aria-pressed", String(d === "compact"));
  }
  UI.toggleDensity = () => applyDensity(root.getAttribute("data-density") === "compact" ? "comfortable" : "compact");

  // ------------------------------------------------------------ status pieces
  let connOK = true;
  UI.setConn = function setConn(ok) {
    const c = $("conn");
    c.className = "conn " + (ok ? "ok" : "bad");
    c.replaceChildren(UI.icon(ok ? "check" : "alert"), el("span", { text: ok ? "Connected" : "Server unreachable" }));
    if (ok === connOK) return;
    connOK = ok;
    // the notification centre records both changes (and shows the toast for "restored" when System pop-ups are on)
    const minute = Math.floor(Date.now() / 60000);
    if (UI.notify) UI.notify(ok ? { kind: "system", severity: "ok", key: "conn:up:" + minute, ifNew: true, title: "Connection to the server restored." }
      : { kind: "system", severity: "error", key: "conn:down:" + minute, ifNew: true, quiet: true, title: "The server cannot be reached.", body: "Results already on screen were kept; the page kept trying every few seconds." });
    else if (ok) UI.toast("Connection restored.", "ok");
    if (ok) { UI.clearBanner("net"); if (UI.S && UI.S.state === "running" && UI.S.es && UI.S.es.readyState === 2) UI.openScan(UI.S.id); }
    else UI.banner("net", "The server cannot be reached. Results already on screen are kept; the page keeps trying every few seconds.", { label: "Retry now", run: retryConn });
  };
  async function retryConn() {
    try { await UI.api("/api/info"); UI.setConn(true); UI.refreshHistory && UI.refreshHistory(); } catch (e) { UI.toast("Still unreachable. Check that the ARGUS server is still running.", "error"); }
  }
  window.addEventListener("offline", () => UI.setConn(false));
  window.addEventListener("online", retryConn);

  /** A notice bar under the top bar (one per id): a lost connection, a stream that stopped. `act` = { label, run } adds a button. */
  UI.banner = function banner(id, msg, act) {
    let host = $("banners");
    if (!host) { host = el("div", { id: "banners", class: "banners", role: "alert" }); document.body.append(host); }
    let b = host.querySelector('[data-banner="' + id + '"]');
    if (!b) { b = el("div", { class: "banner", "data-banner": id }); host.append(b); }
    b.replaceChildren(UI.icon("alert"), el("span", { class: "bn-t", text: msg }));
    if (act) { const a = UI.btn(act.label, { cls: "sm" }); a.addEventListener("click", act.run); b.append(a); }
    const x = UI.btn("", { icon: "x", cls: "icon-btn xs", title: "Dismiss" });
    x.addEventListener("click", () => b.remove());
    b.append(x);
  };
  UI.clearBanner = function clearBanner(id) { const b = document.querySelector('#banners [data-banner="' + id + '"]'); if (b) b.remove(); };

  // Top-bar pill: progress of the open investigation, or how many are running.
  UI.updatePill = function updatePill() {
    const pill = $("scanPill");
    const S = UI.S;
    const running = S && S.state === "running";
    const others = (UI.runningCount || 0) - (running ? 1 : 0);
    if (!running && others <= 0) { pill.hidden = true; return; }
    pill.hidden = false;
    const fill = $("pillFill");
    const w = running ? parseInt($("overallFill").style.width, 10) || 0 : 0;
    fill.style.width = w + "%";
    $("pillText").textContent = running
      ? `Collecting · ${UI.n(S.findings.length)} findings` + (others > 0 ? ` · +${others} more` : "")
      : `${others} investigation${others === 1 ? "" : "s"} running`;
  };

  // ------------------------------------------------------------- shortcuts
  // [group, keys, description]. "a | b" lists alternatives, "a+b" is a chord.
  const SHORTCUTS = [
    ["General", "Ctrl+K | /", "Command palette: search this case or run any command"],
    ["General", "?", "Show this help"],
    ["General", "Esc", "Close the palette, a menu, the details drawer or this help"],
    ["General", "Home", "Back to the top of the page (when no field has focus)"],
    ["Review", "y | n | a | s", "In the Review queue: y this is the subject, n it is not, a keep the two apart, s skip"],
    ["Review", "u | z", "In the Review queue: undo the last decision, redo it"],
    ["General", "t", "Switch between dark and light theme"],
    ["General", "d", "Switch between compact and comfortable density"],
    ["General", "b", "Open or close the notifications"],
    ["Navigate", "1–8", "Jump to a page: 1 Summary, 2 Person, 3 Accounts, 4 Posts, 5 Connections, 6 Infrastructure, 7 Places & time, 8 Evidence & report; the rail on the left holds the sections of the page"],
    ["Navigate", ", | .", "Previous / next section of the open page"],
    ["Navigate", "← | →", "Move between pages when a page tab has focus"],
    ["Navigate", "Alt+← | Alt+→", "Browser back / forward: pages and sections are kept in the address, so a reload or a bookmark returns to the same place (the drawer uses these keys while it is open)"],
    ["Navigate", "[", "Show or hide the left case panel"],
    ["Investigation", "n", "New investigation: focus the first field of the form"],
    ["Investigation", "Ctrl+Enter", "Start the investigation (from any form field)"],
    ["Details drawer", "Alt+← | Alt+→", "Earlier / later item you opened in the drawer (also the arrows in its header)"],
    ["Details drawer", "Esc", "Close the drawer (a pinned drawer stays open until you unpin it or press its close button)"],
    ["Findings table", "j | k", "Next / previous row"],
    ["Findings table", "Enter", "Expand the focused row to its full evidence"],
    ["Findings table", "x", "Select the focused row"],
    ["Relationship graph", "+ | -", "Zoom in / out (graph focused)"],
    ["Relationship graph", "0", "Fit the graph to the screen (graph focused)"],
    ["Values", "Shift+F10 | Menu", "Actions for the focused value: copy, search, new investigation from it (right-click or a long press does the same)"],
    ["Picture viewer", "← | →", "Previous / next picture"],
    ["Picture viewer", "0", "Fit the picture to the screen (wheel, double-click or pinch to zoom)"],
    ["Picture viewer", "i", "Show or hide what the case knows about the picture"],
    ["Notifications", "← | →", "Move between the sections (a section tab focused)"],
    ["Notifications", "↑ | ↓", "Move between notifications"],
    ["Notifications", "Enter", "Open where the notification points (the case, the finding, the coverage page, Settings)"],
    ["Notifications", "r", "Mark the focused notification read or unread"],
    ["Notifications", "p", "Pin the focused notification to the top, or unpin it"],
    ["Notifications", "Delete", "Delete the focused notification (Undo in the message that follows)"],
    ["Notifications", "Esc", "Clear the filter, then close the notifications"],
    ["Run timeline", "+ | - | 0", "Zoom in / out / show the whole run (timeline focused)"],
    ["Run timeline", "← | →", "Move along the time axis when zoomed in (timeline focused)"],
  ];

  function showHelp() {
    const wrap = el("div", { class: "shortcuts" });
    let group = null;
    for (const [g, keys, desc] of SHORTCUTS) {
      if (g !== group) { group = g; wrap.append(el("h3", { class: "sc-group", text: g })); }
      const k = el("span", { class: "sc-keys" });
      keys.split(" | ").forEach((alt, i) => {
        if (i) k.append(el("span", { class: "plus", text: "or" }));
        alt.split("+").forEach((key, j) => { if (j) k.append(el("span", { class: "plus", text: "+" })); k.append(el("kbd", { text: key })); });
      });
      wrap.append(el("div", { class: "sc-row" }, k, el("div", { class: "sc-desc", text: desc })));
    }
    const tour = UI.startTour ? UI.btn("Show the tour again", { icon: "eye", cls: "sm", on: () => UI.startTour() }) : null;
    overlay("Keyboard shortcuts", el("div", { class: "modal-body" }, tour ? el("div", { class: "help-tour" }, tour) : null, wrap), { id: "helpOverlay" });
  }

  // --------------------------------------------------------- overlay helper
  let overlayEl = null, overlayOpener = null;
  function overlay(title, content, opts = {}) {
    closeOverlay();
    overlayOpener = document.activeElement;
    const close = UI.btn("", { icon: "x", cls: "icon-btn", title: "Close (Esc)" });
    close.addEventListener("click", closeOverlay);
    const box = el("div", { class: "modal " + (opts.cls || ""), role: "dialog", "aria-modal": "true", "aria-label": title }, el("header", { class: "modal-head" }, el("h2", { text: title }), close), content);
    overlayEl = el("div", { class: "overlay", id: opts.id || "overlay" }, box);
    overlayEl.addEventListener("mousedown", (e) => { if (e.target === overlayEl) closeOverlay(); });
    overlayEl.addEventListener("keydown", (e) => UI.trapTab(e, box));
    $("overlays").append(overlayEl);
    close.focus();
    return box;
  }
  /** Keep Tab / Shift+Tab inside a dialog: from the last control it goes to the first, and the other way round. */
  UI.trapTab = function trapTab(e, box) {
    if (e.key !== "Tab") return;
    const f = [...box.querySelectorAll('a[href], button, input, select, textarea, summary, [tabindex]:not([tabindex="-1"])')].filter((x) => !x.disabled && !x.hidden && x.offsetParent !== null);
    if (!f.length) { e.preventDefault(); return; }
    const first = f[0], last = f[f.length - 1], a = document.activeElement;
    if (!box.contains(a)) { e.preventDefault(); first.focus(); }
    else if (e.shiftKey && a === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && a === last) { e.preventDefault(); first.focus(); }
  };
  function closeOverlay() {
    if (!overlayEl) return;
    overlayEl.remove();
    overlayEl = null;
    if (overlayOpener && document.contains(overlayOpener)) overlayOpener.focus();
    else if ($("workspace")) $("workspace").focus({ preventScroll: true });
    overlayOpener = null;
  }
  UI.closeOverlay = closeOverlay;

  // ----------------------------------------------------------- command palette
  let caseList = []; // cases the palette can open, loaded each time it opens
  const RECENT_KEY = "recent";
  const recents = () => { try { const a = JSON.parse(UI.store.get(RECENT_KEY, "[]")); return Array.isArray(a) ? a.filter((x) => typeof x === "string") : []; } catch (e) { return []; } };
  const remember = (label) => UI.store.set(RECENT_KEY, JSON.stringify([label, ...recents().filter((x) => x !== label)].slice(0, 6)));
  /** Fuzzy match: every word must appear as a substring (best) or as letters in order (weaker). Returns a score, or -1 for no match. */
  function fuzzy(hay, q) {
    let total = 0;
    for (const w of q.split(/\s+/).filter(Boolean)) {
      const i = hay.indexOf(w);
      if (i >= 0) { total += 100 - Math.min(i, 60) + (i === 0 || hay[i - 1] === " " || hay[i - 1] === "›" ? 25 : 0); continue; }
      let at = 0, gaps = 0, ok = true;
      for (const ch of w) { const j = hay.indexOf(ch, at); if (j < 0) { ok = false; break; } gaps += j - at; at = j + 1; }
      if (!ok || w.length < 3) return -1; // one or two stray letters are not a match
      total += Math.max(5, 40 - gaps);
    }
    return total;
  }
  function commands() {
    const S = UI.S;
    const list = [];
    const add = (label, icon, run, keys, group, extra) => list.push({ label, icon, run, keys, group: group || "Commands", rec: true, hay: (label + " " + (extra || "")).toLowerCase() });
    if (S) {
      for (const { page, sec, empty } of UI.sectionList()) {
        const name = (UI.tr ? UI.tr(page.label) : page.label) + " › " + (UI.tr ? UI.tr(sec.label) : sec.label);
        add(name, sec.icon || page.icon, () => UI.go(page.id, sec.id), "", "Sections", (empty ? "not collected " : "") + page.label + " " + sec.label + " " + (sec.group || ""));
      }
      add("What next?", "list", () => UI.go("pg-summary"), "", "Commands", "next steps leads retry guide");
      if (UI.reviewNext) add("Review the next open question", "check", () => UI.reviewNext(), "", "Commands", "triage confirm reject keep apart decisions queue");
      UI.GROUPS.forEach((g, i) => add("Go to " + g.label, g.icon, () => UI.goGroup(g.id), String(i + 1), "Navigate", "group " + g.tabs.join(" ")));
      UI.legacyViews().forEach((t) => add("Go to " + t.label, t.icon, () => UI.selectTab(t.id), "", "Navigate", "page view " + t.page.replace("pg-", "")));
    }
      for (const c of caseList) add("Open case: " + c.label, "folder", c.run, "", "Cases", c.meta);
    add("New investigation", "plus", () => { UI.showPanel(true); UI.panelTab("new"); setTimeout(() => $("f_full_name") && $("f_full_name").focus(), 30); }, "n", "Commands", "start form");
    add("Saved cases", "folder", () => UI.showCases(), "", "Commands", "open compare history");
    add("Source status", "pulse", () => UI.showHealth(), "", "Commands", "health reachable services");
    add("Capabilities", "list", () => UI.showCapabilities(), "", "Commands", "collectors needs returns cost tools keys");
    if (UI.toggleNotify) add("Notifications", "bell", () => UI.toggleNotify(true), "b", "Commands", "alerts messages unread runs leads errors blocked updates system");
    add("Settings", "sliders", () => UI.showSettings(), "", "Commands", "language arabic english keys model openai claude gemini local api theme appearance update");
    if (UI.settingsCommands) UI.settingsCommands(add);
    add("Toggle case panel", "panel", () => UI.showPanel(!UI.panelOpen()), "[", "Commands", "sidebar left");
    add("Switch theme (dark / light)", "moon", () => UI.toggleTheme(), "t", "Commands", "dark light colour");
    add("Switch density (compact / comfortable)", "rows", () => UI.toggleDensity(), "d", "Commands", "rows spacing");
    add("Keyboard shortcuts", "help", showHelp, "?", "Commands", "help keys");
    if (UI.startTour) add("Show the tour again", "eye", () => UI.startTour(), "", "Commands", "tour guide introduction welcome help first run");
    if (S && S.state === "running") add("Stop the running investigation", "stop", () => $("cancelBtn").click(), "", "Commands", "cancel");
    if (S && S.state !== "running" && S.state !== "failed") for (const [fmt, label] of UI.EXPORTS) {
      add("Export " + label, "download", () => { const a = el("a", { href: `/api/scans/${S.id}/export?format=${fmt}`, download: "" }); document.body.append(a); a.click(); a.remove(); }, "", "Export", "download report " + fmt);
    }
    return list;
  }

  function dataResults(q) {
    const S = UI.S;
    const out = [];
    if (!S || q.length < 2) return out;
    const lq = q.toLowerCase();
    const push = (group, label, sub, icon, run) => out.push({ label, sub, icon, run, group });

    let nF = 0, shown = 0;
    for (const f of S.findings) {
      if (!UI.haystack(f).includes(lq)) continue;
      nF++;
      if (shown < 8) { shown++; push("Findings", f.source, f.module + " · " + UI.cat(f.category).label, UI.cat(f.category).icon, () => UI.showFinding(f)); }
    }
    if (nF > shown) push("Findings", `See all ${UI.n(nF)} matching findings`, "open the Findings tab with this filter", "list", () => UI.gotoFindings({ q }));

    let nE = 0;
    for (const e of S.entities.values()) {
      if (!e.value.toLowerCase().includes(lq)) continue;
      if (nE++ < 6) push("Entities", e.value, e.type + (e.strong ? " · strong lead" : " · weak lead"), UI.type(e.type).icon, () => UI.showEntity(e));
    }
    let nP = 0;
    for (const id of S.identities || []) {
      for (const k of ["names", "headlines", "employers", "locations", "education", "interests", "emails", "phones", "usernames", "websites"]) {
        for (const f of id[k] || []) if (nP < 6 && f.value.toLowerCase().includes(lq)) { nP++; push("People", f.value, id.label + " · " + k, "user", () => UI.selectTab("identity")); }
      }
    }
    const rep = S.report || {};
    ((rep.geo && rep.geo.points) || []).filter((p) => (p.label + " " + (p.place || "")).toLowerCase().includes(lq)).slice(0, 4)
      .forEach((p) => push("Locations", p.label + (p.place ? " → " + p.place : ""), p.kind, "pin", () => UI.selectTab("location")));
    (rep.timeline || []).filter((e) => (e.event + " " + e.source).toLowerCase().includes(lq)).slice(0, 4)
      .forEach((e) => push("Timeline", e.event, e.date + " · " + e.source, "clock", () => UI.selectTab("identity")));
    Object.entries(rep.notes || {}).filter(([, t]) => t.toLowerCase().includes(lq)).slice(0, 3)
      .forEach(([, t]) => push("Notes", UI.clip(t, 90), "analyst note", "file", () => {}));
    return out;
  }

  /** Running and saved cases, so the palette can open one by name. */
  async function loadCases() {
    const out = [];
    try {
      for (const sc of await UI.api("/api/scans")) {
        if (UI.S && UI.S.id === sc.id) continue;
        out.push({ label: UI.targetLabel(sc.target) || sc.id, meta: sc.state + " case", run: () => UI.openScan(sc.id) });
      }
    } catch (e) { /* the list is a convenience */ }
    try {
      for (const c of (await UI.api("/api/cases")).slice(0, 30)) {
        out.push({ label: c.title || "(no identifiers)", meta: "saved case " + UI.when(c.at), run: async () => {
          try { const r = await UI.api("/api/cases/" + c.id + "/open", { method: "POST" }); UI.openScan(r.id); } catch (e) { UI.toast(e.message, "error"); }
        } });
      }
    } catch (e) { /* ditto */ }
    caseList = out;
    return out.length;
  }
  function openPalette(initial) {
    closeOverlay();
    UI.closePopover();
    let results = [], active = 0;
    const input = el("input", { type: "text", class: "pal-input", role: "combobox", "aria-expanded": "true", "aria-controls": "palList", "aria-autocomplete": "list", placeholder: "Search this case, or type a command…", autocomplete: "off", spellcheck: "false", "aria-label": "Search or run a command" });
    const list = el("ul", { class: "pal-list", id: "palList", role: "listbox", "aria-label": "Results" });
    const empty = el("div", { class: "pal-empty", hidden: true, text: "Nothing matches." });
    const foot = el("div", { class: "pal-foot" }, el("span", {}, el("kbd", { text: "↑" }), el("kbd", { text: "↓" }), " move"), el("span", {}, el("kbd", { text: "Enter" }), " select"), el("span", {}, el("kbd", { text: "Esc" }), " close"), UI.S ? el("span", { class: "grow" }) : el("span", { class: "grow", text: "Open or start an investigation to search its data." }));
    const box = overlay("Command palette", el("div", { class: "pal" }, el("div", { class: "pal-bar" }, UI.icon("search"), input), list, empty, foot), { cls: "palette", id: "paletteOverlay" });
    box.querySelector(".modal-head").hidden = true;

    const render = () => {
      const q = input.value.trim();
      const lq = q.toLowerCase();
      const all = commands();
      let cmds;
      if (lq) {
        cmds = all.map((c) => ({ c, sc: fuzzy(c.hay, lq) })).filter((x) => x.sc >= 0).sort((a, b) => b.sc - a.sc).map((x) => x.c);
      } else {
        const rec = recents().map((l) => all.find((c) => c.label === l)).filter(Boolean).map((c) => Object.assign({}, c, { group: "Recent" }));
        cmds = [...rec, ...all.filter((c) => c.group !== "Sections" && c.group !== "Cases")];
      }
      results = [...(lq ? dataResults(q) : []), ...cmds];
      if (q && UI.S && !results.some((r) => r.group === "Findings")) results.push({ group: "Findings", label: `Filter the findings table for “${UI.clip(q, 40)}”`, sub: "", icon: "filter", run: () => UI.gotoFindings({ q }) });
      // one block per group, in the order each group first appears
      const order = [...new Set(results.map((r) => r.group))];
      results = order.flatMap((g) => results.filter((r) => r.group === g));
      active = Math.min(active, Math.max(0, results.length - 1));
      list.replaceChildren();
      let g = null;
      results.forEach((r, i) => {
        if (r.group !== g) { g = r.group; list.append(el("li", { class: "pal-group", role: "presentation", text: g })); }
        const li = el("li", { class: "pal-item" + (i === active ? " active" : ""), role: "option", id: "pal-" + i, "aria-selected": String(i === active) },
          UI.icon(r.icon || "tag"), el("span", { class: "pi-main" }, el("span", { class: "pi-t", text: r.label }), r.sub ? el("span", { class: "pi-s", text: r.sub }) : null), r.keys ? el("kbd", { text: r.keys }) : null);
        li.addEventListener("mousemove", () => { if (active !== i) { active = i; mark(); } });
        li.addEventListener("click", () => choose(i));
        list.append(li);
      });
      empty.hidden = results.length > 0;
      input.setAttribute("aria-activedescendant", results.length ? "pal-" + active : "");
    };
    const mark = () => {
      list.querySelectorAll(".pal-item").forEach((li) => { const on = li.id === "pal-" + active; li.classList.toggle("active", on); li.setAttribute("aria-selected", String(on)); if (on) li.scrollIntoView({ block: "nearest" }); });
      input.setAttribute("aria-activedescendant", "pal-" + active);
    };
    const choose = (i) => { const r = results[i]; if (!r) return; if (r.rec) remember(r.label); closeOverlay(); r.run(); };
    input.addEventListener("input", UI.debounce(() => { active = 0; render(); }, 90));
    input.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown") { active = Math.min(results.length - 1, active + 1); mark(); e.preventDefault(); }
      else if (e.key === "ArrowUp") { active = Math.max(0, active - 1); mark(); e.preventDefault(); }
      else if (e.key === "Enter") { choose(active); e.preventDefault(); }
      else if (e.key === "Tab") e.preventDefault(); // the palette is a single-field dialog
    });
    if (initial) input.value = initial;
    render();
    input.focus();
    loadCases().then((n) => { if (n && overlayEl && overlayEl.id === "paletteOverlay") render(); });
  }
  UI.openPalette = openPalette;

  // ---------------------------------------------------------- global keyboard
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && overlayEl) { closeOverlay(); e.preventDefault(); return; }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") { e.preventDefault(); overlayEl && overlayEl.id === "paletteOverlay" ? closeOverlay() : openPalette(); return; }
    if (e.altKey && !e.ctrlKey && !e.metaKey && (e.key === "ArrowLeft" || e.key === "ArrowRight") && !$("drawer").hidden && !overlayEl && UI.drawerStep) {
      e.preventDefault(); UI.drawerStep(e.key === "ArrowLeft" ? -1 : 1); return;
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (document.querySelector(".modal-bg")) return; // first-use notice is open
    const tag = (document.activeElement && document.activeElement.tagName) || "";
    if (/^(INPUT|TEXTAREA|SELECT)$/.test(tag) || (document.activeElement && document.activeElement.isContentEditable)) return;
    if (overlayEl) return;
    const k = e.key;
    if (k === "/") { e.preventDefault(); openPalette(); }
    else if (k === "?") { e.preventDefault(); showHelp(); }
    else if (k === "[") UI.showPanel(!UI.panelOpen());
    else if (k === "n") { e.preventDefault(); UI.showPanel(true); UI.panelTab("new"); const f = $("f_full_name"); if (f) f.focus(); }
    else if (k === "Home" && $("workspace")) { e.preventDefault(); UI.scrollTop(); }
    else if (k === "t") UI.toggleTheme();
    else if (k === "d") UI.toggleDensity();
    else if (k === "b" && UI.toggleNotify) { e.preventDefault(); UI.toggleNotify(); }
    else if (/^[1-9]$/.test(k) && UI.S && UI.GROUPS[Number(k) - 1]) UI.goGroup(UI.GROUPS[Number(k) - 1].id);
    else if ((k === "," || k === ".") && UI.S && UI.stepSection) { e.preventDefault(); UI.stepSection(k === "," ? -1 : 1); }
  });

  // ---------------------------------------------------------------- top bar
  $("paletteBtn").addEventListener("click", () => openPalette());
  $("casesBtn").addEventListener("click", () => UI.showCases());
  $("savedMore").addEventListener("click", () => UI.showCases());
  $("healthBtn").addEventListener("click", () => UI.showHealth());
  $("helpBtn").addEventListener("click", showHelp);
  $("themeBtn").addEventListener("click", UI.toggleTheme);
  $("densityBtn").addEventListener("click", UI.toggleDensity);
  $("scanPill").addEventListener("click", () => { if (UI.S) { UI.store.set("live", "open"); UI.paintRun(); $("workspace").scrollTop = 0; } });
  applyTheme(root.getAttribute("data-theme") || "dark");
  applyDensity(root.getAttribute("data-density") || "compact");

  // ------------------------------------------------------- first-use notice
  if (UI.store.get("consent_v1", "") !== "yes") {
    const bg = el("div", { class: "modal-bg", role: "dialog", "aria-modal": "true", "aria-labelledby": "consentTitle" });
    const cb = el("input", { type: "checkbox", id: "consentCb" });
    const go = UI.btn("I understand, continue", { cls: "primary" });
    go.disabled = true;
    cb.addEventListener("change", () => { go.disabled = !cb.checked; });
    go.addEventListener("click", () => { UI.store.set("consent_v1", "yes"); bg.remove(); document.dispatchEvent(new Event("argus:consent")); });
    bg.append(el("div", { class: "modal consent" },
      el("div", { class: "consent-hero", "aria-hidden": "true" },
        el("img", { class: "consent-eyes", src: "/img/hero-eyes.webp", alt: "" }),
        el("img", { class: "consent-emblem", src: "/img/argus-emblem.webp", alt: "" })),
      el("h2", { id: "consentTitle", text: "Before you start" }),
      el("p", { text: "SUDOSOC ARGUS gathers information that is already public. It is for lawful, authorised work such as security research, due diligence, journalism, and checking your own exposure." }),
      el("ul", {},
        el("li", { text: "Everything it shows is a lead. A name is not an identity: verify before you act on or share anything." }),
        el("li", { text: "It does not log in anywhere, solve CAPTCHAs, or look for home addresses. Do not use it to stalk, harass or profile private people." }),
        el("li", { text: "You are responsible for following the law and each site's terms where you operate." })),
      el("label", { class: "check consent-check", for: "consentCb" }, cb, el("span", { class: "t" }, el("b", { text: "I will use SUDOSOC ARGUS only for lawful, authorised purposes." }))),
      el("div", { class: "actions" }, go)));
    bg.addEventListener("keydown", (e) => {
      if (e.key !== "Tab") return;
      const f = [cb, go].filter((x) => !x.disabled);
      const i = f.indexOf(document.activeElement);
      e.preventDefault();
      f[(i + (e.shiftKey ? -1 : 1) + f.length) % f.length].focus();
    });
    document.body.append(bg);
    setTimeout(() => cb.focus(), 50);
  }
})();

// "Back to top": a floating button that appears once the page has been scrolled a good way down.
(function () {
  const { $, el } = UI;
  const ws = $("workspace");
  if (!ws) return;
  const reduce = () => (UI.reducedMotion ? UI.reducedMotion() : window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  UI.scrollTop = () => { const h = $("subhost"); [ws, h, document.scrollingElement].forEach((x) => x && x.scrollTo && x.scrollTo({ top: 0, behavior: reduce() ? "auto" : "smooth" })); ws.focus({ preventScroll: true }); };
  const b = UI.btn("Top", { icon: "chevron", cls: "to-top", title: "Back to the top (Home)" });
  b.hidden = true;
  b.addEventListener("click", UI.scrollTop);
  document.body.append(b);
  const sync = () => { b.hidden = !(ws.scrollTop > 700 || window.scrollY > 700); };
  ws.addEventListener("scroll", sync, { passive: true });
  window.addEventListener("scroll", sync, { passive: true });
})();
