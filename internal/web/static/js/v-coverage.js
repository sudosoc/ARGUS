"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Coverage & integrity tab: what ran, what could not, what to open by hand,
// how the run was configured and the digest that proves the data was not edited.
(function () {
  const { $, el } = UI;

  const stat = (n, l, warn) => el("div", { class: "kpi static" + (warn ? " warn" : "") }, el("span", { class: "n num", text: UI.n(n) }), el("span", { class: "l", text: l }));

  // the site a failed check was reading, without the name of the collector's view of it
  const siteOf = (f) => (f.source || f.module || "unknown").replace(/ (profile card|public posts|posts|channel)$/i, "");

  // what stopped a check: the cause the engine recorded, else read from the text (reports from before causes were recorded)
  const CAUSE = { timeout: "timed out", dns: "name did not resolve", tls: "certificate / TLS error", connection: "connection failed", rate_limited: "rate limited",
    forbidden: "refused (403)", server_error: "site error (5xx)", bot_check: "bot check", sign_in: "sign-in wall", dead_definition: "dead definition", retry_budget: "retry budget exhausted", other: "other error" };
  const BY_DESIGN = new Set(["bot_check", "sign_in", "forbidden"]); // the site refuses automated readers: not a failure, and never worked around
  const TRANSIENT = new Set(["timeout", "dns", "connection", "rate_limited", "server_error", "retry_budget"]);
  // shared with the notification centre and the run timeline, so a cause reads the same everywhere
  UI.CAUSE = CAUSE;
  UI.BY_DESIGN = BY_DESIGN;
  UI.causeOf = (f) => causeOf(f);
  function causeOf(f) {
    if (f.cause) return f.cause;
    const k = kindOf(f.error);
    return { "sign-in wall": "sign_in", "rate limited": "rate_limited", blocked: "forbidden", unreachable: "connection" }[k] || "other";
  }

  function kindOf(error) {
    const e = (error || "").toLowerCase();
    if (/sign-in|sign in|without an account/.test(e)) return "sign-in wall";
    if (/too many requests|rate.?limit|429/.test(e)) return "rate limited";
    if (/refused|blocked|bot check|http (400|401|403|451|999)/.test(e)) return "blocked";
    if (/could not be reached|timeout|timed out|no such host|connection/.test(e)) return "unreachable";
    return "other error";
  }

  function tally(list) {
    const n = {};
    for (const f of list) { const k = CAUSE[causeOf(f)]; n[k] = (n[k] || 0) + 1; }
    return Object.entries(n).sort((a, b) => b[1] - a[1]).map(([k, c]) => `${UI.tr ? UI.tr(k) : k}: ${c}`).join(" · ");
  }

  // built when opened, so thousands of rows stay fast
  function lazyDetails(summary, build) {
    const det = el("details", { class: "gap" }, el("summary", {}, UI.icon("chevron", "caret"), ...summary));
    det.addEventListener("toggle", () => {
      if (!det.open || det.dataset.built) return;
      det.dataset.built = "1";
      det.append(...build());
    });
    return det;
  }

  // The log of the automatic following: every lead followed or held back, with its reason and what it produced.
  UI.discoveryPanel = function discoveryPanel(rep) {
    const d = rep && rep.discovery;
    if (!d || !(d.steps || []).length) return null;
    const K = UI.kit;
    const label = { followed: "Followed", held: "Waiting for approval", skipped: "Skipped", stopped: "Stopped", retracted: "Followed early, then kept apart", enriched: "Read early" };
    const actionOf = (s) => (s.early && s.action === "followed" ? "Followed during the first pass" : label[s.action] || s.action);
    return el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("graph"), "Discovery log", el("span", { class: "count", text: String(d.steps.length) })),
      el("p", { class: "hint", text: d.mode === "adaptive" ? "Automatic discovery: rounds continued while they produced new evidence, up to the depth limit. Unconfirmed leads were not followed without your approval." : "Fixed number of rounds. Each lead below was followed or held back for the reason shown." }),
      K.stats([[d.rounds, "rounds"], [d.followed, "leads followed"], [d.held, "waiting for approval", { warn: d.held > 0 }], d.skipped ? [d.skipped, "skipped (generated handles)"] : null, [d.new_entities, "new entities"], d.early ? [d.early, "followed during the first pass"] : null, d.retracted ? [d.retracted, "kept apart after the first pass", { warn: true }] : null, d.max_depth ? [d.max_depth, "most rounds allowed"] : null, d.budget ? [d.budget, "time budget"] : null]),
      d.stopped ? el("p", { class: "hint", text: "Ended: " + d.stopped }) : null,
      K.table([
        { label: "Round", get: (s) => s.round, cls: "num" },
        { label: "Action", get: actionOf },
        { label: "Lead", get: (s) => (s.type ? s.type + ": " : "") + (s.value || "") , cls: "mono" },
        { label: "Source", get: (s) => s.source || "" },
        { label: "Trust", get: (s) => s.trust || "" },
        { label: "Why", get: (s) => s.reason },
        { label: "Results", get: (s) => (s.action === "followed" ? s.findings + " found, " + s.entities + " new" : ""), cls: "num" },
      ], d.steps, { page: 30, name: "discovery", onRow: (st) => UI.showRecord({ title: (st.type ? st.type + ": " : "") + (st.value || st.action), kicker: "discovery · " + actionOf(st), copy: st.value,
        nums: [[st.round, "round"], [st.action === "followed" ? st.findings : "—", "findings"], [st.action === "followed" ? st.entities : "—", "new entities"]],
        rows: { action: actionOf(st), round: st.round, type: st.type, lead: st.value, "came from": st.source, trust: st.trust, reason: st.reason, "run ended": st.action === "stopped" ? d.stopped : "" },
        sections: [["Findings reached by following it", st.value ? UI.findingChips(((UI.S && UI.S.findings) || []).filter((f) => (f.via || "").toLowerCase().endsWith(":" + String(st.value).toLowerCase())), 40) : null]], noteKey: "discovery:" + st.type + ":" + st.value, raw: st }) }));
  };

  // Leads the run found and did not follow, each with the reason and a one-click "check this" that shows the plan first.
  const OFFER_GOAL = { domain: "infrastructure", ip: "infrastructure", email: "exposure", username: "identify", name: "identify" };
  const OFFER_VERB = { domain: "Check this domain", ip: "Check this address", email: "Check this e-mail", username: "Check this username", name: "Search this name" };
  /** Start a separate search for a lead the run did not follow. The plan step comes first: nothing is sent until the operator agrees. */
  UI.followOffer = async function followOffer(o, btn) {
    const body = { [o.type === "name" ? "full_name" : o.type]: o.value, modules: [], goal: OFFER_GOAL[o.type] || "everything", no_pivot: true };
    if (btn) btn.disabled = true;
    try {
      const ok = await UI.confirmPlan(body, null); // the operator sees what would be collected, and where it goes, before anything is sent
      if (!ok) { if (btn) btn.disabled = false; return; }
      const s = await UI.api("/api/scans", { method: "POST", body: JSON.stringify({ ...body, modules: ok.modules }) });
      UI.openScan(s.id);
    } catch (e) { UI.toast(e.message); if (btn) btn.disabled = false; }
  };
  UI.offersPanel = function offersPanel(rep) {
    const offers = (rep && rep.offers) || [];
    if (!offers.length) return null;
    const list = el("div", { class: "leadlist" });
    for (const o of offers) {
      const btn = el("button", { type: "button", class: "btn sm", text: OFFER_VERB[o.type] || "Check this" });
      btn.addEventListener("click", () => UI.followOffer(o, btn));
      list.append(el("div", { class: "lead" }, el("b", { class: "mono", text: o.value }), el("span", { class: "why", text: o.why }), o.source ? el("small", { class: "why" }, el("b", { text: "Source: " }), o.source) : null, o.collector ? el("small", { class: "why" }, el("b", { text: "Would be followed by: " }), o.collector) : null, btn));
    }
    return el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("external"), "Leads found but not followed", el("span", { class: "count", text: String(offers.length) })),
      el("p", { class: "hint", text: "These were found while looking, but nothing was sent to them. Each button shows what would be collected first, and starts a separate search only when you agree." }), list);
  };

  /** Ask only these username sites again (a new case). */
  UI.retrySites = async function retrySites(sites, btn) {
    const t = (UI.S && UI.S.report && UI.S.report.target) || {};
    if (btn) btn.disabled = true;
    try {
      const s = await UI.api("/api/scans", { method: "POST", body: JSON.stringify({ username: t.username || "", alias: t.alias || "", modules: ["social"], no_pivot: true, retry_sites: sites }) });
      UI.openScan(s.id);
    } catch (e) { UI.toast(e.message); if (btn) btn.disabled = false; }
  };

  function coverage(rootArg) {
    const S = UI.S, root = rootArg || $("tab-coverage");
    root.replaceChildren();
    root.append(el("div", { class: "callout warn" }, UI.icon("alert"), el("span", {}, el("b", { text: "Read this before relying on the results. " }),
      "Public sources rate-limit, block and go offline. A check that could not run is listed below as a gap: the absence of a result is not evidence that nothing exists. Re-run later, use a proxy, or check manually.")));

    const rep = S.report;
    if (!rep) {
      root.append(el("section", { class: "panel" }, el("h3", { class: "ph" }, "Collectors"),
        UI.emptyState("shield", "Coverage is reported when the investigation finishes", S.errs ? `${UI.n(S.errs)} check${S.errs === 1 ? "" : "s"} could not complete so far.` : "Per-collector results, gaps and the integrity digest appear here.")));
      return;
    }

    const mods = rep.modules || [];
    const tot = mods.reduce((a, m) => ({ checked: a.checked + (m.checked || 0), found: a.found + (m.found || 0), errors: a.errors + (m.errors || 0), ms: a.ms + (m.duration_ms || 0) }), { checked: 0, found: 0, errors: 0, ms: 0 });
    const fails = rep.failures || [];
    root.append(el("div", { class: "kpis" },
      stat(mods.length, "collector runs"), stat(tot.checked, "checks made"), stat(tot.found, "hits"), stat(rep.coverage ? rep.coverage.real : tot.errors, "real failures", (rep.coverage ? rep.coverage.real : tot.errors) > 0),
      rep.coverage && rep.coverage.checks ? stat(rep.coverage.checks, "checks (all collectors)") : null, rep.coverage ? stat(rep.coverage.by_design, "not readable by design") : null, rep.coverage && rep.coverage.dead ? stat(rep.coverage.dead, "dead definitions") : null,
      stat((rep.skipped || []).length, "not run")));

    // ---- collectors
    const table = el("table", { class: "ctable" }, el("thead", {}, el("tr", {}, ...[["Collector", ""], ["Followed lead", ""], ["Checked", "r"], ["Found", "r"], ["Errors", "r"], ["Time", "r"]].map(([h, c]) => el("th", { class: c, scope: "col", text: h })))));
    const tb = el("tbody");
    for (const m of [...mods].sort((a, b) => UI.modRank(a.name) - UI.modRank(b.name) || (a.via || "").localeCompare(b.via || ""))) {
      const bad = m.errors || m.error;
      const crow = el("tr", { class: "clickable", tabindex: "0", title: "Open the details" },
        el("td", { class: "mono", text: m.name }), el("td", { class: "mono muted", text: m.via || "—" }),
        el("td", { class: "r num", text: UI.n(m.checked) }), el("td", { class: "r num", text: UI.n(m.found) }),
        el("td", { class: "r num" + (bad ? " bad" : "") }, bad ? UI.icon("alert") : null, String(m.errors) + (m.error ? " · " + UI.clip(m.error, 80) : "")),
        el("td", { class: "r num", text: (m.duration_ms / 1000).toFixed(1) + "s" }));
      crow.addEventListener("click", () => UI.showCollector(m.name));
      crow.addEventListener("keydown", (e) => { if (e.key === "Enter") UI.showCollector(m.name); });
      tb.append(crow);
    }
    table.append(tb);
    const mp = el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("layers"), "Collectors"), el("div", { class: "tablewrap" }, table));
    {
      // one definition: a check "with no answer" is an error row here AND a gap below, whatever the cause (real, by design, dead)
      const c = rep.coverage;
      const known = new Set(mods.map((m) => m.name));
      const outside = fails.filter((f) => !known.has(f.module)).length;
      const p = el("p", { class: "hint" }, el("span", { text: `Errors in this table: ${UI.n(tot.errors)} · gaps listed below: ${UI.n(fails.length)}` }));
      if (c) p.append(" ", el("span", { text: `(${UI.n(c.real)} real, ${UI.n(c.by_design)} by design, ${UI.n(c.dead || 0)} dead definitions)` }));
      if (outside) p.append(" ", el("span", { text: `· ${UI.n(outside)} come from stages without their own row` }));
      mp.append(p);
    }
    if ((rep.skipped || []).length) mp.append(el("p", { class: "hint", text: "Not run: " + rep.skipped.join(" · ") }));
    root.append(mp);

    // ---- raw tool output: everything every tool printed, unparsed and unclipped
    const runs = rep.tool_runs || [];
    if (runs.length) {
      const total = runs.reduce((a, r) => a + (r.bytes || (r.output || "").length), 0);
      const rp = el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("file"), "Raw tool output", el("span", { class: "count", text: String(runs.length) })),
        el("p", { class: "hint", text: `The complete, unparsed output of every external tool and the full table of every username-site check (${UI.n(total)} bytes). Parsers turn it into findings; this is the original, so nothing a tool printed can be lost. It is also in the JSON report and in the .tools folder next to exported files.` }));
      for (const r of runs) {
        const det = el("details", { class: "gap rawrun" }, el("summary", {}, UI.icon("chevron", "caret"), el("span", { class: "tag mod", text: r.tool }),
          el("b", { class: "num", text: UI.n(r.bytes || (r.output || "").length) + " bytes" }),
          r.duration_ms ? el("span", { class: "muted gap-why", text: (r.duration_ms / 1000).toFixed(1) + "s" }) : null,
          r.truncated ? el("span", { class: "tag bad", text: "capture limit reached" }) : null,
          r.error ? el("span", { class: "tag bad", text: "exited with an error" }) : null));
        det.addEventListener("toggle", () => {
          if (!det.open || det.dataset.built) return;
          det.dataset.built = "1";
          const body = el("div", { class: "rawbody" });
          if (r.command) body.append(el("div", { class: "rawcmd mono", text: "$ " + r.command }));
          if (r.error) body.append(el("div", { class: "rawcmd mono bad", text: r.error }));
          body.append(el("pre", { class: "rawout mono", text: r.output || "(no output)" }));
          if (r.stderr) body.append(el("div", { class: "rawcmd muted", text: "stderr" }), el("pre", { class: "rawout mono", text: r.stderr }));
          const dl = el("button", { type: "button", class: "btn small", text: "Download .txt" });
          dl.addEventListener("click", () => {
            const blob = new Blob([(r.command ? "$ " + r.command + "\n\n" : "") + (r.output || "") + (r.stderr ? "\n\n--- stderr ---\n" + r.stderr : "")], { type: "text/plain" });
            const a = el("a", { href: URL.createObjectURL(blob), download: r.tool.replace(/[^A-Za-z0-9._-]+/g, "_") + ".txt" });
            document.body.append(a); a.click(); a.remove();
          });
          body.append(el("div", { class: "rawtools" }, UI.copyBtn(r.output || "", "output"), dl));
          det.append(body);
        });
        rp.append(det);
      }
      root.append(rp);
    }

    const wr = rep.wrapped;
    if (wr && wr.hits) {
      root.append(el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("shield"), "Hits reported by outside tools"),
        UI.kit.stats([[wr.hits, "hits reported"], [wr.verified, "verified by ARGUS"], [wr.unverified, "tool claims, not verified", { warn: wr.unverified > 0 }], [wr.sensitive, "on sensitive kinds of site"]]),
        el("p", { class: "hint", text: "A hit an outside tool reports is only a claim until ARGUS's own check agrees (a random name is not served at the same address, or the page names the handle). Unverified hits are capped at 45%, nothing is followed from them, and those on sensitive kinds of site are left out of account lists." })));
    }
    const wrappedHits = (S.findings || []).filter((f) => f.details && (f.details.verification || f.details.tool) && f.module === "syswrap");
    if (wr && wr.hits && wrappedHits.length) root.append(UI.kit.findings("Hits reported by outside tools, one by one", "shield", wrappedHits, { showModule: false, page: 25 }));
    const discP = UI.discoveryPanel(rep);
    if (discP) root.append(discP);
    const offersP = UI.offersPanel(rep);
    if (offersP) root.append(offersP);

    // ---- gaps
    const gp = el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("alert"), "Coverage gaps", el("span", { class: "count" + (fails.length ? " warn" : ""), text: String(fails.length) })));
    if (!fails.length) gp.append(el("p", { class: "hint", text: "Every check that ran completed." }));
    if (fails.length) {
      const byCause = {};
      for (const f of fails) { const c = causeOf(f); byCause[c] = (byCause[c] || 0) + 1; }
      const row = (title, keys, hint) => {
        const items = Object.entries(byCause).filter(([c]) => keys(c)).sort((a, b) => b[1] - a[1]);
        if (!items.length) return;
        const chips = el("div", { class: "chips gap-causes" }, el("b", { text: title + " (" + UI.n(items.reduce((s, [, n]) => s + n, 0)) + ")" }));
        for (const [c, n] of items) chips.append(el("span", { class: "tag " + (TRANSIENT.has(c) ? "mod" : "bad"), title: TRANSIENT.has(c) ? "Usually passes by itself: worth trying again" : hint }, UI.n(n) + " ", el("span", { text: CAUSE[c] })));
        gp.append(chips);
      };
      row("Real failures", (c) => !BY_DESIGN.has(c) && c !== "dead_definition", "The site's answer: trying again will not change it");
      row("Not readable by design", (c) => BY_DESIGN.has(c), "The site refuses automated readers. ARGUS does not get past bot checks, sign-in walls or 403 pages: open these by hand.");
      row("Dead definitions", (c) => c === "dead_definition", "The site's domain no longer exists; after two confirmed runs the definition is switched off.");
      if (byCause.tls) gp.append(el("p", { class: "hint", text: "Certificate errors are shown with their reason below. ARGUS never turns certificate checking off to get past them: the site's certificate is wrong, expired or not trusted." }));
      if (byCause.tls && !(rep.tls_hosts || []).length) gp.append(el("p", { class: "hint", text: `${UI.n(byCause.tls)} certificate errors, but no host could be named from them, so none was diagnosed. The error texts are in the list below.` }));
      if ((rep.tls_hosts || []).length) {
        const CLS = { server_misconfigured: "Server misconfigured (no intermediate certificate)", self_signed: "Self-signed", untrusted_chain: "Untrusted chain", expired: "Expired", wrong_name: "Certificate for another name", verifies: "Chain verifies now", unreachable: "Could not be probed", other: "Other" };
        gp.append(el("h4", { text: "Certificate errors by host" }), UI.kit.table([{ label: "Host", get: (h) => h.host }, { label: "Failed checks", cls: "r", get: (h) => h.count }, { label: "Diagnosis", get: (h) => CLS[h.class] || h.class }, { label: "Detail", get: (h) => h.detail || "" }, { label: "Issuer", get: (h) => h.issuer || "" }], rep.tls_hosts, { name: "tlshosts", onRow: (h) => UI.showRecord({ title: h.host, kicker: "certificate error", copy: h.host, nums: [[h.count, "failed checks", { warn: true }]], rows: { host: h.host, diagnosis: CLS[h.class] || h.class, detail: h.detail, issuer: h.issuer, "failed checks": h.count }, sections: [["Checks that failed on it", UI.kit.table([{ label: "Source", get: (f) => f.source }, { label: "Error", get: (f) => f.error }], fails.filter((f) => (f.url || "").includes(h.host) || (f.error || "").includes(h.host)), { onRow: UI.showFailure, tools: false })]], links: [{ label: "Open the site", url: "https://" + h.host, why: "ARGUS never relaxes certificate checking; open it only if you accept the risk" }], raw: h }) }));
      }
      if (byCause.dns) gp.append(el("p", { class: "hint", text: "Sites whose name did not resolve may no longer exist: their definitions can be dead. Run argus -selftest-sites to switch dead ones off." }));
      // only username-site checks that failed for a passing reason can be re-run on their own
      const sites = [...new Set(fails.filter((f) => f.module === "social" && TRANSIENT.has(causeOf(f))).map((f) => f.source))];
      const t = rep.target || {};
      if (sites.length && (t.username || t.alias)) {
        const btn = el("button", { type: "button", class: "btn", text: "Retry failed checks only (" + UI.n(sites.length) + " sites)" });
        btn.addEventListener("click", () => UI.retrySites(sites, btn));
        gp.append(el("div", { class: "gap-retry" }, btn, el("span", { class: "muted", text: "Starts a new search that asks only these sites again. Sign-in walls and bot checks are not retried." })));
      }
    }
    // one line per search (the question itself, then each followed lead); inside it a site that refused is listed once,
    // however many pages or collectors hit the same wall
    const bySearch = {};
    for (const f of fails) (bySearch[f.via || ""] = bySearch[f.via || ""] || []).push(f);
    for (const [via, list] of Object.entries(bySearch).sort((a, b) => (a[0] ? 1 : 0) - (b[0] ? 1 : 0) || b[1].length - a[1].length)) {
      gp.append(lazyDetails([el("span", { class: "tag mod", text: via ? "followed lead" : "main search" }), via ? el("span", { class: "mono", text: via }) : null,
        el("b", { class: "num", text: UI.n(list.length) }), el("span", { class: "muted gap-why", text: tally(list) })], () => {
        const bySite = {};
        for (const f of list) { const k = siteOf(f) + "\n" + CAUSE[causeOf(f)]; (bySite[k] = bySite[k] || []).push(f); }
        return Object.entries(bySite).sort((a, b) => b[1].length - a[1].length).map(([k, rows]) => {
          const [site, kind] = k.split("\n");
          return lazyDetails([el("b", { text: site }), el("span", { class: "tag bad", text: kind }),
            el("span", { class: "num", text: UI.n(rows.length) }), el("span", { class: "muted gap-why", text: UI.clip(rows[0].error || "unknown", 90) })], () => {
            const kv = el("dl", { class: "kv" });
            for (const f of rows) kv.append(el("dt", { text: f.source }), el("dd", { text: f.module + ": " + (f.error || "") + (f.detail ? " — " + f.detail : "") }));
            return [kv];
          });
        });
      }));
    }
    if (fails.length) {
      gp.append(lazyDetails([el("b", { text: "Every gap as one table" }), el("span", { class: "num", text: UI.n(fails.length) })], () => [UI.kit.table([
        { label: "Collector", get: (f) => f.module }, { label: "Source", get: (f) => f.source }, { label: "Cause", get: (f) => CAUSE[causeOf(f)] }, { label: "Error", get: (f) => f.error || "" }, { label: "Detail", get: (f) => f.detail || "" },
        { label: "Address", get: (f) => f.url || "" }, { label: "Found by following", get: (f) => f.via || "" }], fails, { onRow: UI.showFailure, name: "allgaps", page: 50 })]));
    }
    root.append(gp);

    // ---- manual leads
    const leads = rep.manual_leads || [];
    if (leads.length) {
      const lp = el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("external"), "Manual leads", el("span", { class: "count", text: String(leads.length) })),
        el("p", { class: "hint", text: "Worth opening by hand. These sources need a login, CAPTCHA or payment, so SUDOSOC ARGUS does not (and will not try to) automate them. The links are pre-filled with what you gave it." }));
      const byGroup = {};
      for (const l of leads) (byGroup[l.group] = byGroup[l.group] || []).push(l);
      for (const [g, list] of Object.entries(byGroup)) {
        const grid = el("div", { class: "leadlist" });
        for (const l of list) {
          const href = UI.safeHref(l.url);
          grid.append(el("div", { class: "lead" }, href ? el("a", { href, target: "_blank", rel: "noopener noreferrer", text: l.label }) : el("span", { text: l.label }), el("span", { class: "why", text: l.why })));
        }
        lp.append(el("div", { class: "leadgroup" }, el("h4", { text: g }), grid));
      }
      root.append(lp);
    }

    // ---- settings + integrity
    const row = el("div", { class: "two" });
    row.append(el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("sliders"), "Run settings (reproducibility)"),
      UI.kvTable(Object.assign({ started: rep.started_at, finished: rep.finished_at, "tool version": rep.version }, rep.settings || {}))));
    const integ = el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("shield"), "Integrity"));
    if (rep.integrity) {
      integ.append(UI.kvTable({ algorithm: rep.integrity.algorithm, "findings / entities": rep.integrity.findings + " / " + rep.integrity.entities }),
        el("p", { class: "hint", text: "SHA-256 of the target, entities and findings in the exported JSON. Store it with the report; any later edit changes it." }),
        el("div", { class: "digest" }, el("code", { text: rep.integrity.digest }), UI.copyBtn(rep.integrity.digest, "digest")));
    } else integ.append(el("p", { class: "hint", text: "No integrity digest was recorded for this run." }));
    row.append(integ);
    root.append(row);
  }

  UI.views.coverage = coverage;
})();
