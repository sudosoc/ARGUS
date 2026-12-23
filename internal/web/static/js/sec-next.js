"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// "What next": one ranked list that joins the four places a case says what is still open: leads found but not followed
// (Report.Offers), checks that failed for a passing reason (Report.Failures), people the resolver could not separate
// (Report.Ambiguity) and the insight actions. The order is a fixed table, so it is reproducible and each row says why it is
// where it is. Nothing runs by itself: every button that would send something opens the plan step first.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const TITLE = { domain: "Check the domain {}", ip: "Check the address {}", email: "Check the e-mail {}", username: "Check the username {}", name: "Search the name {}" };
  const TRANSIENT = new Set(["timeout", "dns", "connection", "rate_limited", "server_error", "retry_budget"]);
  const MAX = 8;

  /** The ranked list for a report. Pure: rep in, rows out ({ rank, kind, title, why, first, label, run?, links? }). */
  UI.nextSteps = function nextSteps(rep, M) {
    rep = rep || {};
    const out = [];
    const seen = new Set();
    // 1. confirmed or stated leads the run did not follow (trust is "confirmed" first, weak ones last)
    const offers = (rep.offers || []).slice().sort((a, b) => (a.trust === "weak") - (b.trust === "weak"));
    for (const o of offers) {
      const key = o.type + ":" + String(o.value).toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ rank: o.trust === "weak" ? 40 : 10, kind: "lead", title: UI.fmt(TITLE[o.type] || "Check the lead {}", o.value), why: [o.why, o.source ? UI.fmt("Source: {}", o.source) : "", o.collector ? UI.fmt("Would run: {}", o.collector) : ""].filter(Boolean).join(" · "),
        first: UI.word(o.trust === "weak" ? "A weak lead: it is listed after everything better." : "Stated by the sources themselves, so it is the cheapest way to learn more."), label: "Plan…", run: (b) => UI.followOffer(o, b) });
    }
    // 2. checks that failed for a passing reason (they usually pass on a second try)
    const fails = rep.failures || [];
    const cause = (f) => (UI.causeOf ? UI.causeOf(f) : f.cause) || "other";
    const sites = [...new Set(fails.filter((f) => f.module === "social" && TRANSIENT.has(cause(f))).map((f) => f.source))];
    const t = rep.target || {};
    if (sites.length && (t.username || t.alias)) {
      out.push({ rank: 20, kind: "retry", title: UI.fmt("Ask {} sites again that timed out or were busy", UI.n(sites.length)), why: UI.word("These failed for a passing reason, not because the site refuses. Nothing is retried that put up a wall."),
        first: UI.word("Retrying is cheap and often fills gaps in the answer."), label: "Plan…",
        run: async (b) => {
          b.disabled = true;
          const ok = await UI.confirmPlan({ username: t.username || "", alias: t.alias || "", modules: ["social"], no_pivot: true }, new Set(["social"]));
          if (!ok) { b.disabled = false; return; }
          UI.retrySites(sites, b);
        } });
    }
    const other = fails.filter((f) => f.module !== "social" && TRANSIENT.has(cause(f)));
    if (other.length) {
      out.push({ rank: 25, kind: "retry", title: other.length === 1 ? UI.word("1 check of another collector failed for a passing reason") : UI.fmt("{} checks of other collectors failed for a passing reason", UI.n(other.length)), why: UI.word("Only username sites can be asked again on their own for now. For the rest, run the search again later or open the list."),
        first: UI.word("A gap, not an answer: absence of a result is not evidence."), label: "Open the list", run: () => UI.go("evidence", "coverage") });
    }
    // 3. people the resolver could not tell apart
    const ids = (M && M.ids) || [];
    const close = ids.filter((i) => !i.weak).slice(0, 2);
    if (rep.ambiguity || (close.length === 2 && Math.abs((close[0].score || 0) - (close[1].score || 0)) < 0.1)) {
      out.push({ rank: 30, kind: "compare", title: close.length === 2 ? UI.fmt("Two candidates are close ({}% and {}%): compare them", Math.round((close[0].score || 0) * 100), Math.round((close[1].score || 0) * 100)) : UI.word("Several people match: compare them"),
        why: rep.ambiguity || UI.word("Their scores are within ten points of each other."), first: UI.word("Until this is settled, every fact below may belong to the wrong person."), label: "Compare", run: () => UI.go("identity", "profile") });
    }
    // 4. sites that refuse automated readers: the person opens them by hand, in their own browser
    const walls = fails.filter((f) => UI.BY_DESIGN && UI.BY_DESIGN.has(cause(f)) && f.url && UI.safeHref(f.url));
    const wallUrls = [...new Map(walls.map((f) => [f.url, f])).values()];
    if (wallUrls.length) {
      out.push({ rank: 50, kind: "walls", title: UI.fmt("{} sites refuse automated readers: open them by hand", UI.n(wallUrls.length)), why: UI.word("ARGUS does not get past bot checks or sign-in walls. Opening them yourself sends nothing from here."),
        first: UI.word("Only a person can read these."), label: "Show the links",
        run: () => UI.showRecord({ title: UI.word("Sites to open by hand"), kicker: UI.word("what next"), links: wallUrls.slice(0, 60).map((f) => ({ label: f.source || f.url, url: f.url, why: UI.CAUSE ? UI.CAUSE[cause(f)] : "" })) }) });
    }
    // 5. the insight actions that are not already one of the rows above
    for (const a of ((rep.insights && rep.insights.actions) || []).slice(0, 4)) {
      if (a.kind === "rerun" || a.kind === "follow" || a.kind === "resolve") continue; // covered above
      out.push({ rank: 60 + (100 - (a.priority || 0)) / 10, kind: "action", title: a.title, why: a.why || "", first: a.gain ? UI.fmt("Would improve: {}", a.gain) : "", label: "Details", run: () => UI.showAction(a) });
    }
    return out.sort((x, y) => x.rank - y.rank).slice(0, MAX);
  };

  UI.nextPanel = function nextPanel(rep, M) {
    const list = UI.nextSteps(rep, M);
    if (!list.length) return null;
    const box = el("ol", { class: "nextlist" });
    list.forEach((s, i) => {
      const b = UI.btn(s.label, { cls: "sm" + (i === 0 ? " primary" : ""), title: s.first || "" });
      b.addEventListener("click", () => Promise.resolve(s.run(b)).catch((e) => { b.disabled = false; UI.toast(e && e.message ? e.message : "Could not start"); }));
      box.append(el("li", { class: "nextrow" },
        el("span", { class: "nx-n num", text: String(i + 1) }),
        el("span", { class: "nx-main" }, el("b", { class: "nx-t", text: s.title }), s.why ? el("span", { class: "muted nx-w", text: UI.clip ? UI.clip(s.why, 220) : s.why }) : null,
          s.first ? el("small", { class: "nx-first", text: UI.fmt(i === 0 ? "Why first: {}" : "Why here: {}", s.first) }) : null),
        b));
    });
    return K.panel("What next", "list", K.opts({ count: list.length }), box, K.hint("Each button that would send something shows what will be collected, and where it goes, before anything runs."));
  };

})();
