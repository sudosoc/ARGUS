"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Run timeline (Evidence > Coverage & integrity): when each collector ran and for how long, on one time axis, coloured by how
// it ended, with the social collector's site checks one level down, and markers for the end of the first pass, each round of
// following leads, the enrichers and every lead followed early.
//
// Data: ModuleRun.started_at / duration_ms, ModuleRun.sites (per-site start, duration and outcome, measured while checking),
// Report.phases and DiscoveryStep.at. Cases saved before these were recorded are drawn from the durations alone, with the start
// times estimated (and said so). While a run is in progress the collectors' live state is drawn and redrawn every second.
//
// Rows are drawn only while they are in view, so a run with thousands of site checks stays fast. Bars are plain elements
// placed with inset-inline-start (so the axis mirrors in Arabic) and coloured with the theme's variables in runtime.css, so the
// theme editor recolours them; the outcome is also shown by a pattern and an icon, never by colour alone. "Show as table" lists
// the same data with K.table.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const ROW = 26; // px; the same height as .rt-row in runtime.css
  const MIN_SPAN = 200; // ms: the deepest zoom
  const OUT = {
    ok: { label: "OK", icon: "check", rank: 4 },
    slow: { label: "Slow", icon: "clock", rank: 3 },
    blocked: { label: "Blocked", icon: "shield", rank: 2 },
    timeout: { label: "Timed out", icon: "stop", rank: 1 },
    error: { label: "Error", icon: "alert", rank: 0 },
    running: { label: "Running", icon: "pulse", rank: 5 },
  };
  const PHASE_LABEL = { "first pass": "First pass ends", round: "Round {} starts", enrich: "Enrichment starts", analysis: "Analysis starts" };
  const ms = (iso) => { const t = Date.parse(iso || ""); return t > 0 ? t : 0; };
  const rel = (x) => (x < 0 ? "-" : "+") + secs(Math.abs(x));
  /** 1.2s, 45s, 3m 05s: precise enough for a tooltip. */
  function secs(x) {
    if (x < 10000) return (x / 1000).toFixed(x < 1000 ? 2 : 1) + "s";
    return UI.dur(x);
  }

  // ---------------------------------------------------------------- the data
  const byDesignCause = (f) => (UI.BY_DESIGN || new Set(["bot_check", "sign_in", "forbidden"])).has(UI.causeOf ? UI.causeOf(f) : f.cause);
  const timedOut = (s) => /deadline|timed? ?out/i.test(s || "");

  /** How a collector's run ended, from what the report says about it. */
  function outcomeOf(m, fails, slowAfter) {
    if (m.error) return timedOut(m.error) ? "timeout" : "error";
    const blocked = fails.filter(byDesignCause).length;
    if (blocked > 0 && blocked >= Math.max(1, (m.checked || 0) / 2)) return "blocked";
    if ((m.duration_ms || 0) >= slowAfter) return "slow";
    return "ok";
  }

  /**
   * Everything the chart and the table draw, in milliseconds after the start of the run:
   * { t1, rows: [{ key, name, via, start, end, outcome, checked, found, errors, error, sites }], markers: [{ t, kind, label, detail }],
   *   estimated, live, siteCount, blockedSites }
   */
  function build(S, rep) {
    const live = S.state === "running" && !(rep && rep.modules);
    if (live) return buildLive(S);
    const t0 = ms(rep.started_at) || S.created;
    const mods = rep.modules || [];
    const durs = mods.map((m) => m.duration_ms || 0).filter((d) => d > 0).sort((a, b) => a - b);
    const median = durs.length ? durs[Math.floor(durs.length / 2)] : 0;
    const slowAfter = Math.max(30000, median * 3);
    const fails = rep.failures || [];
    let estimated = false;
    // a case saved before start times were recorded: the first pass starts together; each lead followed starts when the
    // collectors before it ended
    let lane = 0, laneVia = null, laneEnd = 0, firstEnd = 0;
    const rows = mods.map((m, i) => {
      let start;
      if (ms(m.started_at)) start = ms(m.started_at) - t0;
      else {
        estimated = true;
        if (!m.via) start = 0;
        else {
          if (laneVia !== m.via) { laneVia = m.via; lane = Math.max(firstEnd, laneEnd); }
          start = lane;
        }
      }
      const end = start + (m.duration_ms || 0);
      if (!m.via) firstEnd = Math.max(firstEnd, end);
      laneEnd = Math.max(laneEnd, end);
      const mf = fails.filter((f) => f.module === m.name && (f.via || "") === (m.via || ""));
      const sites = (m.sites || []).map((x, j) => ({ key: i + ":" + j, site: x.s, user: x.u || "", start: start + (x.t || 0), end: start + (x.t || 0) + (x.d || 0), outcome: OUT[x.o] ? x.o : "ok", hit: !!x.h, retry: !!x.r }));
      return { key: String(i), name: m.name, via: m.via || "", start, end, outcome: outcomeOf(m, mf, slowAfter), checked: m.checked || 0, found: m.found || 0, errors: m.errors || 0, error: m.error || "", early: m.early || 0, sites };
    });
    const markers = [];
    for (const p of rep.phases || []) {
      const s = ms(p.start) - t0, e = ms(p.end) - t0;
      if (p.name === "first pass" && ms(p.end)) markers.push({ t: e, kind: "phase", label: PHASE_LABEL["first pass"] });
      else if (p.name === "round" && ms(p.start)) markers.push({ t: s, kind: "round", label: PHASE_LABEL.round.replace("{}", p.round || 1), detail: "Following the leads the run found" });
      else if (PHASE_LABEL[p.name] && ms(p.start)) markers.push({ t: s, kind: "phase", label: PHASE_LABEL[p.name] });
    }
    for (const st of (rep.discovery && rep.discovery.steps) || []) {
      if (!st.early || !ms(st.at)) continue;
      markers.push({ t: ms(st.at) - t0, kind: st.action === "retracted" ? "retracted" : "early", label: st.action === "retracted" ? "Early lead kept apart" : "Lead followed early", detail: st.type + ": " + st.value });
    }
    markers.sort((a, b) => a.t - b.t);
    const t1 = Math.max(1, ms(rep.finished_at) ? ms(rep.finished_at) - t0 : 0, ...rows.map((r) => r.end));
    let siteCount = 0, blockedSites = 0;
    for (const r of rows) { siteCount += r.sites.length; for (const x of r.sites) if (x.outcome === "blocked") blockedSites++; }
    return { t0, t1, rows, markers, estimated, live: false, siteCount, blockedSites };
  }

  /** A run in progress: the collectors' live state (started, ended, counters). */
  function buildLive(S) {
    const t0 = S.created, now = Date.now();
    const rows = [];
    for (const [key, lv] of Object.entries(S.live || {})) {
      const st = ms(lv.started);
      if (!st) continue; // waiting to start: nothing to draw yet
      const [name, via] = key.split(" ↳ ");
      const end = ms(lv.ended) || now;
      rows.push({ key, name, via: via || "", start: st - t0, end: end - t0, outcome: lv.state === "failed" ? (timedOut(lv.error) ? "timeout" : "error") : lv.state === "done" ? "ok" : "running",
        checked: lv.checked || 0, found: lv.found || 0, errors: lv.errors || 0, error: lv.error || "", early: 0, sites: [] });
    }
    return { t0, t1: Math.max(1000, now - t0), rows, markers: [], estimated: false, live: true, siteCount: 0, blockedSites: 0 };
  }

  const SORTS = {
    start: (a, b) => a.start - b.start || a.end - b.end,
    duration: (a, b) => (b.end - b.start) - (a.end - a.start) || a.start - b.start,
    outcome: (a, b) => OUT[a.outcome].rank - OUT[b.outcome].rank || a.start - b.start,
  };

  /** The rows on screen in order: each collector, then its sites when it is expanded. */
  function flatten(D, st) {
    const cmp = SORTS[st.sort] || SORTS.start;
    const out = [];
    const rows = D.rows.slice().sort(cmp);
    rows.forEach((r, i) => {
      out.push({ r, depth: 0, pos: i + 1, size: rows.length });
      if (r.sites.length && st.open.has(r.key)) r.sites.slice().sort(cmp).forEach((x, j) => out.push({ r: x, depth: 1, parent: r, pos: j + 1, size: r.sites.length }));
    });
    return out;
  }

  // ---------------------------------------------------------------- words
  const nameOf = (r) => (r.site != null ? r.site + (r.user ? " (" + r.user + ")" : "") : r.name + (r.via ? " ↳ " + r.via : ""));
  function describe(r, D) {
    const o = OUT[r.outcome];
    // each word is translated on its own and the numbers are added after, so no general pattern enters the dictionary
    const kv = (k, v) => T(k) + ": " + v;
    const parts = [nameOf(r), T(o.label), kv("Time", rel(r.start) + " → " + rel(r.end)), kv("Duration", secs(r.end - r.start))];
    if (r.site != null) { if (r.hit) parts.push(T("Account found")); if (r.retry) parts.push(T("Second pass")); }
    else {
      parts.push(kv("Checked", UI.n(r.checked)), kv("Found", UI.n(r.found)));
      if (r.errors) parts.push(kv("Errors", UI.n(r.errors)));
      if (r.sites.length) parts.push(kv("Site checks", UI.n(r.sites.length)) + " (" + siteTally(r) + ")");
      if (r.error) parts.push(r.error.split("\n")[0].slice(0, 160));
    }
    if (D && D.estimated && r.site == null) parts.push(T("Start estimated"));
    return parts.join(" · ");
  }
  const T = (s) => (UI.tr ? UI.tr(s) : s);
  /** "OK: 1,200 · Blocked: 40" for the sites of a collector. */
  function siteTally(r) {
    const n = {};
    for (const x of r.sites) n[x.outcome] = (n[x.outcome] || 0) + 1;
    return ["ok", "slow", "blocked", "timeout", "error"].filter((o) => n[o]).map((o) => T(OUT[o].label) + ": " + UI.n(n[o])).join(" · ");
  }

  // ---------------------------------------------------------------- per-case view state
  const views = new Map(); // scan id -> { sort, v0, v1, open, table, focus }
  const stateFor = (id) => {
    let st = views.get(id);
    if (!st) { st = { sort: UI.store.get("rt_sort", "start"), v0: 0, v1: 0, open: new Set(), table: UI.store.get("rt_table", "0") === "1", focus: 0, scroll: 0 }; views.set(id, st); }
    return st;
  };

  // ---------------------------------------------------------------- the section
  function render(page, M) {
    const S = M.S;
    const st = stateFor(S.id);
    const root = el("div", { class: "rt-root" });
    page.append(root);
    let D = build(S, M.rep);
    if (!D.rows.length) {
      root.append(K.hint(D.live ? "The timeline fills in as collectors start." : "This case records no collector runs, so there is no timeline to draw."));
      if (D.live) live(root, () => { if (build(S, UI.S && UI.S.report).rows.length) UI.scheduleRender(true); });
      return;
    }

    const summary = el("p", { class: "rt-summary", "aria-live": "off" });
    const sortSeg = el("div", { class: "segmented", role: "group", "aria-label": "Sort the timeline" });
    for (const [id, label] of [["start", "By start"], ["duration", "By duration"], ["outcome", "By outcome"]]) {
      const b = el("button", { type: "button", class: "seg" + (st.sort === id ? " on" : ""), "aria-pressed": String(st.sort === id), "data-sort": id, text: label });
      b.addEventListener("click", () => { st.sort = id; UI.store.set("rt_sort", id); sortSeg.querySelectorAll(".seg").forEach((x) => { x.classList.toggle("on", x === b); x.setAttribute("aria-pressed", String(x === b)); }); draw(); });
      sortSeg.append(b);
    }
    const zin = UI.btn("", { icon: "plus", cls: "sm icon-btn", title: "Zoom in (+)" });
    const zout = UI.btn("", { icon: "minus", cls: "sm icon-btn", title: "Zoom out (-)" });
    const zfit = UI.btn("Whole run", { icon: "fit", cls: "sm", title: "Show the whole run (0)" });
    const asTable = UI.btn("Show as table", { icon: "list", cls: "sm" });
    asTable.setAttribute("aria-pressed", String(st.table));
    const expandAll = UI.btn("", { cls: "sm ghost", icon: "chevron" });
    const tools = el("div", { class: "rt-tools" }, sortSeg, el("span", { class: "rt-zoom", role: "group", "aria-label": "Zoom" }, zout, zin, zfit), expandAll, el("span", { class: "grow" }), asTable);

    const legend = el("ul", { class: "rt-legend", "aria-label": "Legend" },
      ...["ok", "slow", "blocked", "timeout", "error"].concat(D.live ? ["running"] : []).map((o) => el("li", {}, el("span", { class: "rt-sw o-" + o, "aria-hidden": "true" }), UI.icon(OUT[o].icon), el("span", { text: OUT[o].label }))),
      el("li", {}, el("span", { class: "rt-sw-mark k-phase", "aria-hidden": "true" }), el("span", { text: "Stage of the run" })),
      el("li", {}, el("span", { class: "rt-sw-mark k-early", "aria-hidden": "true" }), el("span", { text: "Lead followed early" })),
      el("li", {}, el("span", { class: "rt-sw-retry", "aria-hidden": "true" }), el("span", { text: "Second pass (asked again)" })));

    const body = el("div", { class: "rt-body" });
    const note = el("div", { class: "rt-note" });
    root.append(summary, note, tools, legend, body);

    let chart = null;
    function draw() {
      D = build(S, (UI.S && UI.S.id === S.id ? UI.S.report : null) || M.rep);
      paintSummary();
      note.replaceChildren(
        D.estimated ? K.hint("This case was saved before start times were recorded: the collectors' durations are exact, their start times are estimated (the first pass together, each lead followed after it).") : null,
        D.live ? K.hint("The run is in progress: collectors are drawn as they start and end. Site-by-site times appear when it finishes.") : null,
        !D.live && !D.siteCount && D.rows.some((r) => r.name === "social") ? K.hint("This case was saved before site-by-site times were recorded.") : null);
      const anySites = D.rows.some((r) => r.sites.length);
      expandAll.hidden = !anySites || st.table;
      const allOpen = anySites && D.rows.filter((r) => r.sites.length).every((r) => st.open.has(r.key));
      expandAll.replaceChildren(UI.icon("chevron"), el("span", { text: allOpen ? "Hide the sites" : "Show the sites" }));
      expandAll.setAttribute("aria-expanded", String(allOpen));
      for (const b of [zin, zout, zfit]) b.disabled = st.table;
      if (st.table) { if (chart) { chart.destroy(); chart = null; } body.replaceChildren(table(D)); return; }
      if (!chart) { chart = makeChart(); body.replaceChildren(chart.el); }
      chart.update(D);
    }
    function paintSummary() {
      const slow = D.rows.slice().sort(SORTS.duration).slice(0, 3).filter((r) => r.end > r.start);
      const blockedCollectors = D.rows.filter((r) => r.outcome === "blocked").length;
      summary.replaceChildren(
        el("span", {}, el("b", { text: D.live ? "Running for" : "Total time" }), " ", el("span", { class: "num", text: UI.dur(D.t1) })),
        slow.length ? el("span", {}, el("b", { text: "Slowest" }), " ", ...slow.flatMap((r, i) => [i ? ", " : "", el("span", { translate: "no", text: nameOf(r) }), " ", el("span", { class: "num", text: "(" + UI.dur(r.end - r.start) + ")" })])) : null,
        el("span", {}, el("span", { class: "num", text: UI.n(D.rows.length) }), " ", el("span", { text: D.rows.length === 1 ? "collector run" : "collector runs" })),
        D.siteCount ? el("span", {}, el("span", { class: "num", text: UI.n(D.siteCount) }), " ", el("span", { text: "site checks timed" })) : null,
        el("span", { class: blockedCollectors + D.blockedSites ? "rt-warn" : "" }, el("span", { class: "num", text: UI.n(D.blockedSites + blockedCollectors) }), " ", el("span", { text: "blocked" })));
    }

    // ------------------------------------------------------------ the chart
    function makeChart() {
      const axis = el("div", { class: "rt-axis", "aria-hidden": "true" }, el("div", { class: "rt-lab-h", text: "Collector" }), el("div", { class: "rt-axis-track" }));
      const spacer = el("div", { class: "rt-spacer" });
      const rowsBox = el("div", { class: "rt-rows", role: "tree", "aria-label": "Collectors on the time axis" });
      const scroller = el("div", { class: "rt-scroll" }, spacer, rowsBox);
      const tip = el("div", { class: "rt-tip", "aria-hidden": "true", hidden: true });
      const box = el("div", { class: "rt-chart", tabindex: "0", role: "group",
        "aria-roledescription": "timeline",
        "aria-label": "Run timeline. Up and down arrows move between rows, Enter shows a collector's sites, + and - zoom, 0 shows the whole run, left and right arrows move along the time axis." }, axis, scroller, tip);
      let flat = [], hover = null, raf = 0;
      const rtl = () => getComputedStyle(box).direction === "rtl";
      const span = () => { const t1 = D.t1; if (!(st.v1 > st.v0) || st.v1 > t1 * 1.02 + 1) { st.v0 = 0; st.v1 = t1; } return [st.v0, st.v1]; };
      const pct = (t, v0, v1) => ((t - v0) / (v1 - v0)) * 100;

      function ticks(v0, v1) {
        const w = v1 - v0, want = Math.max(2, Math.floor((axis.clientWidth || 600) / 110));
        const steps = [100, 200, 500, 1000, 2000, 5000, 10000, 15000, 30000, 60000, 120000, 300000, 600000, 900000, 1800000, 3600000, 7200000];
        const step = steps.find((s) => w / s <= want) || steps[steps.length - 1];
        const out = [];
        for (let t = Math.ceil(v0 / step) * step; t <= v1; t += step) out.push(t);
        return out;
      }
      function paintAxis(v0, v1) {
        const tr = axis.querySelector(".rt-axis-track");
        const kids = ticks(v0, v1).map((t) => { const s = el("span", { class: "rt-tick num", text: t < 10000 && v1 - v0 < 20000 ? (t / 1000).toFixed(v1 - v0 < 2000 ? 1 : 0) + "s" : UI.dur(t) }); s.style.insetInlineStart = pct(t, v0, v1) + "%"; return s; });
        for (const m of D.markers) {
          if (m.t < v0 || m.t > v1) continue;
          const f = el("span", { class: "rt-flag k-" + m.kind, title: T(m.label) + (m.detail ? " · " + m.detail : "") + " · " + rel(m.t) });
          f.style.insetInlineStart = pct(m.t, v0, v1) + "%";
          kids.push(f);
        }
        tr.replaceChildren(...kids);
      }

      function rowEl(item, i, v0, v1) {
        const r = item.r, isSite = item.depth > 0;
        const o = OUT[r.outcome];
        const lab = el("div", { class: "rt-lab" });
        if (!isSite && r.sites.length) {
          const open = st.open.has(r.key);
          const tg = el("button", { type: "button", class: "rt-tog", tabindex: "-1", "aria-hidden": "true", title: open ? "Hide the sites" : "Show the sites" }, UI.icon("chevron", "caret" + (open ? " open" : "")));
          tg.addEventListener("click", (e) => { e.stopPropagation(); toggle(r); });
          lab.append(tg);
        } else lab.append(el("span", { class: "rt-tog-sp" }));
        lab.append(UI.icon(o.icon, "rt-oi o-" + r.outcome),
          el("span", { class: "rt-name", translate: "no", text: nameOf(r) }),
          !isSite && r.sites.length ? el("span", { class: "count num", text: UI.n(r.sites.length) }) : null,
          isSite && r.hit ? el("span", { class: "rt-hit", title: "Account found" }, UI.icon("check")) : null);
        const track = el("div", { class: "rt-track" });
        for (const m of D.markers) {
          if (m.kind === "early" || m.kind === "retracted" || m.t < v0 || m.t > v1) continue;
          const ln = el("span", { class: "rt-line k-" + m.kind });
          ln.style.insetInlineStart = pct(m.t, v0, v1) + "%";
          track.append(ln);
        }
        const a = Math.max(v0, r.start), b = Math.min(v1, Math.max(r.end, r.start));
        if (b >= a && r.end >= v0 && r.start <= v1) {
          const bar = el("span", { class: "rt-bar o-" + r.outcome + (r.retry ? " retry" : "") + (isSite ? " site" : "") });
          bar.style.insetInlineStart = pct(a, v0, v1) + "%";
          bar.style.width = "max(2px, " + Math.max(0, pct(b, v0, v1) - pct(a, v0, v1)) + "%)";
          track.append(bar);
        }
        const row = el("div", { class: "rt-row" + (isSite ? " site" : "") + (hover === i ? " hot" : ""), role: "treeitem", "data-i": String(i), tabindex: i === st.focus ? "0" : "-1",
          "aria-label": describe(r, D), "aria-level": String(item.depth + 1), "aria-posinset": String(item.pos), "aria-setsize": String(item.size), "aria-expanded": !isSite && r.sites.length ? String(st.open.has(r.key)) : null });
        row.style.transform = "translateY(" + i * ROW + "px)";
        row.append(lab, track);
        return row;
      }

      function paint() {
        raf = 0;
        const [v0, v1] = span();
        flat = flatten(D, st);
        if (st.focus >= flat.length) st.focus = Math.max(0, flat.length - 1);
        spacer.style.height = flat.length * ROW + "px";
        const top = scroller.scrollTop, h = scroller.clientHeight || 400;
        const from = Math.max(0, Math.floor(top / ROW) - 6), to = Math.min(flat.length, Math.ceil((top + h) / ROW) + 6);
        const hadFocus = rowsBox.contains(document.activeElement);
        const kids = [];
        for (let i = from; i < to; i++) kids.push(rowEl(flat[i], i, v0, v1));
        rowsBox.replaceChildren(...kids);
        paintAxis(v0, v1);
        if (hadFocus) { const f = rowsBox.querySelector('[data-i="' + st.focus + '"]'); if (f) f.focus({ preventScroll: true }); else box.focus({ preventScroll: true }); }
        zin.disabled = v1 - v0 <= MIN_SPAN;
        zout.disabled = zfit.disabled = v0 <= 0 && v1 >= D.t1;
      }
      const later = () => { if (!raf) raf = requestAnimationFrame(paint); };

      function zoom(f, at) {
        const [v0, v1] = span();
        const w = v1 - v0, c = at != null ? at : (v0 + v1) / 2;
        const nw = Math.min(D.t1, Math.max(MIN_SPAN, w * f));
        let n0 = c - (c - v0) * (nw / w);
        n0 = Math.max(0, Math.min(D.t1 - nw, n0));
        st.v0 = n0; st.v1 = n0 + nw;
        paint();
      }
      function pan(dt) {
        const [v0, v1] = span();
        const w = v1 - v0;
        const n0 = Math.max(0, Math.min(D.t1 - w, v0 + dt));
        st.v0 = n0; st.v1 = n0 + w;
        later();
      }
      function fit() { st.v0 = 0; st.v1 = D.t1; paint(); }
      function toggle(r) {
        if (st.open.has(r.key)) st.open.delete(r.key); else st.open.add(r.key);
        draw();
      }
      function focusRow(i) {
        if (!flat.length) return;
        st.focus = Math.max(0, Math.min(flat.length - 1, i));
        const y = st.focus * ROW;
        if (y < scroller.scrollTop) scroller.scrollTop = y;
        else if (y + ROW > scroller.scrollTop + scroller.clientHeight) scroller.scrollTop = y + ROW - scroller.clientHeight;
        paint();
        const f = rowsBox.querySelector('[data-i="' + st.focus + '"]');
        if (f) { f.focus({ preventScroll: true }); showTip(st.focus, f); }
      }

      // ---- tooltip: on hover and on the focused row
      function showTip(i, rowNode, x) {
        const item = flat[i];
        if (!item) { tip.hidden = true; return; }
        const r = item.r;
        tip.replaceChildren(
          el("b", { translate: "no", text: nameOf(r) }),
          el("span", { class: "rt-tip-o o-" + r.outcome }, UI.icon(OUT[r.outcome].icon), el("span", { text: OUT[r.outcome].label })),
          el("span", { class: "num", text: rel(r.start) + " → " + rel(r.end) + " · " + secs(r.end - r.start) }),
          el("span", { class: "num hint", text: K.dt(D.t0 + r.start).slice(11) + " → " + K.dt(D.t0 + r.end).slice(11) }),
          r.site == null ? el("span", { translate: "no", text: [["Checked", r.checked], ["Found", r.found], ["Errors", r.errors]].filter(([, v], i) => i < 2 || v).map(([k, v]) => T(k) + ": " + UI.n(v)).join(" · ") }) : null,
          r.site == null && r.sites.length ? el("span", { translate: "no", text: T("Site checks") + ": " + siteTally(r) }) : null,
          r.site != null && r.hit ? el("span", { text: "Account found" }) : null,
          r.site != null && r.retry ? el("span", { text: "Second pass" }) : null,
          r.error ? el("span", { class: "rt-tip-err", text: r.error.split("\n")[0].slice(0, 200) }) : null,
          D.estimated && r.site == null ? el("span", { class: "hint", text: "Start estimated" }) : null);
        tip.hidden = false;
        const br = box.getBoundingClientRect(), rr = rowNode.getBoundingClientRect();
        const tw = tip.offsetWidth, th = tip.offsetHeight;
        let left = x != null ? x - br.left + 12 : (rtl() ? rr.right - br.left - tw - 8 : 160);
        left = Math.max(4, Math.min(br.width - tw - 4, left));
        let top = rr.bottom - br.top + 4;
        if (top + th > br.height && rr.top - br.top - th - 4 > 0) top = rr.top - br.top - th - 4;
        tip.style.left = left + "px";
        tip.style.top = top + "px";
      }

      // ---- mouse: hover, click to expand, drag to pan, Ctrl+wheel to zoom, Shift+wheel to pan
      let drag = null;
      rowsBox.addEventListener("mousemove", (e) => {
        if (drag) return;
        const row = e.target.closest(".rt-row");
        if (!row) return;
        const i = Number(row.dataset.i);
        if (hover !== i) { rowsBox.querySelectorAll(".rt-row.hot").forEach((x) => x.classList.remove("hot")); row.classList.add("hot"); hover = i; }
        showTip(i, row, e.clientX);
      });
      rowsBox.addEventListener("mouseleave", () => { hover = null; rowsBox.querySelectorAll(".rt-row.hot").forEach((x) => x.classList.remove("hot")); if (!rowsBox.contains(document.activeElement)) tip.hidden = true; });
      rowsBox.addEventListener("click", (e) => {
        if (drag && drag.moved) return;
        const row = e.target.closest(".rt-row");
        if (!row) return;
        const item = flat[Number(row.dataset.i)];
        st.focus = Number(row.dataset.i);
        if (item && item.depth === 0 && item.r.sites.length) toggle(item.r);
        else { paint(); const f = rowsBox.querySelector('[data-i="' + st.focus + '"]'); if (f) f.focus({ preventScroll: true }); }
      });
      const trackOf = () => rowsBox.querySelector(".rt-track") || axis.querySelector(".rt-axis-track");
      const timeAt = (clientX) => {
        const tr = trackOf().getBoundingClientRect();
        const [v0, v1] = span();
        let f = (clientX - tr.left) / Math.max(1, tr.width);
        if (rtl()) f = 1 - f;
        return v0 + Math.max(0, Math.min(1, f)) * (v1 - v0);
      };
      scroller.addEventListener("pointerdown", (e) => {
        if (e.button !== 0 || !e.target.closest(".rt-track")) return;
        drag = { x: e.clientX, v0: st.v0, moved: false, id: e.pointerId };
      });
      scroller.addEventListener("pointermove", (e) => {
        if (!drag) return;
        const dx = e.clientX - drag.x;
        if (!drag.moved && Math.abs(dx) < 4) return;
        if (!drag.moved) { drag.moved = true; try { scroller.setPointerCapture(drag.id); } catch (x) { /* ignore */ } box.classList.add("dragging"); tip.hidden = true; }
        const [v0, v1] = span();
        const w = v1 - v0, tr = trackOf().getBoundingClientRect();
        const dt = -(dx / Math.max(1, tr.width)) * w * (rtl() ? -1 : 1);
        const n0 = Math.max(0, Math.min(D.t1 - w, drag.v0 + dt));
        st.v0 = n0; st.v1 = n0 + w;
        later();
      });
      const endDrag = () => { if (drag) { box.classList.remove("dragging"); setTimeout(() => { drag = null; }, 0); } };
      scroller.addEventListener("pointerup", endDrag);
      scroller.addEventListener("pointercancel", endDrag);
      scroller.addEventListener("wheel", (e) => {
        if (e.ctrlKey || e.metaKey) { e.preventDefault(); zoom(e.deltaY < 0 ? 0.8 : 1.25, timeAt(e.clientX)); }
        else if (e.shiftKey) { e.preventDefault(); const [v0, v1] = span(); pan(((e.deltaY || e.deltaX) / 400) * (v1 - v0)); }
      }, { passive: false });
      scroller.addEventListener("scroll", () => { st.scroll = scroller.scrollTop; tip.hidden = true; later(); });

      // ---- keyboard
      box.addEventListener("keydown", (e) => {
        if (e.ctrlKey || e.metaKey || e.altKey) return;
        const k = e.key;
        const onRow = e.target.classList && e.target.classList.contains("rt-row");
        const [v0, v1] = span();
        if (k === "+" || k === "=") { e.preventDefault(); zoom(0.5); }
        else if (k === "-" || k === "_") { e.preventDefault(); zoom(2); }
        else if (k === "0") { e.preventDefault(); fit(); }
        else if (k === "ArrowLeft" || k === "ArrowRight") { e.preventDefault(); pan((k === "ArrowRight" ? 1 : -1) * (rtl() ? -1 : 1) * (v1 - v0) * 0.2); }
        else if (k === "ArrowDown") { e.preventDefault(); focusRow(onRow ? st.focus + 1 : st.focus); }
        else if (k === "ArrowUp") { e.preventDefault(); focusRow(onRow ? st.focus - 1 : st.focus); }
        else if (k === "Home") { e.preventDefault(); focusRow(0); }
        else if (k === "End") { e.preventDefault(); focusRow(flat.length - 1); }
        else if (k === "PageDown" || k === "PageUp") { e.preventDefault(); const n = Math.max(1, Math.floor(scroller.clientHeight / ROW) - 1); focusRow(st.focus + (k === "PageDown" ? n : -n)); }
        else if ((k === "Enter" || k === " ") && onRow) {
          const item = flat[st.focus];
          if (item && item.depth === 0 && item.r.sites.length) { e.preventDefault(); toggle(item.r); }
          else if (item && item.depth === 1 && k === "Enter") { e.preventDefault(); const p = flat.findIndex((x) => x.r === item.parent); focusRow(p); }
        }
        else if (k === "Escape" && !tip.hidden) { e.stopPropagation(); tip.hidden = true; }
      });
      box.addEventListener("focusin", (e) => {
        if (e.target.classList.contains("rt-row")) { st.focus = Number(e.target.dataset.i); rowsBox.querySelectorAll(".rt-row").forEach((x) => { x.tabIndex = x === e.target ? 0 : -1; }); showTip(st.focus, e.target); }
      });
      box.addEventListener("focusout", (e) => { if (!box.contains(e.relatedTarget)) tip.hidden = true; });
      const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(later) : null;
      if (ro) ro.observe(box);

      zin.onclick = () => zoom(0.5);
      zout.onclick = () => zoom(2);
      zfit.onclick = fit;
      const restore = st.scroll;
      return {
        el: box,
        update(nd) { D = nd; paint(); if (restore && !scroller.dataset.restored) { scroller.dataset.restored = "1"; scroller.scrollTop = restore; } },
        destroy() { if (ro) ro.disconnect(); },
      };
    }

    // ------------------------------------------------------------ the table
    function table(D) {
      const at = (t) => rel(t);
      const outCell = (r) => el("span", { class: "rt-tcell o-" + r.outcome }, UI.icon(OUT[r.outcome].icon), el("span", { text: OUT[r.outcome].label }));
      const parts = [K.panel("Collectors", "pulse", K.opts({ count: D.rows.length }), K.table([
        { label: "Collector", get: (r) => nameOf(r) },
        { label: "Started", get: (r) => at(r.start), sort: (r) => r.start, cls: "num" },
        { label: "Ended", get: (r) => at(r.end), sort: (r) => r.end, cls: "num" },
        { label: "Duration", get: (r) => secs(r.end - r.start), sort: (r) => r.end - r.start, cls: "num" },
        { label: "Outcome", get: (r) => OUT[r.outcome].label, cell: outCell, sort: (r) => OUT[r.outcome].rank },
        { label: "Checked", get: (r) => UI.n(r.checked), sort: (r) => r.checked, cls: "num" },
        { label: "Found", get: (r) => UI.n(r.found), sort: (r) => r.found, cls: "num" },
        { label: "Errors", get: (r) => UI.n(r.errors), sort: (r) => r.errors, cls: "num" },
        { label: "Error", get: (r) => (r.error || "").split("\n")[0] },
      ], D.rows.slice().sort(SORTS[st.sort] || SORTS.start), { name: "runtime-collectors", onRow: (r) => UI.showCollector && UI.showCollector(r.name) }))];
      const sites = [];
      for (const r of D.rows) for (const x of r.sites) sites.push(Object.assign({ parent: r }, x));
      if (sites.length) {
        parts.push(K.panel("Site checks", "globe", K.opts({ count: sites.length }), K.table([
          { label: "Site", get: (x) => x.site },
          { label: "Username", get: (x) => x.user },
          { label: "Collector", get: (x) => nameOf(x.parent) },
          { label: "Started", get: (x) => at(x.start), sort: (x) => x.start, cls: "num" },
          { label: "Duration", get: (x) => secs(x.end - x.start), sort: (x) => x.end - x.start, cls: "num" },
          { label: "Outcome", get: (x) => OUT[x.outcome].label, cell: outCell, sort: (x) => OUT[x.outcome].rank },
          { label: "Account found", get: (x) => (x.hit ? "Account found" : "") },
          { label: "Second pass", get: (x) => (x.retry ? "Second pass" : "") },
        ], sites.sort(SORTS[st.sort] || SORTS.start), { name: "runtime-sites" })));
      }
      if (D.markers.length) {
        parts.push(K.panel("Stages and early leads", "clock", K.opts({ count: D.markers.length }), K.table([
          { label: "Time", get: (m) => at(m.t), sort: (m) => m.t, cls: "num" },
          { label: "What", get: (m) => m.label },
          { label: "Detail", get: (m) => m.detail || "" },
        ], D.markers, { name: "runtime-markers" })));
      }
      return el("div", { class: "rt-tables" }, ...parts);
    }

    expandAll.addEventListener("click", () => {
      const withSites = D.rows.filter((r) => r.sites.length);
      const allOpen = withSites.every((r) => st.open.has(r.key));
      for (const r of withSites) { if (allOpen) st.open.delete(r.key); else st.open.add(r.key); }
      draw();
    });
    asTable.addEventListener("click", () => { st.table = !st.table; UI.store.set("rt_table", st.table ? "1" : "0"); asTable.setAttribute("aria-pressed", String(st.table)); draw(); });

    draw();
    // the theme editor and the theme switch recolour the bars through CSS; redraw anyway so anything measured is measured again
    const onTheme = () => { if (!root.isConnected) { window.removeEventListener("argus:theme", onTheme); return; } if (chart) chart.update(D); };
    window.addEventListener("argus:theme", onTheme);
    if (D.live) live(root, () => { if (!st.table) draw(); });
  }

  /** Calls fn every second while the case is running and the section is on screen. */
  function live(root, fn) {
    const id = UI.S && UI.S.id;
    const timer = setInterval(() => {
      if (!root.isConnected || !UI.S || UI.S.id !== id) { clearInterval(timer); return; }
      fn();
      if (UI.S.state !== "running") clearInterval(timer);
    }, 1000);
  }

  UI.extendTab("evidence", [{ id: "runtime", label: "Run timeline", icon: "clock", group: "Coverage & integrity", always: true, render }], "coverage");

  // for the Node tests in _tmp/ (no DOM needed)
  UI.runTimeline = { build, flatten, SORTS };
})();
