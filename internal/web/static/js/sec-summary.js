"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Summary: the first screen of a case. One answer to "who is this, how sure are we, why, and what next", with every line
// linking to the page that holds the detail. Nothing here is computed again: it reads the resolved people, the accounts,
// the risk signals, the location summary and the insight actions that the rest of the UI already shows.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const pct = (x) => Math.round((x || 0) * 100);
  const INS = (M) => (M.rep && M.rep.insights) || null;

  const link = (text, tab, sec) => {
    const b = el("button", { type: "button", class: "btn sm", text });
    b.addEventListener("click", () => UI.go(tab, sec));
    return b;
  };

  /** Facts of the best match, split by how well they are supported: two or more independent platforms, or the person's own profile, versus one source. */
  function facts(id) {
    const confirmed = [], unverified = [];
    for (const [kind, list] of [["name", id.names], ["e-mail", id.emails], ["phone", id.phones], ["place", id.locations], ["site", id.websites], ["username", id.usernames]]) {
      for (const f of list || []) {
        const row = { kind, value: f.value, sources: f.sources || [] };
        ((f.confirmed || (f.self && (f.sources || []).length > 1)) ? confirmed : unverified).push(row);
      }
    }
    return { confirmed, unverified };
  }
  const factList = (rows, cap) => el("ul", { class: "difflist" }, ...rows.slice(0, cap).map((r) =>
    el("li", {}, el("span", { class: "tag", text: r.kind }), " ", el("b", { text: r.value }), r.sources.length ? el("span", { class: "muted", text: "  " + r.sources.slice(0, 3).join(", ") }) : null)));

  function summary(page, M) {
    const S = M.S;
    if (!S.findings.length && !(M.ids || []).length) {
      page.append(K.empty("layers", S.state === "running" ? "Collecting…" : "Nothing to summarise", S.state === "running" ? "The summary fills in as results arrive." : "This investigation produced no findings. Check Evidence & report for checks that could not run.", ""));
      return;
    }
    const I = INS(M);

    // where the best match's name was read, in the words a reader needs: self-reported, page title, commit author, or borrowed
    const nameFrom = (n) => {
      const src = (n.sources || []).join(", ") || "unknown";
      let t = "Name from: " + src;
      if (n.kind === "commit") t = "Name from: " + src + ", commit author line";
      else if (n.self) t = "Name from: " + src + ", self-reported";
      return n.note ? t + " (" + n.note + ")" : t;
    };
    // ---- best match
    const best = M.primary || (M.ids || []).find((i) => !i.weak) || null;
    if (best) {
      const level = I && I.brief ? I.brief.level : "";
      const why = [];
      if ((best.matched || []).length) why.push(`matches what you gave: ${best.matched.join(", ")}`);
      for (const r of (best.reasons || []).slice(0, 3)) why.push(r);
      page.append(K.panel("Best match", "id",
        el("div", { class: "sum-hero" }, el("b", { class: "sum-name", text: best.label || "Unnamed profile" }),
          el("span", { class: "tag" + (level && level !== "strong" ? " bad" : ""), text: `${pct(best.score)}% match to what you gave` })),
        (best.names || [])[0] ? el("p", { class: "hint", text: nameFrom(best.names[0]) }) : el("p", { class: "hint", text: "No public source of this person states a name." }),
        why.length ? el("ul", { class: "difflist" }, ...why.map((w) => el("li", { text: w }))) : null,
        (M.rep && M.rep.ambiguity) ? K.hint(M.rep.ambiguity) : null,
        el("p", { class: "hint", text: "This is how well the person fits your input. It is not proof of identity, and each account below has its own score." }),
        link("Open the full profile", "identity", "profile")));
    } else {
      page.append(K.panel("Best match", "id", el("p", { text: "No single person could be identified from the public sources that answered." }),
        K.hint("Give more to narrow it down (a full name plus a place or an e-mail domain), or open the candidates."), link("See candidates", "identity", "profile")));
    }

    // ---- facts
    if (best) {
      const f = facts(best);
      const two = el("div", { class: "grid2" });
      two.append(K.panel("Confirmed facts", "check", f.confirmed.length ? factList(f.confirmed, 8) : K.hint("Nothing is stated by two independent platforms yet.")));
      two.append(K.panel("Unverified facts", "alert", f.unverified.length ? factList(f.unverified, 8) : K.hint("None."), f.unverified.length > 8 ? K.hint(`${UI.n(f.unverified.length - 8)} more in the profile.`) : null));
      page.append(two);
    }

    // ---- accounts
    const accts = [...M.accounts].sort((a, b) => ((b.attribution == null ? -1 : b.attribution) - (a.attribution == null ? -1 : a.attribution)) || (b.confidence || 0) - (a.confidence || 0)).slice(0, 5);
    if (accts.length) {
      const list = el("div", { class: "sum-accts" });
      for (const f of accts) {
        const row = el("button", { type: "button", class: "frow2" },
          el("span", { class: "fr-main" }, el("span", { class: "fr-title", text: f.source.replace(/ profile$/i, "") }),
            el("span", { class: "fr-meta" }, el("span", { class: "tag", text: `${pct(f.confidence)}% exists` }), UI.attribution(f) ? el("span", { class: "tag attr", text: UI.attribution(f) }) : null)));
        // an account the report assembled opens its account card; anything else opens the finding
        row.addEventListener("click", () => { const acc = f.url && ((M.rep && M.rep.accounts) || []).find((x) => x.url === f.url); if (acc) UI.showAccount(acc); else UI.showFinding(f); });
        list.append(row);
      }
      page.append(K.panel("Top accounts", "at", list, el("p", { class: "hint", text: `${UI.n(M.accounts.length)} accounts in total. "Exists" says the page is there; "Belongs to the subject" says whether it is the person's.` }), link("All accounts", "accounts", "list")));
    }

    // ---- risks
    const sev = { high: 0, med: 1, info: 2 };
    const sigs = S.findings.map((f) => ({ f, s: UI.signalFor && UI.signalFor(f) })).filter((x) => x.s && x.s.sev !== "info").sort((a, b) => sev[a.s.sev] - sev[b.s.sev]);
    if (sigs.length) {
      page.append(K.panel("Key risks and exposures", "alert",
        el("ul", { class: "difflist" }, ...sigs.slice(0, 5).map((x) => el("li", {}, el("span", { class: "tag" + (x.s.sev === "high" ? " bad" : ""), text: x.s.sev === "high" ? "High" : "Medium" }), " ", el("b", { text: x.s.title }), x.s.detail ? el("span", { class: "muted", text: "  " + UI.clip(x.s.detail, 100) }) : null))),
        sigs.length > 5 ? K.hint(`${UI.n(sigs.length - 5)} more.`) : null, link("Open exposure", "exposure", "risk")));
    }

    // ---- where
    const g = M.geo;
    if (g && (g.consensus || g.timezone || g.commit_timezone)) {
      const lines = [];
      if (g.consensus) lines.push(el("p", {}, el("b", { text: g.consensus }), g.clusters && g.clusters[0] ? el("span", { class: "muted", text: `  ${pct(g.clusters[0].score)}% support` }) : null));
      if (g.timezone) lines.push(el("p", { class: "muted", text: `Time zone from activity hours: ${g.timezone.wide || !g.timezone.label ? g.timezone.range : (g.timezone.range || g.timezone.label)}` + (g.timezone.wide ? " (too wide to name one time zone)" : "") }));
      if (g.commit_timezone) lines.push(el("p", { class: "muted", text: g.commit_timezone.point ? `Time zone from commit dates: ${g.commit_timezone.label}` : "Commit dates do not agree with the activity hours (see Location)." }));
      if (g.conflict) lines.push(K.hint(g.conflict));
      page.append(K.panel("Where", "map", ...lines, link("Open location", "location", "geo")));
    }

    // ---- next
    const acts = I && I.actions ? I.actions.slice(0, 3) : [];
    if (acts.length) {
      page.append(K.panel("Do this next", "list", el("ol", { class: "difflist" }, ...acts.map((a) => el("li", {}, el("b", { text: a.title }), el("span", { class: "muted", text: "  " + a.why })))), link("All next actions", "insights", "actions")));
    }

    // ---- honesty line: what could not be checked (the same numbers as the header and the coverage page)
    const gp = UI.gapSummary();
    if (gp.all) {
      page.append(K.hint(`${UI.n(gp.real)} checks failed and could be retried or fixed; ${UI.n(gp.byDesign)} sites refuse automated readers (not worked around); ${UI.n(gp.dead)} site definitions are dead. A missing result is not evidence that nothing exists.`));
      page.append(link("What could not be checked", "evidence", "coverage"));
    }
  }

  UI.defineTab({ id: "summary", label: "Summary", icon: "layers", sections: [{ id: "main", label: "Summary", icon: "layers", always: true, render: summary }] });
})();
