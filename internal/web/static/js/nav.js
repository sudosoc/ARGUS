"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Two-level navigation. The top bar holds the main views (Identity, Footprint,
// Infrastructure…); each view has a left rail of sections with counts. A section
// is either one of the original full-page views (`legacy`) or a page built from
// the derived model by a render function. Sections with nothing to show are
// tucked under "Not available yet" instead of cluttering the rail, and say what
// would fill them when opened.
(function () {
  const { $, el } = UI;
  const TABS = []; // the original views (identity, accounts, evidence…): the material the pages are built from
  let PAGES = null; // the pages, built on first use from TABS

  /**
   * Register a main view.
   * sections: [{ id, label, icon, group?, legacy?, render(page, M)?, count?(M) -> number, always?: true }]
   * count() === 0 marks a section as empty (listed under "Not available yet") unless `always`.
   */
  UI.defineTab = function defineTab(def) {
    const i = TABS.findIndex((t) => t.id === def.id);
    if (i >= 0) TABS[i] = def; else TABS.push(def);
    PAGES = null;
  };
  // Eight pages, two levels: the top bar holds the pages; each page has one left rail whose headings are the original views
  // (Identity, Accounts, Posts…). `parts` lists the views a page is made of, in order; `only`/`skip` pick sections of a view,
  // so one view (Insights) can lend its sections to the pages where a person looks for them.
  // Old calls such as UI.go("accounts", "list") still work: they are translated to the page and section that now hold them.
  const sumCount = (...ids) => (M) => ids.reduce((n, id) => { const t = TABS.find((x) => x.id === id); return n + (t && t.count ? (t.count(M) || 0) : 0); }, 0);
  const PAGE_DEFS = [
    { id: "pg-summary", label: "Summary", icon: "layers", parts: [{ tab: "summary" }, { tab: "overview", label: "Counts" }, { tab: "insights", only: ["brief", "actions"], label: "Next steps" }] },
    { id: "pg-person", label: "Person", icon: "id", title: "people found", count: sumCount("identity"), map: true,
      parts: [{ tab: "review" }, { tab: "identity" }, { tab: "insights", only: ["persona", "authenticity", "life", "hidden", "explain", "hypotheses"], label: "Insights" }] },
    { id: "pg-accounts", label: "Accounts", icon: "at", title: "accounts found", count: sumCount("accounts"), map: true,
      parts: [{ tab: "accounts" }, { tab: "footprint", label: "Web footprint" }] },
    // Posts get a page of their own: one feed for every place and account, their sources, and what they add up to.
    { id: "pg-posts", label: "Posts", icon: "layers", title: "public posts copied", count: sumCount("posts"), parts: [{ tab: "posts" }] },
    { id: "pg-network", label: "Connections", icon: "graph", title: "how the values and people link", map: true,
      parts: [{ tab: "graph" }, { tab: "insights", only: ["associates"], label: "People around them" }] },
    { id: "pg-infra", label: "Infrastructure", icon: "server", title: "domains, IPs and exposures", count: sumCount("infrastructure", "exposure"), warn: true, map: true, parts: [{ tab: "infrastructure" }, { tab: "exposure" }] },
    { id: "pg-media", label: "Places & time", icon: "map", title: "pictures, places and dates", count: sumCount("media", "location"), map: true,
      parts: [{ tab: "media" }, { tab: "location" }, { tab: "insights", only: ["movement"], label: "Location" }, { tab: "timeline" }] },
    { id: "pg-evidence", label: "Evidence & report", icon: "shield", title: "checks that gave no answer", count: sumCount("evidence"), warn: true, map: true,
      parts: [{ tab: "findings", label: "Findings" }, { tab: "evidence", composed: true, label: "Evidence" }, { tab: "reports" }] },
  ];
  // Pages of an earlier layout, kept so a bookmark or a remembered place still opens: their sections now live on other pages.
  const OLD_PAGES = { "pg-people": "pg-person" };
  UI.GROUPS = PAGE_DEFS.map((p) => ({ id: p.id, label: p.label, icon: p.icon, tabs: [p.id] }));
  // The page that holds a view: the first page it lends sections to (a view split over several pages is found per section in UI.go).
  const PAGE_OF = {};
  for (const p of PAGE_DEFS) for (const part of p.parts) if (!PAGE_OF[part.tab]) PAGE_OF[part.tab] = p.id;
  /** The page that holds one section of a view ("accounts", "list"), whichever page it was lent to. */
  const pageHolding = (sid) => pages().find((p) => p.sections.some((x) => x.id === sid));
  /** Append sections to a page that was defined by an earlier script (a section belongs where a person looks for it, not where it was written).
   * after: the id of the section they follow (appended at the end when it is not there). */
  UI.extendTab = function extendTab(id, sections, after) {
    const t = TABS.find((x) => x.id === id);
    if (t) {
      let at = after ? t.sections.findIndex((x) => x.id === after) : -1;
      for (const s of sections) {
        if (t.sections.some((x) => x.id === s.id)) continue;
        if (at >= 0) t.sections.splice(++at, 0, s); else t.sections.push(s);
      }
    }
    PAGES = null;
  };
  UI.TAB_ORDER = PAGE_DEFS.map((p) => p.id);
  /** The views the pages are made of, for the command palette. */
  UI.legacyViews = () => TABS.filter((t) => t.id !== "summary").map((t) => ({ id: t.id, label: t.label, icon: t.icon, page: PAGE_OF[t.id] }));
  const groupOf = (tab) => UI.GROUPS.find((g) => g.id === tab) || UI.GROUPS[0];

  /** Compose the pages from the registered views. */
  function pages() {
    if (PAGES) return PAGES;
    PAGES = PAGE_DEFS.map((d) => {
      const sections = [];
      for (const part of d.parts) {
        const t = TABS.find((x) => x.id === part.tab);
        if (!t) continue;
        const label = part.label || t.label;
        if (part.composed) {
          const inner = t.sections;
          sections.push({ id: t.id + ".all", label: "All evidence on one page", icon: t.icon, group: label, always: true, count: t.count, composedOf: inner, render: (page, M) => composeEvidence(page, M, inner) });
          continue;
        }
        for (const s of t.sections) {
          if (part.only && !part.only.includes(s.id)) continue;
          if (part.skip && part.skip.includes(s.id)) continue;
          sections.push(Object.assign({}, s, { id: t.id + "." + s.id, group: label, _tab: t.id, _sec: s.id }));
        }
      }
      // A page with many sections opens on a map of them: every section as a tile with its count, grouped as in the rail.
      if (d.map && sections.length > 5) sections.unshift({ id: "map", label: "Map of this page", icon: "layers", always: true, render: (page, M) => pageMap(page, M, d.id) });
      return { id: d.id, label: d.label, icon: d.icon, title: d.title, warn: d.warn, count: d.count, sections };
    });
    return PAGES;
  }
  const ordered = () => pages();
  Object.defineProperty(UI, "TABS", { get: () => pages().map((t) => ({ id: t.id, label: t.label, icon: t.icon })) });

  // Old tab names (used by links elsewhere in the UI) -> [tab, section].
  const ALIAS = {
    identity: ["identity", "profile"], overview: ["summary", "main"], tree: ["graph", "tree"], graph: ["graph", "connections"], location: ["location", "geo"],
    photos: ["media", "collection"], findings: ["findings", "all"], coverage: ["evidence", "coverage"],
  };

  const state = { tab: null, sec: {}, key: "", push: false };
  let moved = false; // the person has moved since this case was opened: a remembered position no longer applies
  const tabDef = (id) => pages().find((t) => t.id === id);
  const sectionsOf = (t) => t.sections;

  function secCount(s, M) {
    if (!s.count) return null;
    try { return s.count(M); } catch (e) { return null; }
  }
  const isEmpty = (s, M) => !s.always && s.count && secCount(s, M) === 0;
  // One definition of "this section holds something": shared by the page map and the Summary's case at a glance.
  const hasData = (s, M) => !isEmpty(s, M) && (!s.count || (secCount(s, M) || 0) > 0);

  function pickSection(t, M) {
    let id = state.sec[t.id] || UI.session.get("sec_" + t.id);
    let s = t.sections.find((x) => x.id === id);
    if (!s) s = t.sections.find((x) => !isEmpty(x, M)) || t.sections[0];
    return s;
  }

  /** Go to a page / section. `name` may be one of the original view names ("accounts", "tree"…): it is translated to the page that now holds it. */
  UI.go = function go(name, sec, silent) {
    let tab = name, anchor = null;
    const asked = sec;
    if (ALIAS[name] && !sec) [name, sec] = ALIAS[name];
    if (OLD_PAGES[name]) {
      // a place saved under an earlier layout: the section says where it went
      const held = sec && pageHolding(sec);
      tab = name = held ? held.id : OLD_PAGES[name];
      if (!held) sec = null;
    }
    if (PAGE_OF[name] && !pages().some((p) => p.id === name)) {
      const page = (sec && pageHolding(name + "." + sec)) || (sec && pages().find((p) => p.sections.some((x) => x.id === name + ".all"))) || pages().find((p) => p.id === PAGE_OF[name]);
      tab = page.id;
      const composed = page.sections.find((x) => x.composedOf && x.id === name + ".all");
      if (composed) { sec = composed.id; anchor = asked || null; }
      else sec = sec ? name + "." + sec : (page.sections.find((x) => x._tab === name) || page.sections[0]).id;
    } else if (!tabDef(tab)) { tab = "pg-summary"; sec = null; }
    state.tab = tab;
    UI.tab = tab;
    state.anchor = anchor;
    if (sec) { state.sec[tab] = sec; UI.session.set("sec_" + tab, sec); }
    UI.session.set("tab", tab);
    if (!silent) { state.push = true; moved = true; }
    if (!silent && $("workspace")) $("workspace").scrollTop = 0;
    UI.scheduleRender(true);
  };
  UI.selectTab = (name, silent) => UI.go(name, null, silent);
  /** Open a group: the page last used in it, else its first page. */
  UI.goGroup = function goGroup(id, silent) { UI.go(groupOf(id).id, null, silent); };
  UI.groupOf = (tab) => groupOf(PAGE_OF[tab] || tab).id;

  UI.currentSection = () => { const t = tabDef(state.tab); return t ? pickSection(t, UI.M()).id : null; };
  /** The previous (-1) or next (1) section of the open page that holds something, as listed in the rail. */
  UI.stepSection = function stepSection(d) {
    const t = tabDef(state.tab), M = UI.M();
    if (!t || !M) return;
    const list = t.sections.filter((s) => !isEmpty(s, M));
    const i = list.findIndex((s) => s.id === pickSection(t, M).id);
    const n = list[i + d];
    if (n) UI.go(t.id, n.id);
  };

  // ---------------------------------------------------------------- drawing
  const tabCount = (t, M) => { let n = null; if (t.count) { try { n = t.count(M); } catch (e) { n = null; } } return n; };

  // The top bar: one button per group, with the sum of its pages' counts.
  function drawTabs(M) {
    const bar = $("tabs");
    const cur = groupOf(state.tab);
    if (!bar.dataset.built) {
      bar.dataset.built = "1";
      for (const g of UI.GROUPS) {
        const b = el("button", { class: "tab", type: "button", role: "tab", "data-group": g.id, "aria-selected": "false", tabindex: "-1", title: g.label, "aria-label": g.label }, UI.icon(g.icon), el("span", { class: "tl", text: g.label }), el("span", { class: "count", "data-count": g.id, hidden: true }));
        b.addEventListener("click", () => UI.goGroup(g.id));
        b.addEventListener("keydown", (e) => {
          const rtl = getComputedStyle(bar).direction === "rtl"; // the arrow points where the tab is on screen
          const d = (e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0) * (rtl ? -1 : 1);
          if (!d) return;
          e.preventDefault();
          const all = [...bar.querySelectorAll(".tab")];
          const n = all[(all.indexOf(b) + d + all.length) % all.length];
          n.focus(); UI.goGroup(n.dataset.group, true);
        });
        bar.append(b);
      }
    }
    for (const g of UI.GROUPS) {
      const b = bar.querySelector(`[data-group="${g.id}"]`);
      const on = g.id === cur.id;
      b.classList.toggle("active", on);
      b.setAttribute("aria-selected", on ? "true" : "false");
      b.tabIndex = on ? 0 : -1;
      if (on && b.offsetParent) bar.scrollLeft = Math.max(0, b.offsetLeft - (bar.clientWidth - b.offsetWidth) / 2);
      let n = 0, warn = false;
      for (const id of g.tabs) { const t = tabDef(id); if (!t) continue; const c = tabCount(t, M); if (c) { n += c; if (t.warn) warn = true; } }
      const c = b.querySelector(".count");
      c.hidden = !n;
      c.textContent = n ? UI.n(n) : "";
      c.classList.toggle("warn", warn && !!n);
    }
  }

  // The second row is gone: one rail, two levels. Keep the element hidden.
  function drawPages() {
    const row = $("pages");
    if (row) row.hidden = true;
  }

  function drawSubnav(t, cur, M) {
    const nav = $("subnav");
    const secs = sectionsOf(t);
    nav.hidden = secs.length < 2;
    $("tabbody").classList.toggle("nosub", secs.length < 2);
    const sig = t.id + "|" + cur.id + "|" + secs.map((s) => secCount(s, M)).join(",");
    if (nav.dataset.sig === sig) return;
    nav.dataset.sig = sig;
    nav.replaceChildren();
    nav.append(el("div", { class: "sn-title" }, UI.icon(t.icon), el("span", { text: t.label })));
    const mk = (s, muted) => {
      const n = secCount(s, M);
      const b = el("button", { type: "button", class: "sub" + (s.id === cur.id ? " active" : "") + (muted ? " muted" : ""), "data-sec": s.id, "aria-current": s.id === cur.id ? "page" : null },
        s.icon ? UI.icon(s.icon) : null, el("span", { class: "sl", text: s.label }), n ? el("span", { class: "count", text: UI.n(n) }) : null);
      b.addEventListener("click", () => UI.go(t.id, s.id));
      return b;
    };
    // Group headings fold their sections away (remembered per page); the group holding the open section never folds.
    const foldKey = "fold_" + t.id;
    let folded = [];
    try { folded = JSON.parse(UI.session.get(foldKey) || "[]"); } catch (e) { folded = []; }
    const visible = secs.filter((s) => !(isEmpty(s, M) && s.id !== cur.id));
    if (visible.length > 12) {
      const q = el("input", { type: "search", class: "sn-filter", placeholder: "Find a section", "aria-label": "Find a section" });
      q.addEventListener("input", () => {
        const v = q.value.trim().toLowerCase();
        for (const b of nav.querySelectorAll(".sub")) b.hidden = !!v && !b.textContent.toLowerCase().includes(v);
        for (const g of nav.querySelectorAll(".sn-group")) g.hidden = !!v;
        for (const w of nav.querySelectorAll(".sn-items")) w.classList.toggle("searching", !!v);
      });
      nav.append(q);
    }
    let group = null, box = nav;
    const empties = [];
    for (const s of secs) {
      if (isEmpty(s, M) && s.id !== cur.id) { empties.push(s); continue; }
      if (s.group && s.group !== group) {
        group = s.group;
        const g = group, mine = visible.filter((x) => x.group === g);
        const sum = mine.reduce((n, x) => n + (secCount(x, M) || 0), 0);
        const holdsCur = mine.some((x) => x.id === cur.id);
        const shut = folded.includes(g) && !holdsCur;
        const head = el("button", { type: "button", class: "sn-group", "aria-expanded": shut ? "false" : "true" },
          UI.icon("chevron", "caret"), el("span", { class: "sl", text: g }), sum ? el("span", { class: "count", text: UI.n(sum) }) : null);
        box = el("div", { class: "sn-items" + (shut ? " folded" : "") });
        const items = box;
        head.addEventListener("click", () => {
          const open = items.classList.contains("folded");
          items.classList.toggle("folded", !open);
          head.setAttribute("aria-expanded", open ? "true" : "false");
          folded = open ? folded.filter((x) => x !== g) : folded.concat(g);
          UI.session.set(foldKey, JSON.stringify(folded));
        });
        nav.append(head, box);
      }
      box.append(mk(s, false));
    }
    if (empties.length) {
      const d = el("details", { class: "sn-empty" }, el("summary", {}, UI.icon("chevron", "caret"), `Not collected (${empties.length})`));
      for (const s of empties) d.append(mk(s, true));
      nav.append(d);
    }
  }

  /** The map of a page: each section as a tile (icon, name, count), grouped as in the rail; a click opens it. Empty ones come last, muted. */
  function pageMap(page, M, id) {
    const t = tabDef(id);
    const secs = t.sections.filter((x) => x.id !== "map");
    const full = secs.filter((x) => hasData(x, M)), empty = secs.filter((x) => !hasData(x, M));
    const total = full.reduce((n, x) => n + (secCount(x, M) || 0), 0);
    page.append(el("div", { class: "pm-head" },
      el("h2", { class: "pm-title" }, UI.icon(t.icon), el("span", { text: t.label })),
      el("p", { class: "muted", text: UI.fmt("{} sections with results, {} items in all. Open one, or use the rail.", full.length, UI.n(total)) })));
    const tile = (x, muted) => {
      const n = secCount(x, M);
      const b = el("button", { type: "button", class: "pm-tile" + (muted ? " muted" : ""), "data-sec": x.id },
        el("span", { class: "pm-ic" }, UI.icon(x.icon || t.icon)),
        el("span", { class: "pm-l", text: x.label }),
        n ? el("span", { class: "pm-n num", text: UI.n(n) }) : el("span", { class: "pm-n muted", text: muted ? "—" : "" }));
      b.addEventListener("click", () => UI.go(id, x.id));
      return b;
    };
    let group = null, grid = null;
    for (const x of full) {
      if (!grid || (x.group || "") !== group) {
        group = x.group || "";
        const sum = full.filter((y) => (y.group || "") === group).reduce((n, y) => n + (secCount(y, M) || 0), 0);
        page.append(el("h3", { class: "pm-group" }, el("span", { text: group || t.label }), sum ? el("span", { class: "count", text: UI.n(sum) }) : null));
        grid = el("div", { class: "pm-grid" });
        page.append(grid);
      }
      grid.append(tile(x, false));
    }
    if (empty.length) {
      const d = el("details", { class: "pm-empty" }, el("summary", {}, UI.icon("chevron", "caret"), UI.fmt("Not collected ({})", empty.length)));
      const g = el("div", { class: "pm-grid" });
      for (const x of empty) g.append(tile(x, true));
      d.append(g);
      page.append(d);
    }
  }

  let mountedLegacy = null;
  const borrowed = []; // legacy roots a composed page took into itself; they go back to #legacy before the next page is drawn
  function unmountLegacy() {
    while (borrowed.length) { const r = borrowed.pop(); r.hidden = true; $("legacy").append(r); }
    if (!mountedLegacy) return;
    const root = $("tab-" + mountedLegacy);
    root.hidden = true;
    $("legacy").append(root);
    mountedLegacy = null;
  }

  /** Every section of the evidence view on one scrolling page, with a table of contents at the top. */
  function composeEvidence(page, M, inner) {
    const toc = el("nav", { class: "ev-toc", "aria-label": "On this page" });
    const body = el("div", { class: "ev-all" });
    page.append(toc, body); // in the document before the borrowed views draw: they find their roots by id
    for (const s of inner) {
      const n = secCount(s, M);
      const id = "ev-" + s.id;
      const b = el("button", { type: "button", class: "btn sm ev-link" }, s.label, n ? el("span", { class: "count", text: UI.n(n) }) : null);
      b.addEventListener("click", () => { const t = document.getElementById(id); if (t) t.scrollIntoView({ block: "start" }); });
      toc.append(b);
      const host = el("div", { class: "ev-body" });
      const sec = el("section", { class: "ev-sec", id }, el("h3", { class: "sec-title" }, s.icon ? UI.icon(s.icon) : null, s.label, n ? el("span", { class: "count", text: UI.n(n) }) : null), host);
      body.append(sec);
      try {
        if (s.legacy) {
          // a re-render without a page change finds the root still inside the previous (now removed) host: look it up there too
          const root = $("tab-" + s.legacy) || borrowed.find((r) => r.id === "tab-" + s.legacy);
          if (!root) throw new Error("view " + s.legacy + " is not available");
          root.hidden = false;
          host.append(root);
          if (!borrowed.includes(root)) borrowed.push(root);
          const v = UI.views[s.legacy];
          if (v) v();
        } else s.render(host, M);
      } catch (e) { host.append(UI.kit.hint(String(e && e.message || e))); console.error(e); }
    }
  }

  UI.navRender = function navRender() {
    const M = UI.M();
    if (!M) return;
    if (!state.tab || !tabDef(state.tab)) state.tab = tabDef(UI.session.get("tab")) ? UI.session.get("tab") : "pg-summary";
    UI.tab = state.tab;
    const t = tabDef(state.tab);
    const cur = pickSection(t, M);
    drawTabs(M);
    drawPages(M);
    drawSubnav(t, cur, M);
    syncLocation(t, cur);

    const host = $("subhost");
    const key = t.id + ":" + cur.id + ":" + UI.S.id;
    if (host.dataset.key !== key) {
      unmountLegacy();
      host.replaceChildren();
      host.dataset.key = key;
      if (cur.legacy) {
        const root = $("tab-" + cur.legacy);
        root.hidden = false;
        host.append(root);
        mountedLegacy = cur.legacy;
      }
    }
    if (cur.legacy) {
      const v = UI.views[cur.legacy];
      if (v) v();
      return;
    }
    const keep = host.scrollTop;
    const page = el("div", { class: "secpage" });
    host.replaceChildren(page); // attach first: composed pages borrow views that look their root up by id
    if (collecting()) { page.append(skeleton()); host.scrollTop = 0; return; }
    try { cur.render(page, M); }
    catch (e) { page.replaceChildren(UI.kit.panel("This section could not be drawn", "alert", UI.kit.hint(String(e && e.message || e)))); console.error(e); }
    host.scrollTop = keep;
    if (state.anchor) {
      const t = document.getElementById("ev-" + state.anchor);
      state.anchor = null;
      if (t) t.scrollIntoView({ block: "start" });
    }
  };


  // ------------------------------------------------- skeleton while nothing has arrived
  /** True while a scan is running and has produced nothing yet: the sections would be empty frames. */
  function collecting() {
    const S = UI.S;
    return !!S && S.state === "running" && S.findings.length === 0 && !(S.identities && S.identities.length);
  }
  function skeleton() {
    const bar = (w) => el("span", { class: "sk-line", style: "width:" + w });
    const card = () => el("div", { class: "sk-card" }, bar("38%"), bar("92%"), bar("76%"), bar("60%"));
    return el("div", { class: "skeleton", role: "status", "aria-busy": "true" },
      el("p", { class: "sk-note" }, UI.icon("pulse"), el("span", { text: "Collecting… results appear here as soon as the first source answers." })),
      el("div", { class: "sk-grid" }, card(), card(), card()), card());
  }

  // ------------------------------------------- address, breadcrumb, window title, remembered place
  // The address holds the case, the page and the section (#/<case>/<page>/<section>): a reload, a bookmark or the browser's
  // back button lands where the person was. The last place in each case is also kept in this browser.
  let pending = null, posReady = false;
  const decode = (x) => { try { return decodeURIComponent(x); } catch (e) { return ""; } };
  function parseHash() {
    const m = /^#\/([^/]*)\/([^/]*)\/?(.*)$/.exec(location.hash || "");
    return m ? { id: decode(m[1]), tab: decode(m[2]), sec: decode(m[3]) } : null;
  }
  const hashFor = (id, tab, sec) => "#/" + encodeURIComponent(id) + "/" + encodeURIComponent(tab) + "/" + encodeURIComponent(sec || "");
  pending = parseHash();
  if (pending && pending.id) UI.session.set("last", pending.id); // boot.js reopens it
  if (pending && pending.tab) UI.session.set("tab", pending.tab);

  const posKey = () => (UI.S && UI.S.created ? "pos_" + UI.S.created : null);
  /** Called once a case is open: the place in the address, else the place last used in this case. */
  UI.restorePos = function restorePos(id) {
    const p = pending && (!pending.id || pending.id === id) ? pending : null;
    pending = null;
    if (p && p.tab) { posReady = true; UI.go(p.tab, p.sec || null, true); return; }
    UI.selectTab(UI.tab || "identity", true);
  };
  UI.restoreSaved = function restoreSaved() {
    const k = posKey();
    if (!k || moved || posReady) { posReady = true; return; }
    posReady = true;
    try {
      const p = JSON.parse(UI.store.get(k, "null"));
      if (p && p.tab) UI.go(p.tab, p.sec || null, true);
    } catch (e) { /* nothing remembered */ }
  };

  function syncLocation(t, cur) {
    const S = UI.S;
    if (!S) return;
    // window title: section · page · case
    const label = UI.targetLabel(S.target || {});
    document.title = [cur.label, t.label, label || "Investigation", "SUDOSOC ARGUS"].map((x) => (UI.tr ? UI.tr(x) : x)).join(" · ");
    // breadcrumb under the case title
    const bc = $("crumbs");
    if (bc) {
      const sig = [label, t.id, cur.id, UI.lang].join("|");
      if (bc.dataset.sig !== sig) {
        bc.dataset.sig = sig;
        const link = (text, fn) => { const b = el("button", { type: "button", class: "crumb", text }); b.addEventListener("click", fn); return b; };
        const sep = () => el("span", { class: "crumb-sep", "aria-hidden": "true" }, UI.icon("chevron"));
        bc.replaceChildren(
          link(UI.tr ? UI.tr("Case") : "Case", () => UI.go("pg-summary")), sep(),
          link(t.label, () => UI.go(t.id)), sep(),
          el("span", { class: "crumb cur", "aria-current": "page", text: cur.label }));
      }
    }
    // address
    if (posKey() && (moved || posReady)) UI.store.set(posKey(), JSON.stringify({ tab: t.id, sec: cur.id }));
    if (pending) return; // a place from the address is still waiting to be applied
    const h = hashFor(S.id, t.id, cur.id);
    if (location.hash !== h) {
      try { (state.push ? history.pushState : history.replaceState).call(history, null, "", h); } catch (e) { /* sandboxed frame */ }
    }
    state.push = false;
  }

  function onAddressChange() {
    const p = parseHash();
    if (!p || !p.tab) return;
    if (UI.S && p.id && p.id !== UI.S.id) {
      UI.api("/api/scans/" + encodeURIComponent(p.id)).then(() => { pending = p; UI.openScan(p.id); }).catch(() => UI.toast("That case is no longer available.", "error"));
      return;
    }
    if (UI.S) { state.push = false; UI.go(p.tab, p.sec || null, true); }
  }
  window.addEventListener("popstate", onAddressChange);
  // the breadcrumb sits between the case title and the target chips
  (function mountCrumbs() {
    const t = $("targetChips");
    if (t && t.parentNode && !$("crumbs")) t.parentNode.insertBefore(el("nav", { id: "crumbs", class: "crumbs", "aria-label": "You are here" }), t);
  })();

  /** Every section of every page, for the command palette. */
  UI.sectionList = function sectionList() {
    const M = UI.M();
    return pages().flatMap((p) => p.sections.map((s) => ({ page: p, sec: s, empty: !!M && isEmpty(s, M) })));
  };
  UI.pageTitleOf = (id) => { const t = tabDef(id); return t ? t.label : ""; };
  /** Every page with its count and how many of its sections hold something: the Summary's map of the case. */
  UI.pageInfo = function pageInfo(M) {
    return pages().map((p) => ({ id: p.id, label: p.label, icon: p.icon, title: p.title, warn: p.warn, count: tabCount(p, M) || 0,
      full: p.sections.filter((s) => s.id !== "map" && hasData(s, M)).length,
      total: p.sections.filter((s) => s.id !== "map").length }));
  };

  UI.navReset = function navReset() { moved = false; posReady = false; const h = $("subhost"); if (h) { unmountLegacy(); h.replaceChildren(); h.dataset.key = ""; } const n = $("subnav"); if (n) n.dataset.sig = ""; const r = $("pages"); if (r) r.dataset.sig = ""; };
  (UI.resetHooks = UI.resetHooks || []).push(UI.navReset);
})();

// The sticky sub-navigation sits right under the sticky header, whatever its height.
(function () {
  const rh = document.querySelector(".runhead");
  if (!rh || !window.ResizeObserver) return;
  new ResizeObserver(() => document.documentElement.style.setProperty("--runhead-h", rh.offsetHeight + "px")).observe(rh);
})();
