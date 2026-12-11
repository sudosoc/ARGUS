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
    for (const [kind, list, key] of [["name", id.names, "names"], ["role", id.headlines, "headlines"], ["employer", id.employers, "employers"], ["e-mail", id.emails, "emails"], ["phone", id.phones, "phones"], ["place", id.locations, "locations"], ["school", id.education, "education"], ["site", id.websites, "websites"], ["username", id.usernames, "usernames"]]) {
      for (const f of list || []) {
        const row = { kind, key, f, id, value: f.value, sources: f.sources || [] };
        ((f.confirmed || (f.self && (f.sources || []).length > 1)) ? confirmed : unverified).push(row);
      }
    }
    return { confirmed, unverified };
  }
  const factList = (rows, cap) => el("div", { class: "sumlist" }, ...rows.slice(0, cap).map((r) => {
    const b = el("button", { type: "button", class: "sumrow", title: "Open the details of this fact" }, el("span", { class: "tag", text: r.kind }), el("b", { class: "sv", text: r.value }), r.sources.length ? el("span", { class: "muted ss", text: r.sources.slice(0, 3).join(", ") }) : null);
    b.addEventListener("click", () => UI.showFact(r.key, r.f, r.id));
    return b;
  }));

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
        el("div", { class: "sum-hero" }, el("b", { class: "sum-name", translate: "no", text: UI.idLabel(best) }),
          el("span", { class: "tag" + (level && level !== "strong" ? " bad" : ""), text: `${pct(best.score)}% match to what you gave` })),
        (best.names || [])[0] ? el("p", { class: "hint", text: nameFrom(best.names[0]) }) : el("p", { class: "hint", text: "No public source of this person states a name." }),
        why.length ? el("ul", { class: "plain" }, ...why.map((w) => el("li", { text: w }))) : null,
        (M.rep && M.rep.ambiguity) ? K.hint(M.rep.ambiguity) : null,
        el("p", { class: "hint", text: "This is how well the person fits your input. It is not proof of identity, and each account below has its own score." }),
        el("div", { class: "actions" }, link("Open the full profile", "identity", "profile"), (() => { const b = el("button", { type: "button", class: "btn sm", text: "All details" }); b.addEventListener("click", () => UI.showIdentity(best)); return b; })())));
    } else {
      page.append(K.panel("Best match", "id", el("p", { text: "No single person could be identified from the public sources that answered." }),
        K.hint("Give more to narrow it down (a full name plus a place or an e-mail domain), or open the candidates."), link("See candidates", "identity", "profile")));
    }

    // ---- the case at a glance: every page with what it holds, one click away
    if (UI.pageInfo) {
      const grid = el("div", { class: "pm-grid" });
      for (const p of UI.pageInfo(M).filter((x) => x.id !== "pg-summary")) {
        const b = el("button", { type: "button", class: "pm-tile" + (!p.full ? " muted" : ""), title: p.title || p.label },
          el("span", { class: "pm-ic" }, UI.icon(p.icon)),
          el("span", { class: "pm-l" }, el("span", { text: p.label }), el("small", { class: "muted pm-sub", text: UI.fmt("{} of {} sections", p.full, p.total) })),
          p.count ? el("span", { class: "pm-n num" + (p.warn ? " warn" : ""), text: UI.n(p.count) }) : null);
        b.addEventListener("click", () => UI.go(p.id));
        grid.append(b);
      }
      page.append(K.panel("The case at a glance", "layers", grid));
    }

    // ---- everyone the resolver found
    const people = (M.ids || []).filter((i) => i !== best);
    if (people.length) {
      const list = el("div", { class: "sumlist" });
      for (const i of people.slice(0, 5)) {
        const b = el("button", { type: "button", class: "sumrow", title: "Open all details" }, el("b", { class: "sv", translate: "no", text: UI.idLabel(i) }), el("span", { class: "tag" + (i.weak ? " weak" : ""), text: i.weak ? "handle only" : pct(i.score) + "%" }), el("span", { class: "muted ss", text: (i.records || []).map((r) => r.platform).slice(0, 3).join(", ") }));
        b.addEventListener("click", () => UI.showIdentity(i));
        list.append(b);
      }
      page.append(K.panel("Other people the sources describe", "user", K.opts({ count: people.length }), list, people.length > 5 ? K.hint(`${UI.n(people.length - 5)} more in People.`) : null, link("All candidates", "identity", "profile")));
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

    // ---- latest posts: what the person's accounts published most recently, each a click from its panel
    const latest = UI.postAccounts ? UI.postAccounts().flatMap((a) => a.posts).sort((a, b) => String(b.time).localeCompare(String(a.time))) : [];
    if (latest.length) {
      const list = el("div", { class: "sum-accts" });
      for (const p of latest.slice(0, 4)) {
        const row = el("button", { type: "button", class: "frow2" }, el("span", { class: "fr-main" }, el("span", { class: "fr-title", text: UI.clip(p.text || p.url || "", 110) }),
          el("span", { class: "fr-meta" }, el("span", { class: "tag", text: p.platform }), el("span", { class: "muted", translate: "no", text: "@" + p.handle }), el("span", { class: "muted num", text: K.date(p.time) }))));
        row.addEventListener("click", () => UI.showPost(p, latest));
        list.append(row);
      }
      const n = new Set(latest.map((p) => p.platform)).size;
      page.append(K.panel("Latest posts", "layers", list, el("p", { class: "hint", text: UI.fmt("{} posts from {} places, copied without signing in.", UI.n(latest.length), n) }), link("All posts", "posts", "feed")));
    }

    // ---- risks
    const sev = { high: 0, med: 1, info: 2 };
    const sigs = S.findings.map((f) => ({ f, s: UI.signalFor && UI.signalFor(f) })).filter((x) => x.s && x.s.sev !== "info").sort((a, b) => sev[a.s.sev] - sev[b.s.sev]);
    if (sigs.length) {
      page.append(K.panel("Key risks and exposures", "alert",
        el("div", { class: "sumlist" }, ...sigs.slice(0, 5).map((x) => { const b = el("button", { type: "button", class: "sumrow" }, el("span", { class: "tag" + (x.s.sev === "high" ? " bad" : ""), text: x.s.sev === "high" ? "High" : "Medium" }), el("b", { class: "sv", text: x.s.title }), x.s.detail ? el("span", { class: "muted ss", text: UI.clip(x.s.detail, 100) }) : null); b.addEventListener("click", () => UI.showFinding(x.f)); return b; })),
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
      page.append(K.panel("Do this next", "list", el("div", { class: "sumlist" }, ...acts.map((a) => { const b = el("button", { type: "button", class: "sumrow" }, el("span", { class: "tag", text: String(a.priority) }), el("b", { class: "sv", text: a.title }), el("span", { class: "muted ss", text: a.why })); b.addEventListener("click", () => UI.showAction(a)); return b; })), link("All next actions", "insights", "actions")));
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
