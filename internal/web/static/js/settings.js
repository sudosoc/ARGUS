"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The Settings page: a full-screen panel with a list of sections and a search box that filters every
// setting. It opens from the top-bar button, the command palette and its own address (#settings or
// #settings/<section>, so a section can be linked).
//
// Browser preferences (prefs.js, theme.js) apply at once and say "Saved"; the scan defaults are the
// New investigation form's own remembered choices; keys for model providers and tools go to the
// server's settings API, which keeps them in an encrypted file and never sends a key back: this page
// only ever sees whether a key exists and its last four characters. Other files add sections with
// UI.settingsSection (Appearance in settings-appearance.js, About and updates in settings-about.js).
(function () {
  const { $, el } = UI;
  const T = (s) => (UI.tr ? UI.tr(s) : s);

  // ------------------------------------------------------------------ sections
  const SECTIONS = [];
  /** Registers a section: { id, label, icon, order, intro, keywords, build(host), onShow(host) }. */
  UI.settingsSection = function settingsSection(def) {
    SECTIONS.push(def);
    SECTIONS.sort((a, b) => a.order - b.order);
  };

  let page = null; // the open page
  const keyDirty = new Set(); // provider cards with unsaved typing

  /** One setting: its name (and a hint) on one side, the control on the other. keywords: extra English words the search matches. */
  UI.setRow = function setRow(label, control, opts = {}) {
    const id = opts.id || (control && control.id) || null;
    const lab = id && !opts.group ? el("label", { class: "set-name", for: id, text: label }) : el("span", { class: "set-name", id: opts.labelId || null, text: label });
    return el("div", { class: "set-row" + (opts.wide ? " wide" : ""), "data-search": [label, opts.hint || "", opts.keywords || ""].join(" ").toLowerCase() },
      el("div", { class: "set-label" }, lab, opts.hint ? el("p", { class: "hint", text: opts.hint }) : null),
      el("div", { class: "set-control" }, control));
  };
  /** A select with [value, label] options. */
  UI.setSelect = function setSelect(id, options, value, onChange, aria) {
    const s = el("select", { id, "aria-label": aria || null }, ...options.map(([v, l]) => el("option", { value: v, text: l, selected: String(v) === String(value) ? "" : null })));
    s.addEventListener("change", () => onChange(s.value));
    return s;
  };
  /** A checkbox with its words beside it. */
  UI.setCheck = function setCheck(id, label, checked, onChange) {
    const cb = el("input", { type: "checkbox", id, checked: checked ? "" : null });
    cb.addEventListener("change", () => onChange(cb.checked, cb));
    return el("label", { class: "check sm", for: id }, cb, el("span", { text: label }));
  };
  /** Says "Saved" for a moment in the page header (and to screen readers). */
  UI.settingsSaved = function settingsSaved(msg) {
    if (!page) return;
    const s = page.status;
    s.replaceChildren(UI.icon("check"), el("span", { text: msg || "Saved" }));
    s.classList.add("on");
    clearTimeout(s._t);
    s._t = setTimeout(() => s.classList.remove("on"), 1800);
  };
  const noStore = () => UI.toast("This browser did not let the page store the setting (private window or storage turned off).", "error");

  // --------------------------------------------------------------- the page
  const confirmLeave = () => !keyDirty.size || window.confirm(T("You have unsaved changes in Settings. Leave without saving?"));
  window.addEventListener("beforeunload", (e) => { if (keyDirty.size && page) { e.preventDefault(); e.returnValue = ""; } });

  const hashFor = (id) => "#settings" + (id ? "/" + id : "");
  function setHash(id, push) {
    const h = hashFor(id);
    if (location.hash === h) return;
    try {
      if (push) history.pushState({ argusSettings: 1 }, "", h);
      else history.replaceState({ argusSettings: 1 }, "", h);
    } catch (e) { /* sandboxed frame */ }
  }
  const known = (id) => SECTIONS.some((s) => s.id === id);

  UI.showSettings = function showSettings(sectionId) {
    if (UI.closePopover) UI.closePopover();
    if (UI.closeOverlay) UI.closeOverlay();
    const want = known(sectionId) ? sectionId : null;
    if (page) { select(want || page.current, true); return; }
    const opener = document.activeElement;
    const search = el("input", { type: "search", id: "setSearch", class: "set-search", placeholder: "Search settings…", "aria-label": "Search settings", autocomplete: "off", spellcheck: "false", "aria-controls": "setContent" });
    const status = el("span", { class: "set-saved", role: "status", "aria-live": "polite" });
    const close = UI.btn("", { icon: "x", cls: "icon-btn", title: "Close settings (Esc)" });
    const nav = el("ul", { class: "set-nav-list" });
    const content = el("div", { class: "set-content", id: "setContent" });
    const none = el("p", { class: "empty-line set-none", hidden: "", text: "No setting matches this search." });
    const scroll = el("div", { class: "set-scroll" }, none, content);
    const root = el("div", { class: "settings-page", id: "settingsPage", role: "dialog", "aria-modal": "true", "aria-labelledby": "setTitle" },
      el("header", { class: "set-head" },
        el("h1", { id: "setTitle", class: "set-title" }, UI.icon("sliders"), el("span", { text: "Settings" })),
        el("div", { class: "set-searchbox" }, UI.icon("search"), search),
        status, close),
      el("div", { class: "set-body" },
        el("nav", { class: "set-nav", "aria-label": "Settings sections" }, nav),
        scroll));
    page = { root, nav, content, search, status, opener, none, scroll, current: null, sections: new Map() };
    document.body.append(root);
    document.documentElement.classList.add("settings-open");

    for (const s of SECTIONS) {
      const b = el("button", { type: "button", class: "set-nav-btn", "data-sec": s.id }, UI.icon(s.icon || "sliders"), el("span", { class: "set-nav-t", text: s.label }), el("span", { class: "set-nav-n num", hidden: "" }));
      b.addEventListener("click", () => select(s.id, true));
      nav.append(el("li", {}, b));
      const host = el("section", { class: "set-sec", id: "set-" + s.id, "aria-labelledby": "set-h-" + s.id, hidden: "" },
        el("h2", { class: "set-h", id: "set-h-" + s.id, tabindex: "-1" }, UI.icon(s.icon || "sliders"), el("span", { text: s.label })),
        s.intro ? el("p", { class: "hint set-intro", text: s.intro }) : null);
      content.append(host);
      page.sections.set(s.id, host);
      try { s.build(host); } catch (e) { console.error(e); host.append(el("p", { class: "hint bad", text: "This section could not be drawn: " + e.message })); }
    }
    nav.addEventListener("keydown", (e) => {
      const bs = [...nav.querySelectorAll("li:not([hidden]) .set-nav-btn")];
      const i = bs.indexOf(document.activeElement);
      if (i < 0) return;
      let j = -1;
      if (e.key === "ArrowDown" || e.key === "ArrowRight") j = Math.min(bs.length - 1, i + 1);
      else if (e.key === "ArrowUp" || e.key === "ArrowLeft") j = Math.max(0, i - 1);
      else if (e.key === "Home") j = 0;
      else if (e.key === "End") j = bs.length - 1;
      if (j >= 0) { e.preventDefault(); bs[j].focus(); }
    });
    search.addEventListener("input", UI.debounce(filter, 80));
    search.addEventListener("keydown", (e) => {
      if (e.key !== "Enter") return;
      e.preventDefault();
      const first = content.querySelector(".set-sec:not([hidden]) :is(.set-row, .set-block):not([hidden]) :is(input, select, button, textarea)");
      if (first) first.focus();
    });
    close.addEventListener("click", () => UI.closeSettings());
    root.addEventListener("keydown", (e) => {
      if (e.key === "Escape") {
        if (e.defaultPrevented) return;
        e.preventDefault();
        if (search.value && document.activeElement === search) { search.value = ""; filter(); }
        else UI.closeSettings();
      } else if (e.key === "Tab") UI.trapTab(e, root);
      else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "f") { e.preventDefault(); search.focus(); search.select(); }
      // The page is modal: the application's single-key shortcuts must not act behind it.
      e.stopPropagation();
    });
    const last = UI.store.get("settings_sec", "");
    select(want || (known(last) ? last : SECTIONS[0].id), false);
    setHash(page.current, true);
    search.focus();
  };

  function select(id, fromUser) {
    if (!page) return;
    page.current = id;
    UI.store.set("settings_sec", id);
    page.nav.querySelectorAll(".set-nav-btn").forEach((b) => { const on = b.dataset.sec === id; b.classList.toggle("on", on); if (on) b.setAttribute("aria-current", "page"); else b.removeAttribute("aria-current"); });
    if (page.search.value.trim()) { page.search.value = ""; filter(); }
    for (const [sid, host] of page.sections) host.hidden = sid !== id;
    const def = SECTIONS.find((s) => s.id === id);
    if (def && def.onShow) def.onShow(page.sections.get(id));
    page.scroll.scrollTop = 0;
    if (fromUser) setHash(id, false);
  }

  /** Search: rows of every section are filtered; sections without a match are hidden and the list shows how many matched. */
  function filter() {
    if (!page) return;
    const q = page.search.value.trim().toLowerCase();
    let total = 0;
    for (const [sid, host] of page.sections) {
      const btn = page.nav.querySelector('[data-sec="' + sid + '"]');
      const n = btn.querySelector(".set-nav-n");
      const rows = host.querySelectorAll(".set-row, .set-block");
      if (!q) {
        host.hidden = sid !== page.current;
        rows.forEach((r) => { r.hidden = false; });
        btn.parentNode.hidden = false; n.hidden = true;
        continue;
      }
      const words = q.split(/\s+/);
      const title = host.querySelector(".set-h").textContent.toLowerCase();
      let hits = 0;
      rows.forEach((r) => {
        const hay = title + " " + r.textContent.toLowerCase() + " " + (r.dataset.search || "");
        const ok = words.every((w) => hay.includes(w));
        r.hidden = !ok;
        if (ok) hits++;
      });
      host.hidden = hits === 0;
      btn.parentNode.hidden = hits === 0;
      n.hidden = hits === 0;
      n.textContent = String(hits);
      total += hits;
    }
    page.none.hidden = !q || total > 0;
  }

  UI.closeSettings = function closeSettings(fromHistory) {
    if (!page) return true;
    if (!confirmLeave()) { if (fromHistory) setHash(page.current, true); return false; }
    keyDirty.clear();
    const { root, opener } = page;
    page = null;
    root.remove();
    document.documentElement.classList.remove("settings-open");
    document.dispatchEvent(new Event("argus:settings-closed"));
    if (!fromHistory && /^#settings(\/|$)/.test(location.hash)) {
      if (history.state && history.state.argusSettings && history.length > 1) history.back();
      else try { history.replaceState(null, "", location.pathname + location.search); } catch (e) { /* ignore */ }
    }
    if (opener && document.contains(opener) && opener !== document.body) opener.focus({ preventScroll: true });
    else if ($("workspace")) $("workspace").focus({ preventScroll: true });
    return true;
  };
  UI.settingsOpen = () => !!page;

  // The address opens and closes the page: a link to #settings/<section>, the browser's back and forward buttons.
  function fromAddress() {
    const m = /^#settings(?:\/([a-z-]+))?$/.exec(location.hash || "");
    if (m) { if (!page) UI.showSettings(m[1]); else if (m[1] && m[1] !== page.current && known(m[1])) select(m[1], false); }
    else if (page) UI.closeSettings(true);
  }
  window.addEventListener("popstate", fromAddress);
  window.addEventListener("hashchange", fromAddress);

  // Extra commands for the palette (shell.js asks for them).
  UI.settingsCommands = function settingsCommands(add) {
    for (const s of SECTIONS) add(T("Settings") + ": " + T(s.label), s.icon || "sliders", () => UI.showSettings(s.id), "", "Commands", "settings preferences " + s.label + " " + (s.keywords || ""));
  };

  // ==================================================================== General
  const P = () => UI.prefs;
  const savePref = (k, v) => { if (P().set(k, v)) UI.settingsSaved(); else noStore(); };
  UI.settingsSection({ id: "general", label: "General", icon: "sliders", order: 10, keywords: "language start dates time clock export rows motion tour",
    intro: "These choices are kept in this browser and apply at once.",
    build(host) {
      const p = P().all();
      const lang = el("select", { id: "pf_lang", translate: "no" },
        el("option", { value: "en", text: "English", selected: UI.lang === "en" ? "" : null }), el("option", { value: "ar", text: "العربية", selected: UI.lang === "ar" ? "" : null }));
      lang.addEventListener("change", () => { if (confirmLeave()) { keyDirty.clear(); UI.setLang(lang.value); } else lang.value = UI.lang; });
      host.append(UI.setRow("Interface language", lang, { hint: "Changing it reloads the page. Arabic switches the layout to right-to-left. Reports and exported files stay in English.", keywords: "arabic english rtl" }));

      host.append(UI.setRow("On start, open", UI.setSelect("pf_start", [["last", "The case that was open last time"], ["new", "A new investigation (the form)"], ["cases", "The saved cases"]], p.start, (v) => savePref("start", v)),
        { hint: "What the page shows when you open ARGUS. A link to a case or to a section always wins. A case kept only in memory is gone after the server restarts.", keywords: "startup launch home" }));

      host.append(UI.setRow("Ask before closing", UI.setCheck("pf_confirm", "Ask before closing or reloading the page while an investigation runs", p.confirmClose, (v) => savePref("confirmClose", v)),
        { group: true, hint: "The server keeps running an investigation when the page is closed; this only stops an accidental close.", keywords: "leave tab warning running" }));

      const example = el("span", { class: "hint set-example" });
      const showExample = () => { example.textContent = T("Example:") + " " + UI.when(new Date(Date.now() - 3 * 3600 * 1000).toISOString()); };
      const style = UI.setSelect("pf_time", [["absolute", "Date and time"], ["relative", "How long ago (3 hours ago)"]], P().get("timeStyle"), (v) => { savePref("timeStyle", v); showExample(); });
      const clock = UI.setSelect("pf_clock", [["auto", "As the browser does"], ["24", "24-hour"], ["12", "12-hour (AM/PM)"]], P().get("clock"), (v) => { savePref("clock", v); showExample(); }, "Clock");
      showExample();
      host.append(UI.setRow("Dates and times", el("div", { class: "set-inline" }, style, clock, example), { id: "pf_time", hint: "Used for saved cases and other dates shown with a time. Evidence tables keep exact UTC times.", keywords: "date time clock 12 24 relative ago format" }));

      host.append(UI.setRow("Rows per page", UI.setSelect("pf_rows", [["auto", "Automatic (tables 100, finding lists 50)"], ["50", "50"], ["100", "100"], ["200", "200"], ["500", "500"]], p.rowsPerPage, (v) => savePref("rowsPerPage", v)),
        { hint: "How many rows a table or a list of findings shows before \"Show more\". Applies to the next table drawn.", keywords: "pagination page size results" }));

      const exp = el("div", { class: "set-checks", role: "group", "aria-labelledby": "pf_exp_l" });
      const chosen = new Set(p.exportFirst);
      const fmts = [...(UI.EXPORTS || [])].sort((a, b) => a[1].localeCompare(b[1]));
      for (const [fmt, label] of fmts) {
        exp.append(UI.setCheck("pf_exp_" + fmt, label, chosen.has(fmt), (on) => {
          const cur = P().get("exportFirst").filter((x) => x !== fmt);
          if (on) cur.push(fmt);
          savePref("exportFirst", cur);
        }));
      }
      host.append(UI.setRow("Export formats listed first", exp, { group: true, labelId: "pf_exp_l", wide: true, hint: "The formats you tick come first in the Export menu, in the order you tick them.", keywords: "export download report format json csv pdf" }));

      host.append(UI.setRow("Reduce motion", UI.setSelect("pf_motion", [["system", "Follow the operating system"], ["reduce", "Always reduce motion"]], p.motion, (v) => savePref("motion", v)),
        { hint: "Reduced motion turns off animations and smooth scrolling.", keywords: "animation accessibility" }));

      const tour = UI.btn("Show the tour again", { icon: "eye", cls: "sm" });
      tour.addEventListener("click", () => { if (UI.closeSettings()) setTimeout(() => UI.startTour && UI.startTour(), 60); });
      host.append(UI.setRow("First-run tour", tour, { hint: "A few short steps that point at the main parts of the screen.", keywords: "tour guide introduction help" }));
    } });

  // ====================================================================== Scans
  // The defaults of the New investigation form are the form's own remembered choices: these controls change the form's
  // fields and the form stores them as it always has (it also remembers what is changed in it directly).
  UI.settingsSection({ id: "scans", label: "Scan defaults", icon: "search", order: 20, keywords: "scan form defaults collectors question goal sites tier aggressive verify pivot discovery",
    intro: "What the New investigation form starts with. The form also remembers the choices made in it, so a change there shows here too.",
    build(host) {
      const form = $("form");
      const goal = $("goalSel"), tier = form && form.elements["site_tier"];
      if (!form || !goal || !tier) { host.append(el("p", { class: "hint", text: "The form is not ready yet (the server has not answered), so its defaults cannot be changed right now." })); return; }
      const push = (input) => { input.dispatchEvent(new Event("change", { bubbles: true })); UI.settingsSaved(); };
      const mirrorSelect = (id, src, label, hint, keywords) => {
        const s = el("select", { id }, ...[...src.options].map((o) => el("option", { value: o.value, text: o.textContent, selected: o.value === src.value ? "" : null })));
        s.addEventListener("change", () => { src.value = s.value; push(src); });
        host.append(UI.setRow(label, s, { hint, keywords }));
      };
      mirrorSelect("sd_goal", goal, "Question", "What the plan step proposes to collect for.", "goal identify verify exposure infrastructure");
      mirrorSelect("sd_tier", tier, "Username sites", "How many username sites the account search checks.", "strength level tier quick core extended wide all");
      const labelOf = (src, fallback) => { const lab = src.closest("label"); const b = lab && lab.querySelector(".t b"); return b ? b.textContent : fallback; };
      const opts = el("div", { class: "set-checks", role: "group", "aria-labelledby": "sd_opts_l" });
      for (const n of ["aggressive", "verify", "derive", "discover", "no_pivot", "browser", "follow_posts"]) {
        const src = form.elements[n];
        if (!src) continue;
        opts.append(UI.setCheck("sd_" + n, labelOf(src, n), src.checked, (on) => { src.checked = on; push(src); }));
      }
      host.append(UI.setRow("Options", opts, { group: true, labelId: "sd_opts_l", wide: true, hint: "The switches under Advanced in the form.", keywords: "aggressive verify derive discovery pivot browser linkedin" }));

      const mods = [...form.querySelectorAll('input[name="mod"]')];
      if (mods.length) {
        const list = el("div", { class: "set-checks cols", role: "group", "aria-labelledby": "sd_mods_l" });
        const boxes = [];
        for (const src of mods) {
          const row = UI.setCheck("sd_m_" + src.value, labelOf(src, src.value), src.checked, (on) => { src.checked = on; push(src); });
          boxes.push([row.querySelector("input"), src]);
          list.append(row);
        }
        const optional = new Set(((UI.info && UI.info.modules) || []).filter((m) => m.optional).map((m) => m.name));
        const setAll = (pick) => { for (const [cb, src] of boxes) { cb.checked = pick(src); src.checked = cb.checked; } push(mods[0]); };
        const tools = el("div", { class: "btn-group" },
          UI.btn("All except opt-in", { cls: "xs", on: () => setAll((src) => !optional.has(src.value)) }),
          UI.btn("All", { cls: "xs", on: () => setAll(() => true) }));
        host.append(UI.setRow("Collectors ticked", el("div", { class: "set-stack" }, tools, list), { group: true, labelId: "sd_mods_l", wide: true,
          hint: "Opt-in collectors copy content and run only when ticked. The plan step still shows exactly what will run before anything is sent.", keywords: "modules collectors opt-in" }));
      }
      host.append(el("p", { class: "hint", text: "Workers, time-outs and proxies are command-line options (-workers, -timeout, -proxy); the form does not set them." }));
    } });

  // ============================================================= Notifications
  UI.settingsSection({ id: "notifications", label: "Notifications", icon: "bell", order: 40, keywords: "notify alerts sound desktop toast",
    intro: "How the notification centre tells you about finished runs, errors, new leads and updates. Kept in this browser.",
    build(host) {
      const n = UI.notifyPrefs();
      const save = (patch) => { if (UI.setNotifyPrefs(patch)) UI.settingsSaved(); else noStore(); };
      host.append(UI.setRow("Notifications", UI.setCheck("nt_on", "Show notifications", n.enabled, (v) => save({ enabled: v })), { group: true, keywords: "enable disable bell badge",
        hint: "Off: nothing pops up, sounds or reaches the desktop, and the bell shows no count. Everything is still listed when you open the bell (b)." }));
      host.append(UI.setRow("Sound", UI.setCheck("nt_sound", "Play a short sound", n.sound, (v) => save({ sound: v })), { group: true, keywords: "audio beep" }));
      const browserNote = el("p", { class: "hint", role: "status" });
      const desk = UI.setCheck("nt_browser", "Also show them as desktop notifications", n.browser, async (v, cb) => {
        if (!v) { save({ browser: false }); browserNote.textContent = ""; return; }
        if (!("Notification" in window)) { cb.checked = false; browserNote.textContent = T("This browser does not support desktop notifications."); return; }
        let perm = Notification.permission;
        if (perm === "default") { try { perm = await Notification.requestPermission(); } catch (e) { perm = "denied"; } }
        if (perm === "granted") { save({ browser: true }); browserNote.textContent = ""; }
        else { cb.checked = false; save({ browser: false }); browserNote.textContent = T("The browser did not allow notifications. Allow them for this address in the browser's site settings, then try again."); }
      });
      host.append(UI.setRow("Desktop notifications", el("div", { class: "set-stack" }, desk, browserNote), { group: true, hint: "The browser asks for permission the first time you switch this on.", keywords: "browser system permission" }));
      const kinds = el("div", { class: "set-checks", role: "group", "aria-labelledby": "nt_kinds_l" });
      for (const [k, label] of [["runs", "Investigations that finish or stop"], ["errors", "Errors"], ["leads", "New leads to approve"], ["updates", "Updates of ARGUS"], ["system", "Connection and server messages"]]) {
        kinds.append(UI.setCheck("nt_k_" + k, label, n.toastFor[k], (v) => save({ toastFor: { [k]: v } })));
      }
      host.append(UI.setRow("Pop up a message for", kinds, { group: true, labelId: "nt_kinds_l", wide: true, hint: "Everything is still listed in the notification centre; this only decides what also pops up.", keywords: "toast popup runs errors leads updates system" }));
      host.append(UI.setRow("Keep notifications for", UI.setSelect("nt_keep", UI.NOTIFY_KEEP_DAYS.map((d) => [String(d), d === 1 ? "1 day" : d + " days"]), String(n.keepDays), (v) => save({ keepDays: Number(v) })),
        { hint: "Older ones are removed, except pinned ones. At most 500 are kept.", keywords: "history days retention" }));
    } });

  // ============================================================ Privacy and data
  UI.settingsSection({ id: "privacy", label: "Privacy and data", icon: "shield", order: 50, keywords: "privacy data storage paths folders clear reset delete",
    intro: "Everything ARGUS keeps stays on this machine. Nothing on this page sends anything anywhere.",
    build(host) {
      const where = el("div", { class: "set-paths" }, el("p", { class: "hint", text: "Loading…" }));
      host.append(el("div", { class: "set-block", "data-search": "where data lives folders paths cases reports settings keys history cache" }, el("h3", { class: "set-h3", text: "Where your data lives" }), where));
      UI.api("/api/about").then((a) => {
        const rows = a.paths || [];
        if (!rows.length) { where.replaceChildren(el("p", { class: "hint", text: "The server reported no folders." })); return; }
        where.replaceChildren(...rows.map((p) => el("div", { class: "set-path" },
          el("span", { class: "set-path-l", text: p.label }),
          el("span", { class: "set-path-v" },
            p.path ? el("code", { translate: "no", text: p.path }) : el("span", { class: "hint", text: "not used" }),
            p.path ? UI.copyBtn(p.path, "path") : null),
          p.note ? el("span", { class: "hint set-path-n", text: p.note }) : null)));
      }).catch((e) => where.replaceChildren(el("p", { class: "hint bad", text: "Could not ask the server: " + e.message })));

      const clear = UI.btn("Clear browser preferences", { cls: "sm danger", icon: "trash" });
      clear.addEventListener("click", () => {
        if (!window.confirm(T("Clear everything ARGUS stored in this browser (theme and saved themes, language, layout, remembered form choices, table sorting, recent commands, notifications)? The page reloads. Cases, reports and keys on the server are not touched."))) return;
        UI.clearBrowserData();
        location.reload();
      });
      host.append(UI.setRow("Browser preferences", clear, { hint: "Removes what ARGUS keeps in this browser's storage. The first-use notice stays acknowledged.", keywords: "local storage cookies clear forget" }));

      const reset = UI.btn("Reset all settings to defaults", { cls: "sm danger", icon: "alert" });
      reset.addEventListener("click", () => {
        if (!window.confirm(T("Reset every setting on this page to its default (general, scan defaults, appearance, notifications)? Your language, your saved themes and the keys stored on the server are kept. The page reloads."))) return;
        UI.resetAllSettings();
        location.reload();
      });
      host.append(UI.setRow("Reset", reset, { hint: "Keys for model providers and tools are kept; remove a key in its own section.", keywords: "defaults factory restore" }));
    } });

  /** Removes the front end's own storage (localStorage and sessionStorage), except the acknowledged first-use notice. */
  UI.clearBrowserData = function clearBrowserData() {
    for (const name of ["localStorage", "sessionStorage"]) {
      try {
        const st = window[name];
        const keys = [];
        for (let i = 0; i < st.length; i++) { const k = st.key(i); if (k && k.startsWith("argus_") && k !== "argus_consent_v1") keys.push(k); }
        keys.forEach((k) => st.removeItem(k));
      } catch (e) { /* storage unavailable */ }
    }
  };
  /** Puts every setting on this page back to its default; the language, saved themes and server-side keys stay. */
  UI.resetAllSettings = function resetAllSettings() {
    UI.prefs.reset();
    UI.resetNotifyPrefs();
    for (const k of ["theme", "density", "opts", "goal", "preset", "settings_sec"]) { try { localStorage.removeItem("argus_" + k); } catch (e) { /* ignore */ } }
    if (UI.resetThemeSlots) UI.resetThemeSlots();
  };

  // ================================================= Model providers and tool keys
  // What a key (or provider) switches on, in plain words. The key is always optional and off until saved and enabled.
  const UNLOCKS = {
    anthropic: "Unlocks model-assisted features, only when one is turned on.", openai: "Unlocks model-assisted features, only when one is turned on.", gemini: "Unlocks model-assisted features, only when one is turned on.",
    local: "Runs model-assisted features on a server on your own machine; nothing leaves it.",
    shodan: "Unlocks open ports and services for the IP address you typed (Exposure).", censys: "Unlocks hosts and certificates seen for the IP address you typed (Exposure).",
    securitytrails: "Unlocks DNS history and sub-domains for the domain you typed.", virustotal: "Unlocks the reputation of the domain or IP you typed.",
    hunter: "Unlocks e-mail addresses published for the domain you typed.", hibp: "Unlocks which known breaches list the e-mail address you typed.",
    greynoise: "Unlocks whether the IP you typed is internet background noise or a targeted scanner.", companieshouse: "Unlocks UK company records and officers for the name you typed.",
    opencorporates: "Unlocks company registrations for the name you typed.", google: "Unlocks Google-backed look-ups used by The 3rd Eye.",
  };
  const LLM_LABELS = { anthropic: "Claude (Anthropic)", openai: "OpenAI", gemini: "Google Gemini", local: "Local model" };
  const KEY_HINT = "Keys are stored in an encrypted file in your config directory and are never shown again after saving; environment variables are read too. A tool that needs a key is skipped when its provider is off or has no key.";
  const keyHosts = { llm: null, tool: null };

  function loadKeys() {
    UI.api("/api/settings").then(drawKeys).catch((e) => {
      for (const h of Object.values(keyHosts)) if (h) h.replaceChildren(UI.emptyState ? UI.emptyState("alert", "Could not load the settings", e.message) : el("p", { class: "hint bad", text: e.message }));
    });
  }
  function drawKeys(data) {
    const { llm, tool } = keyHosts;
    if (llm && document.contains(llm)) drawModels(llm, data);
    if (tool && document.contains(tool)) tool.replaceChildren(...data.providers.filter((p) => p.kind !== "llm").map((p) => card(p, drawKeys)));
  }
  function drawModels(host, data) {
    const llm = data.providers.filter((p) => p.kind === "llm");
    const prov = el("select", { "aria-label": "Model provider" }, ...llm.map((p) => el("option", { value: p.id, text: LLM_LABELS[p.id] || p.label, selected: p.id === (data.llm.provider || "anthropic") ? "" : null })));
    const model = el("input", { type: "text", class: "input", placeholder: "exact model name", value: data.llm.model || "", "aria-label": "Exact model name", autocomplete: "off", spellcheck: "false" });
    const defaultFor = () => (llm.find((p) => p.id === prov.value) || {}).default_model || "";
    prov.addEventListener("change", () => { model.placeholder = defaultFor() || "exact model name"; });
    model.placeholder = defaultFor() || "exact model name";
    const saveSel = UI.btn("Use this model", { cls: "sm", icon: "check" });
    saveSel.addEventListener("click", async () => {
      try { drawKeys(await UI.api("/api/settings/llm", { method: "PUT", body: JSON.stringify({ provider: prov.value, model: model.value.trim() || defaultFor() }) })); UI.toast("Model saved"); UI.settingsSaved(); } catch (e) { UI.toast(e.message); }
    });
    host.replaceChildren(
      el("section", { class: "panel set-block", "data-search": "model provider choose exact name" }, el("h3", { class: "ph" }, UI.icon("tool"), "Model"),
        el("div", { class: "sel-row" }, prov, model, saveSel),
        el("p", { class: "hint", text: "Pick the provider, then type the exact model name (for example the one shown in the provider's console). ARGUS stores your choice and tests it below; it sends nothing to a model unless a feature that uses one is turned on." })),
      ...llm.map((p) => card(p, drawKeys)));
  }

  function card(p, rerender) {
    const key = el("input", { type: "password", class: "input", placeholder: p.has_key ? p.key_hint + (p.key_source === "env" ? "  (from environment)" : "  (saved)") : p.needs_key ? "paste the API key" : "no key needed", autocomplete: "new-password", spellcheck: "false", "aria-label": p.label + " API key", disabled: p.needs_key ? null : "" });
    const eye = UI.btn("Show", { cls: "sm", icon: "eye", title: "Show or hide the key you are typing" });
    eye.setAttribute("aria-pressed", "false");
    if (!p.needs_key) eye.hidden = true;
    eye.addEventListener("click", () => {
      const show = key.type === "password";
      key.type = show ? "text" : "password";
      eye.lastChild.textContent = show ? "Hide" : "Show";
      eye.setAttribute("aria-pressed", String(show));
    });
    const on = el("input", { type: "checkbox", checked: p.enabled ? "" : null, id: "en_" + p.id });
    const model = p.kind === "llm" ? el("input", { type: "text", class: "input", value: p.model || "", placeholder: p.default_model || "model name", "aria-label": p.label + " model" }) : null;
    const base = p.id === "local" ? el("input", { type: "text", class: "input", value: p.base_url || "", placeholder: p.default_base, "aria-label": "Local server address" }) : null;
    const status = el("span", { class: "hint", role: "status" });
    const dirtyTag = el("span", { class: "tag warn-tag", hidden: "", text: "Unsaved changes" });
    let section = null;
    const markDirty = () => {
      const d = key.value.trim() !== "" || on.checked !== !!p.enabled || (model && model.value.trim() !== (p.model || "")) || (base && base.value.trim() !== (p.base_url || ""));
      d ? keyDirty.add(p.id) : keyDirty.delete(p.id);
      dirtyTag.hidden = !d;
    };
    for (const i of [key, on, model, base]) if (i) { i.addEventListener("input", markDirty); i.addEventListener("change", markDirty); }
    const after = (d) => { keyDirty.delete(p.id); const np = d.providers.find((x) => x.id === p.id); if (!np || !section) return rerender(d); const ns = card(np, rerender); section.replaceWith(ns); };

    const payload = (withKey) => {
      const o = { enabled: on.checked };
      if (withKey && key.value.trim()) o.key = key.value.trim();
      if (model) o.model = model.value.trim();
      if (base) o.base_url = base.value.trim();
      return o;
    };
    const save = UI.btn("Save", { cls: "sm", icon: "check" });
    save.addEventListener("click", async () => {
      try { after(await UI.api("/api/settings/" + p.id, { method: "PUT", body: JSON.stringify(payload(true)) })); UI.toast(p.label + " saved"); UI.settingsSaved(); } catch (e) { status.className = "hint bad"; status.textContent = "Not saved: " + e.message; }
    });
    const test = UI.btn("Test connection", { cls: "sm", icon: "pulse" });
    const result = (ok, msg) => { status.className = ok ? "hint ok" : "hint bad"; status.replaceChildren(UI.icon(ok ? "check" : "alert"), el("span", { text: msg })); };
    test.addEventListener("click", async () => {
      if (p.needs_key && !p.has_key && !key.value.trim()) { result(false, "Paste a key first: there is none saved to test."); key.focus(); return; }
      test.disabled = true; status.className = "hint"; status.replaceChildren(el("span", { text: "Testing…" }));
      try {
        const r = await UI.api("/api/settings/" + p.id + "/test", { method: "POST", body: JSON.stringify(payload(true)) });
        result(!!r.ok, (key.value.trim() ? "With the key you typed: " : "With the saved key: ") + r.message);
      } catch (e) { result(false, "Could not run the test: " + e.message); }
      test.disabled = false;
    });
    const clear = p.has_key && p.key_source === "stored" ? UI.btn("Remove key", { cls: "sm", icon: "trash" }) : null;
    if (clear) clear.addEventListener("click", async () => { if (!window.confirm(T("Remove the saved " + p.label + " key?"))) return; try { after(await UI.api("/api/settings/" + p.id, { method: "PUT", body: JSON.stringify({ key: "", enabled: false }) })); UI.toast("Key removed"); } catch (e) { result(false, e.message); } });

    section = el("section", { class: "panel set-block", "data-search": [p.id, p.label, p.env_var || "", "api key"].join(" ").toLowerCase() },
      el("h3", { class: "ph" }, UI.icon("key"), p.label, p.has_key ? el("span", { class: "tag" }, UI.icon("check"), "key set") : el("span", { class: "tag" }, "no key"), p.kind === "tool" ? el("span", { class: "tag" }, "for tools") : null, dirtyTag),
      UNLOCKS[p.id] ? el("p", { class: "hint unlocks" }, el("b", { text: "What it unlocks: " }), UNLOCKS[p.id]) : null,
      el("div", { class: "sel-row" }, key, eye, el("label", { class: "check sm", for: "en_" + p.id }, on, el("span", { text: "Enabled" }))),
      model || base ? el("div", { class: "sel-row" }, base, model) : null,
      el("div", { class: "rep-actions" }, save, test, clear, status),
      p.help ? el("p", { class: "hint", text: p.help + (p.env_var ? " · environment variable: " + p.env_var : "") }) : null);
    return section;
  }

  UI.settingsSection({ id: "models", label: "Model providers", icon: "tool", order: 60, keywords: "model llm provider openai gemini local ollama api key",
    intro: KEY_HINT,
    build(host) { keyHosts.llm = el("div", { class: "set-keys" }, el("p", { class: "hint", text: "Loading…" })); host.append(keyHosts.llm); } });
  UI.settingsSection({ id: "tools", label: "Tool keys", icon: "key", order: 70, keywords: "api key shodan censys securitytrails virustotal hunter hibp greynoise companies house opencorporates google",
    intro: KEY_HINT,
    build(host) { keyHosts.tool = el("div", { class: "set-keys" }, el("p", { class: "hint", text: "Loading…" })); host.append(keyHosts.tool); loadKeys(); } });

  document.addEventListener("DOMContentLoaded", () => {
    const b = document.getElementById("settingsBtn");
    if (b) b.addEventListener("click", () => UI.showSettings());
    // A link to #settings opens the page once everything is loaded (sections from later files included).
    if (/^#settings(\/|$)/.test(location.hash || "")) setTimeout(fromAddress, 0);
  });
})();
