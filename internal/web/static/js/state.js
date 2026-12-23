"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Live scan state: Server-Sent Events feed it, the views read it. Also owns
// the case header, the live collector rows, tabs and the render scheduler.
(function () {
  const { $, el } = UI;

  // Every view registers itself here: UI.views.<tab>() redraws that tab.
  UI.views = {};

  UI.EXPORTS = [
    ["json", "JSON", "Full machine-readable report with integrity digest", "json"],
    ["csv", "CSV", "Spreadsheet-friendly list of findings", "csv"],
    ["txt", "TXT", "Human-readable report", "txt"],
    ["html", "HTML", "Self-contained report with photos; open it and print to PDF", "html"],
    ["pdf", "PDF", "PDF report (needs Chrome, Chromium or Edge on the machine running SUDOSOC ARGUS)", "pdf"],
    ["entities", "Entities CSV", "Every discovered entity (e-mail, domain, username…) as CSV", "csv"],
    ["graphml", "GraphML", "Entity graph for Gephi / yEd / Maltego", "graphml"],
    ["stix", "STIX 2.1", "STIX 2.1 bundle for threat-intel platforms", "json"],
    ["misp", "MISP", "MISP event JSON", "json"],
    ["spiderfoot", "SpiderFoot", "SpiderFoot CSV layout", "csv"],
    ["maltego", "Maltego", "CSV for Maltego's Import Graph from Table", "csv"],
    ["md", "Markdown", "Markdown notes for Obsidian / Logseq", "md"],
    ["sql", "SQLite script", "SQL script that builds a SQLite database of the findings", "sql"],
    ["evidence", "Evidence package", "Accounts, correlations, relations, posts and every page read with its time, status and SHA-256", "json"],
    ["accounts", "Accounts (CSV)", "One row per public account with its card, links, activity, changes and correlations", "csv"],
    ["timeline", "Timeline (CSV)", "Dated facts in the layout Timesketch imports", "csv"],
    ["brief", "One-page brief (PDF)", "Executive summary: brief, top actions and key evidence on one page (needs a local browser)", "pdf"],
  ];

  UI.newState = (id) => ({
    id, es: null, findings: [], entities: new Map(), target: {}, report: null, progress: {}, live: {}, state: "running",
    identities: [], ambiguity: "", sameName: 0, created: Date.now(),
    mod: new Map(), // collector -> {n, hit, err}: live counters
    cat: new Map(), // category -> n
    errs: 0, modT: {}, rev: 0, // rev bumps whenever findings change (cache key for the findings view)
  });

  // ------------------------------------------------------------ scan lifecycle
  UI.openScan = function openScan(id) {
    if (UI.S && UI.S.es) UI.S.es.close();
    UI.clearBanner("stream");
    const S = (UI.S = UI.newState(id));
    UI.session.set("last", id);
    UI.store.set("last_case", id); // Settings > General > On start: "the case open last time"
    try { localStorage.removeItem("argus_last_case_file"); } catch (e) { /* ignore */ }
    UI.closeDrawer();
    $("empty").hidden = true;
    $("run").hidden = false;
    $("exportBtn").disabled = true;
    $("bars").replaceChildren();
    $("caseTitle").textContent = "Investigation " + id;
    $("targetChips").replaceChildren();
    UI.setState("running");
    UI.resetViews();
    UI.restorePos(id);
    UI.paintRun();

    UI.api("/api/scans/" + id).then((s) => {
      if (s.state === "running" && UI.notifyMarkRunning) UI.notifyMarkRunning(id); // its end is news for the notification centre
      if (s.case) UI.store.set("last_case_file", s.case); // the saved case reopens it after the server restarts
      S.target = s.target;
      S.created = Date.parse(s.created) || S.created;
      renderTargetChips();
      UI.restoreSaved();
      UI.scheduleRender();
    }).catch(() => {});

    const es = new EventSource("/api/scans/" + id + "/events");
    S.es = es;
    es.addEventListener("finding", (e) => UI.addFinding(JSON.parse(e.data)));
    es.addEventListener("progress", (e) => UI.onProgress(JSON.parse(e.data)));
    es.addEventListener("modules", (e) => { S.live = JSON.parse(e.data) || {}; UI.paintRun(); });
    es.addEventListener("identities", (e) => UI.onIdentities(JSON.parse(e.data)));
    es.addEventListener("done", (e) => { UI.onDone(JSON.parse(e.data)); es.close(); });
    es.addEventListener("open", () => UI.clearBanner("stream"));
    es.addEventListener("error", (e) => {
      if (e.data) { UI.clearBanner("stream"); UI.onFailed(JSON.parse(e.data).error); es.close(); return; }
      // otherwise a transient network error: EventSource reconnects with Last-Event-ID; say so while it does
      if (S.state === "running" && UI.S === S) UI.banner("stream", es.readyState === 2 ? "The live stream stopped. The investigation may still be running on the server." : "Live updates paused. Reconnecting…", { label: "Reconnect now", run: () => { UI.clearBanner("stream"); UI.openScan(S.id); } });
    });
    UI.refreshHistory();
  };

  UI.setState = function setState(s) {
    if (UI.S) UI.S.state = s;
    const b = $("state");
    b.className = "state-badge s-" + s;
    b.replaceChildren(UI.icon(s === "running" ? "pulse" : s === "done" ? "check" : "alert"), el("span", { text: s }));
    $("cancelBtn").hidden = s !== "running";
    $("exportBtn").disabled = s === "running" || s === "failed";
    UI.updatePill();
  };

  // what each typed field is, for the right-click menu on the case header (entmenu.js)
  const TARGET_ENT = { full_name: "name", username: "username", alias: "username", email: "email", phone: "phone", domain: "domain", ip: "ip", asn: "asn", wallet: "wallet", company: "organisation", location: "location" };
  function renderTargetChips() {
    const t = UI.S.target || {};
    const box = $("targetChips");
    box.replaceChildren();
    const labels = { full_name: "name", username: "user", alias: "alias", email: "email", phone: "phone", domain: "domain", ip: "ip", asn: "asn", wallet: "wallet", company: "company", location: "place", coords: "coords" };
    for (const [k, lab] of Object.entries(labels)) {
      if (!t[k]) continue;
      const chip = el("span", { class: "chip strong" }, el("span", { class: "k", text: lab }), el("span", { text: t[k] }));
      if (TARGET_ENT[k] && UI.tagEntity) { chip.tabIndex = 0; UI.tagEntity(chip, k === "domain" ? UI.guessType(t[k]) : TARGET_ENT[k], t[k]); }
      box.append(chip);
    }
    if (t.date_from) box.append(el("span", { class: "chip strong" }, el("span", { class: "k", text: "period" }), el("span", { text: t.date_to && t.date_to !== t.date_from ? t.date_from + " → " + t.date_to : t.date_from })));
    if (t.files && t.files.length) box.append(el("span", { class: "chip strong" }, el("span", { class: "k", text: "files" }), el("span", { text: String(t.files.length) })));
    const label = UI.targetLabel(t);
    if (label) $("caseTitle").textContent = label;
  }

  UI.addFinding = function addFinding(f) {
    const S = UI.S;
    S.findings.push(f);
    S.rev++;
    const m = S.mod.get(f.module) || { n: 0, hit: 0, err: 0 };
    m.n++;
    if (f.status === "found" || f.status === "uncertain") m.hit++;
    if (f.status === "error") { m.err++; S.errs++; }
    S.mod.set(f.module, m);
    const c = f.category || "other";
    S.cat.set(c, (S.cat.get(c) || 0) + 1);
    for (const e of f.entities || []) {
      const key = e.type + ":" + e.value.toLowerCase();
      const have = S.entities.get(key);
      if (!have) S.entities.set(key, { ...e, findings: [f] });
      else { have.strong = have.strong || e.strong; have.findings.push(f); }
    }
    UI.scheduleRender();
  };

  // The server sends an empty list as null; make every list an array so views can index it freely.
  const LISTS = ["matched", "reasons", "conflicts", "names", "headlines", "employers", "locations", "education", "interests", "emails", "phones", "usernames", "websites", "photos", "documents", "records", "merges"];
  UI.normIdentities = (ids) => (ids || []).map((i) => { for (const k of LISTS) if (!Array.isArray(i[k])) i[k] = []; return i; });

  UI.onIdentities = function onIdentities(d) {
    const S = UI.S;
    S.identities = UI.normIdentities(d.identities);
    S.ambiguity = d.ambiguity || "";
    S.sameName = d.same_name || 0;
    UI.scheduleRender();
  };

  UI.onProgress = function onProgress(p) {
    const S = UI.S;
    S.progress = p;
    const now = Date.now();
    for (const [mod, [done, total]] of Object.entries(p)) {
      const t = S.modT[mod] || (S.modT[mod] = { start: now, end: 0 });
      if (!t.end && total > 0 && done >= total) t.end = now;
    }
    UI.paintRun();
  };

  UI.onDone = function onDone(rep) {
    const S = UI.S;
    UI.clearBanner("stream");
    S.report = rep;
    S.target = rep.target || S.target;
    if (rep.identities) { S.identities = UI.normIdentities(rep.identities); S.ambiguity = rep.ambiguity || ""; }
    // Authoritative per-collector durations replace the client-side stopwatch.
    S.dur = {};
    for (const m of rep.modules || []) S.dur[m.name] = (S.dur[m.name] || 0) + (m.duration_ms || 0);
    UI.setState(rep.interrupted ? "cancelled" : "done");
    renderTargetChips();
    UI.paintRun();
    UI.scheduleRender(true);
    if (UI.notifyRunDone) UI.notifyRunDone(S, rep); // only for a run this browser saw running, not a reopened case
    UI.refreshHistory();
  };

  UI.onFailed = function onFailed(msg) {
    UI.S.failMsg = msg;
    UI.setState("failed");
    UI.paintRun();
    if (UI.notifyRunFailed) UI.notifyRunFailed(UI.S, msg);
    UI.refreshHistory();
  };

  /** One definition of the run's gaps, used by the header, the Evidence badge, the Summary and the coverage page:
   * real = checks that failed for a reason worth retrying or fixing; byDesign = walls the site put up on purpose (never worked around);
   * dead = definitions whose site no longer exists; all = every check that gave no answer. */
  UI.gapSummary = () => {
    const S = UI.S, r = S && S.report;
    if (!r) return { real: S ? S.errs : 0, byDesign: 0, dead: 0, all: S ? S.errs : 0 };
    const all = (r.failures || []).length, c = r.coverage;
    return c ? { real: c.real, byDesign: c.by_design, dead: c.dead || 0, all } : { real: all, byDesign: 0, dead: 0, all };
  };
  UI.gapCount = () => {
    const S = UI.S;
    if (!S) return 0;
    if (S.report) return S.report.coverage ? S.report.coverage.real : (S.report.failures || []).length; // walls put up on purpose are not gaps of the run
    return S.errs;
  };

  // ------------------------------------------------------- live collector rows
  // Rows are keyed by collector and updated in place, so nothing jumps while
  // results stream in. Collectors are listed in the fixed MODULE_ORDER.
  UI.paintRun = function paintRun() {
    const S = UI.S;
    if (!S) return;
    const bars = $("bars");
    const names = [...new Set([...Object.keys(S.progress), ...S.mod.keys(), ...Object.keys(S.live || {})])].sort((a, b) => UI.modRank(a) - UI.modRank(b) || a.localeCompare(b));
    let sum = 0, nTracked = 0, finished = 0;
    const now = Date.now();
    for (const mod of names) {
      const [done, total] = S.progress[mod] || [0, 0];
      const cnt = S.mod.get(mod) || { n: 0, hit: 0, err: 0 };
      let row = bars.querySelector('[data-mod="' + CSS.escape(mod) + '"]');
      if (!row) {
        row = el("div", { class: "crow", "data-mod": mod, role: "listitem" },
          el("span", { class: "c-ico" }), el("span", { class: "c-name" }, el("span", { class: "c-n", text: mod }), el("small", { class: "c-now" })),
          el("span", { class: "meter" }, el("span", { class: "meter-fill" })),
          el("span", { class: "c-prog num" }), el("span", { class: "c-hit num" }), el("span", { class: "c-err num" }), el("span", { class: "c-time num" }));
        bars.append(row);
        // keep fixed collector order even when a new one appears late
        [...bars.children].sort((a, b) => UI.modRank(a.dataset.mod) - UI.modRank(b.dataset.mod) || a.dataset.mod.localeCompare(b.dataset.mod)).forEach((r) => bars.append(r));
      }
      const frac = total > 0 ? Math.min(1, done / total) : 0;
      const isDone = total > 0 && done >= total;
      const t = S.modT[mod];
      const stopped = S.state !== "running";
      const lv = S.live[mod];
      // a collector the saved report lists as run produced its results, even when the case was stopped or reopened (no live progress)
      const ran = S.dur && S.dur[mod] != null;
      let state = isDone || (stopped && (S.state === "done" || ran)) ? "done" : stopped ? "idle" : "run";
      if (lv && !stopped) state = lv.state === "done" ? "done" : lv.state === "failed" ? "fail" : lv.state === "waiting" ? "wait" : "run";
      row.className = "crow st-" + state + (cnt.err ? " has-err" : "");
      const nowEl = row.querySelector(".c-now");
      let now = "";
      const left = lv && lv.phase_until && Date.parse(lv.phase_until) > 0 ? Math.max(0, Math.ceil((Date.parse(lv.phase_until) - Date.now()) / 1000)) : 0;
      if (lv && state === "run" && lv.phase === "retry") now = "retrying " + lv.phase_n + " slow sites (timeout in " + left + "s)";
      else if (lv && state === "run" && lv.phase === "finish") now = "finishing";
      else if (lv && state === "run" && lv.phase === "scan" && lv.now) now = "scan · checking " + lv.now;
      else if (lv && state === "run") now = lv.now ? "checking " + lv.now : total > 0 ? "working · " + done + " of " + total + " done" : Date.now() - (Date.parse(lv.started) || Date.now()) > 4000 ? "working…" : "starting…";
      else if (state === "wait") now = "waiting to start";
      else if (state === "fail") now = "stopped: " + (lv.error || "error");
      else if (state === "done" && lv) now = "finished";
      nowEl.textContent = now;
      nowEl.title = now;
      row.querySelector(".c-ico").replaceChildren(UI.icon(state === "done" ? "check" : state === "run" ? "pulse" : state === "fail" ? "alert" : "circle"));
      row.querySelector(".meter-fill").style.width = Math.round((state === "done" && (S.state === "done" || ran) ? 1 : frac) * 100) + "%";
      row.querySelector(".c-prog").textContent = total ? done + "/" + total : "·";
      row.querySelector(".c-hit").textContent = cnt.hit + " hit" + (cnt.hit === 1 ? "" : "s");
      const errEl = row.querySelector(".c-err");
      errEl.textContent = cnt.err ? cnt.err + " err" : "";
      errEl.title = cnt.err ? "checks that could not complete" : "";
      const lms = lv && Date.parse(lv.started) > 0 ? (Date.parse(lv.ended) > 0 ? Date.parse(lv.ended) : Date.now()) - Date.parse(lv.started) : 0;
      const ms = S.dur && S.dur[mod] != null ? S.dur[mod] : lms || (t ? (t.end || Date.now()) - t.start : 0);
      row.querySelector(".c-time").textContent = ms ? UI.dur(ms) : "";
      sum += state === "done" && (S.state === "done" || ran) ? 1 : frac;
      nTracked++;
      if (isDone || S.state === "done" || (stopped && ran)) finished++;
    }
    const overall = S.state === "done" ? 1 : nTracked ? sum / nTracked : 0;
    $("overallFill").style.width = Math.round(overall * 100) + "%";
    const gaps = UI.gapCount();
    const word = { running: "Collecting", done: "Complete", cancelled: "Stopped", failed: "Failed" }[S.state];
    // a rough time left: elapsed time scaled by the share still to do. It needs a few seconds of progress to mean anything,
    // and collectors that do not know their total (a search that discovers more work) can make it grow, so it is only a guide.
    let left = "";
    const spent = Date.now() - S.created;
    if (S.state === "running" && overall >= 0.08 && overall < 0.995 && spent > 5000) {
      const est = Math.round((spent * (1 - overall)) / overall);
      S.eta = S.eta ? Math.round(S.eta * 0.7 + est * 0.3) : est; // smoothed, so the figure does not jump
      left = UI.dur(S.eta);
    }
    $("overallText").textContent = S.state === "failed" ? "Failed: " + (S.failMsg || "unknown error")
      : `${word} · ${finished}/${nTracked || "…"} collectors · ${UI.n(S.findings.length)} findings · ${UI.n(S.entities.size)} entities`;
    $("etaText").textContent = left ? (UI.tr ? UI.tr("about") : "about") + " " + left + " " + (UI.tr ? UI.tr("left") : "left") : "";
    const pctNow = Math.round(overall * 100);
    const track = $("overallFill").parentElement;
    track.setAttribute("role", "progressbar"); track.setAttribute("aria-valuemin", "0"); track.setAttribute("aria-valuemax", "100"); track.setAttribute("aria-label", "Overall progress");
    track.setAttribute("aria-valuenow", String(pctNow));
    // the browser tab shows progress, so a long run can be left in the background
    document.title = document.title.replace(/^(\(\d+%\)|✓) /, "");
    if (S.state === "running") document.title = "(" + pctNow + "%) " + document.title;
    else if (S.state === "done") document.title = "✓ " + document.title;
    const gp = $("gapPill");
    gp.hidden = gaps === 0;
    if (!gp.dataset.wired) { // the badge is a shortcut to the page that explains the gaps
      gp.dataset.wired = "1";
      gp.addEventListener("click", () => UI.go("evidence", "coverage"));
    }
    gp.replaceChildren(UI.icon("alert"), el("span", { text: UI.n(gaps) + (gaps === 1 ? " coverage gap" : " coverage gaps") }));
    $("elapsed").textContent = UI.dur((S.report ? Date.parse(S.report.finished_at) - Date.parse(S.report.started_at) : now - S.created) || 0);
    // Collapsed by default once finished, unless the analyst chose otherwise.
    const pref = UI.store.get("live", "auto");
    const open = pref === "open" || (pref === "auto" && S.state === "running");
    $("livePanel").hidden = !open;
    $("liveToggle").setAttribute("aria-expanded", String(open));
    UI.updatePill();
  };
  setInterval(() => { if (UI.S && UI.S.state === "running") UI.paintRun(); }, 1000);

  // Tabs and sections are handled by nav.js (two-level navigation).

  // Rendering is debounced while findings stream in; explicit actions render now.
  UI.scheduleRender = (() => {
    let timer = null;
    return function schedule(now) {
      if (now) { clearTimeout(timer); timer = null; UI.render(); return; }
      if (timer) return;
      timer = setTimeout(() => { timer = null; UI.render(); }, 450);
    };
  })();

  UI.render = function render() {
    const S = UI.S;
    if (!S) return;
    UI.paintRun();
    UI.navRender();
  };

  // ------------------------------------------------------------------ photos
  UI.imgSrc = (u) => "/api/img?u=" + encodeURIComponent(u);

  // Pictures are fetched through /api/img, and a browser allows only six connections to this page at once.
  // A few slow third-party hosts could hold all six and leave Stop, opening a case and the live stream waiting
  // behind them. So pictures load two at a time, the same picture is fetched once however many times it is
  // drawn, and a picture that failed is not retried for a few minutes.
  const IQ = { active: 0, max: 2, waiting: [], byUrl: new Map() };
  const RETRY_MS = 5 * 60 * 1000;
  function pumpImages() {
    while (IQ.active < IQ.max && IQ.waiting.length) {
      const e = IQ.waiting.shift();
      e.started = true;
      IQ.active++;
      let released = false;
      const release = (ok) => {
        if (released) return;
        released = true;
        IQ.active--;
        e.done = true; e.ok = ok; e.at = Date.now();
        for (const im of e.imgs.slice(1)) settle(e, im);
        e.imgs = []; // a finished entry keeps no element: later requests settle from the cache
        pumpImages();
      };
      const lead = e.imgs[0];
      lead.addEventListener("load", () => release(true), { once: true });
      lead.addEventListener("error", () => release(false), { once: true });
      setTimeout(() => release(false), 30000); // never hold a slot for longer than the server's own timeout
      lead.src = UI.imgSrc(e.url);
    }
  }
  function settle(e, im) {
    if (e.ok) im.src = UI.imgSrc(e.url); // already downloaded: served from the browser cache
    else im.dispatchEvent(new Event("error"));
  }
  /** Load a picture into img through the queue. first = the person asked for it (a drawer), so it goes to the front. */
  UI.queueImg = function queueImg(img, url, first) {
    let e = IQ.byUrl.get(url);
    if (e && e.done && !e.ok && Date.now() - e.at > RETRY_MS) { IQ.byUrl.delete(url); e = null; }
    if (!e) {
      e = { url, imgs: [img], started: false, done: false, ok: false, at: 0 };
      IQ.byUrl.set(url, e);
      if (first) IQ.waiting.unshift(e); else IQ.waiting.push(e);
      setTimeout(pumpImages, 0);
      return img;
    }
    if (e.done) setTimeout(() => settle(e, img), 0);
    else e.imgs.push(img);
    if (!e.done && first && !e.started) { IQ.waiting.splice(IQ.waiting.indexOf(e), 1); IQ.waiting.unshift(e); }
    return img;
  };

  // Pictures found so far: live from image entities, enriched with size / hash /
  // "same picture" group / EXIF once the final report is in.
  UI.photoList = function photoList() {
    const S = UI.S;
    if (!S) return [];
    const rep = new Map(((S.report && S.report.photos) || []).map((p) => [p.url, p]));
    const out = [];
    for (const e of S.entities.values()) {
      if (e.type !== "image") continue;
      const r = rep.get(e.value) || {};
      const sources = (e.findings || []).map((f) => f.source);
      out.push({
        url: e.value, sources: r.sources && r.sources.length ? r.sources : sources, group: r.group || 0, width: r.width, height: r.height,
        bytes: r.bytes, sha256: r.sha256, dhash: r.dhash, error: r.error, gps: r.gps, taken: r.taken, camera: r.camera, meta: r.meta, brand: r.brand,
      });
    }
    out.sort((a, b) => (b.group > 0) - (a.group > 0) || a.group - b.group || (a.error ? 1 : 0) - (b.error ? 1 : 0));
    return out;
  };

  // Fill the case form from a candidate identity and run again: the way to turn
  // "several people match" into one confident answer.
  UI.refine = function refine(id) {
    const first = (facts) => (facts && facts[0] ? facts[0].value : "");
    const set = (name, value) => { const f = $("f_" + name); if (f && value) f.value = value; };
    set("full_name", first(id.names));
    set("location", first(id.locations));
    set("company", first(id.employers));
    set("email", first(id.emails));
    set("username", (id.usernames || []).map((u) => u.value.split(":")[1]).find(Boolean));
    set("domain", (id.websites || []).map((w) => w.value)[0]);
    UI.showPanel(true);
    UI.panelTab("new");
    UI.showFormError("");
    $("form").dispatchEvent(new Event("input", { bubbles: true }));
    $("startBtn").focus();
    UI.toast("Form filled from this person: review and start");
  };

  UI.resetViews = function resetViews() {
    document.querySelectorAll(".tabpanel").forEach((p) => p.replaceChildren());
    // the graph panel owns static controls; its view re-creates its own content
    for (const fn of UI.resetHooks || []) fn();
  };
  UI.resetHooks = [];

  // ----------------------------------------------------------------- wiring
  // Stop asks twice: the first click arms the button for a few seconds, the second one stops. What was found so far is kept.
  let armTimer = 0;
  const stopLabel = () => $("cancelBtn").querySelector("span");
  const disarm = () => { clearTimeout(armTimer); armTimer = 0; $("cancelBtn").classList.remove("armed"); stopLabel().textContent = UI.tr ? UI.tr("Stop") : "Stop"; };
  $("cancelBtn").addEventListener("click", async () => {
    if (!UI.S) return;
    const b = $("cancelBtn");
    if (!armTimer) {
      b.classList.add("armed");
      stopLabel().textContent = UI.tr ? UI.tr("Click again to stop") : "Click again to stop";
      UI.toast("Stopping keeps everything found so far in the case. Click Stop again to confirm.");
      armTimer = setTimeout(disarm, 5000);
      return;
    }
    disarm();
    b.disabled = true;
    try { await UI.api("/api/scans/" + UI.S.id + "/cancel", { method: "POST", body: "{}" }); UI.toast("Stopping collectors… what was found so far is kept."); } catch (e) { UI.toast("Could not stop: " + e.message + ". Try again."); b.disabled = false; }
  });
  $("liveToggle").addEventListener("click", () => {
    const open = $("livePanel").hidden;
    UI.store.set("live", open ? "open" : "closed");
    UI.paintRun();
  });
  $("exportBtn").addEventListener("click", () => {
    if (!UI.S || $("exportBtn").disabled) return;
    const list = el("div", { class: "menu", role: "menu" });
    for (const [fmt, label, title, ext] of UI.EXPORTS) {
      const item = el("a", { class: "menu-item", role: "menuitem", href: `/api/scans/${UI.S.id}/export?format=${fmt}`, download: "", title },
        UI.icon("download"), el("span", { text: label }), el("span", { class: "menu-sub", text: "." + ext }));
      item.addEventListener("click", () => UI.exportLog && UI.exportLog.add(fmt, label));
      list.append(item);
    }
    UI.popover($("exportBtn"), list, { alignRight: true, role: "menu" });
  });
})();
