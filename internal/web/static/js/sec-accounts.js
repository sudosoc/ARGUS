"use strict";
// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Accounts: every public account ARGUS read, what it learned about each (card, links, claimed accounts, activity, changes),
// which accounts may be one person's and why, who connects to whom, and the evidence behind every field. Everything shown can
// be traced to a page: an evidence id opens the address, the time, the access result and the SHA-256 of what was read.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const R = (M) => M.rep || {};
  const accounts = (M) => R(M).accounts || [];
  const corrs = (M) => R(M).correlations || [];
  const rels = (M) => R(M).relations || [];
  const evidence = (M) => R(M).evidence || [];
  const pct = (x) => Math.round((x || 0) * 100);
  const tag = (text, cls) => el("span", { class: "tag" + (cls ? " " + cls : ""), text });
  const wait = (page) => page.append(K.empty("clock", "Accounts are assembled when the investigation finishes", "Each account, its links, its activity, what changed since the last reading and who it may be linked to are written once everything has been collected.", "wait for the run to finish, or open a saved case."));
  const none = (page, title, text, unlock) => page.append(K.empty("at", title, text, unlock));
  const VERDICT = { same: "Almost certainly one person", likely: "Likely one person", possible: "Possibly one person", weak: "A weak lead" };

  const find = (key) => { const M = UI.M(); return M ? accounts(M).find((a) => a.key === key) : null; };
  const norm = (x) => String(x || "").toLowerCase().replace(/[^a-z0-9]/g, "");
  /** The account a post was copied from. */
  UI.findAccountFor = function findAccountFor(p) {
    const M = UI.M();
    if (!M) return null;
    const h = String(p.handle || "").split("@")[0].toLowerCase();
    return accounts(M).find((a) => norm(a.platform) === norm(p.platform) && String(a.handle || "").split("@")[0].toLowerCase() === h) || null;
  };
  const evById = (M, id) => evidence(M).find((e) => e.id === id);

  // ---------------------------------------------------------------- drawer
  function evidenceRow(M, id) {
    const e = evById(M, id);
    if (!e) return el("li", { text: id });
    const href = UI.safeHref(e.url);
    return el("li", {}, el("b", { text: id + " " }), href ? el("a", { href, target: "_blank", rel: "noopener noreferrer", text: UI.clip(e.url, 70) }) : el("span", { text: e.url }),
      el("span", { class: "muted", text: " · " + K.date(e.fetched_at) + " · " + (e.access || "") + (e.status ? " (HTTP " + e.status + ")" : "") + (e.sha256 ? " · sha256 " + e.sha256.slice(0, 12) + "…" : "") + (e.cached ? " · from cache" : "") }));
  }

  UI.showAccount = function showAccount(a) {
    const M = UI.M();
    const body = UI.openDrawer("@" + a.handle, a.platform + (a.verified ? " · verified" : ""));
    const sec = (title, ...kids) => body.append(el("section", { class: "dsec" }, el("h4", { text: title }), ...kids.filter(Boolean)));
    const head = el("div", { class: "acct-head" });
    if (a.photo) {
      const ph = UI.queueImg(el("img", { class: "acct-photo", alt: "profile picture", title: "Open full screen", tabindex: "0", role: "button" }), a.photo, true);
      const openPic = () => UI.viewPhoto({ url: a.photo, sources: [a.platform + " profile @" + a.handle] });
      ph.addEventListener("click", openPic);
      ph.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openPic(); } });
      ph.addEventListener("error", () => ph.remove());
      head.append(ph);
    }
    head.append(el("div", {}, el("b", { class: "acct-name", text: a.name || "(no name shown)" }), el("div", { class: "muted", text: "@" + a.handle + " · " + a.platform + (a.verified ? " · verified" : "") }), a.bio ? el("p", { class: "post-t", text: a.bio }) : null));
    body.append(head);
    const nums = Object.entries(a.numbers || {}).filter(([, v]) => v !== "" && v != null).slice(0, 4);
    if (nums.length) body.append(el("div", { class: "statrow" }, ...nums.map(([k, v]) => el("div", { class: "stat-tile" }, el("b", { class: "num", text: typeof v === "number" ? UI.n(v) : String(v) }), el("span", { text: k })))));
    const links = [];
    if (a.url) { const h = UI.safeHref(a.url); if (h) links.push(el("a", { class: "btn sm", href: h, target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: "Open the profile" }))); }
    if (a.url) links.push(UI.copyBtn(a.url, "profile link"));
    if (links.length) body.append(el("div", { class: "chips" }, ...links));
    const kv = {};
    if (a.url) kv.page = a.url;
    if (a.created) kv["created"] = a.created;
    for (const [k, v] of Object.entries(a.numbers || {})) kv[k] = v;
    if (a.org) kv["looks like an organisation"] = a.org + ". It is kept as an account that exists and is not linked to any person.";
    if (a.private) kv.visibility = "private: only the card is public";
    for (const [k, v] of Object.entries(a.ids || {})) kv[k] = v;
    if ((a.emails || []).length) kv["e-mail"] = a.emails.join(", ");
    if ((a.phones || []).length) kv.phone = a.phones.join(", ");
    sec("Card", UI.kvTable(kv));
    const posted = UI.postsBlockForAccount ? UI.postsBlockForAccount(a.platform, a.handle) : null;
    if (posted) sec(UI.fmt("Posts ({})", posted.count), posted.node);
    const person = UI.postPerson ? UI.postPerson(a) : null;
    if (person) { const b = UI.btn(UI.idLabel ? UI.idLabel(person) : person.label, { cls: "sm", icon: "id" }); b.addEventListener("click", () => UI.showIdentity(person)); sec("Belongs to", b); }

    if (a.activity) {
      const x = a.activity;
      const act = { "posts read": x.posts, first: x.first, last: x.last };
      if (x.per_week) act["posts per week"] = x.per_week;
      if (x.longest_gap_days) act["longest silence"] = x.longest_gap_days + " days";
      act["busiest hour (UTC)"] = String(x.peak_hour_utc).padStart(2, "0") + ":00";
      if (x.avg_likes) act["average likes"] = x.avg_likes;
      if (x.avg_replies) act["average replies"] = x.avg_replies;
      if (x.engagement_rate) act["engagement rate"] = (x.engagement_rate * 100).toFixed(2) + "% of followers";
      sec("Activity", UI.kvTable(act));
    }
    if ((a.top_tags || []).length) sec("Most used tags", K.chips(a.top_tags.map((t) => ({ v: "#" + t.label + " · " + t.n }))));
    if ((a.top_mentions || []).length) sec("Most mentioned", K.chips(a.top_mentions.map((t) => ({ v: "@" + t.label + " · " + t.n }))));

    if ((a.claimed || []).length) {
      const ul = el("ul", { class: "plain" });
      for (const c of a.claimed) {
        const target = find(c.platform.replace(/[^a-z0-9]/gi, "").toLowerCase() + ":" + c.handle);
        const row = el("li", {}, el("b", { text: c.platform + " @" + c.handle }), el("span", { class: "muted", text: " · " + c.via }), c.confirmed ? tag("confirmed", "") : tag("not confirmed", "weak"));
        if (target) { const b = UI.btn("Open", { cls: "xs" }); b.addEventListener("click", () => UI.showAccount(target)); row.append(" ", b); }
        ul.append(row);
      }
      sec("Accounts this profile says are the same person's", ul, K.hint("Confirmed means the page that names the account links back to this profile, so the owner stated both. The others are leads."));
    }
    if ((a.links || []).length) {
      const ul = el("ul", { class: "plain" });
      for (const l of a.links) { const h = UI.safeHref(l.url); ul.append(el("li", {}, tag(l.kind), " ", h ? el("a", { href: h, target: "_blank", rel: "noopener noreferrer", text: UI.clip(l.url, 70) }) : el("span", { text: l.url }))); }
      sec("Links it lists", ul);
    }
    if ((a.changes || []).length) {
      sec("What changed since the earlier reading", K.table([{ label: "What", get: (c) => c.field }, { label: "Before", get: (c) => UI.clip(c.old || "", 80) }, { label: "Now", get: (c) => UI.clip(c.new || "", 80) }, { label: "Between", get: (c) => c.from + " → " + c.to }], a.changes));
    } else if (a.seen) sec("What changed", K.hint("Nothing differs from the " + a.seen + " earlier reading(s) kept on this machine."));
    else sec("What changed", K.hint("This is the first reading kept on this machine, so there is nothing to compare yet. Read it again later to see changes."));

    const mine = corrs(M).filter((c) => c.a === a.key || c.b === a.key);
    if (mine.length) {
      const ul = el("ul", { class: "plain" });
      for (const c of mine) {
        const other = c.a === a.key ? c.b : c.a;
        const li = el("li", {}, el("b", { text: other }), el("span", { class: "muted", text: " · " + (VERDICT[c.verdict] || c.verdict) + " · " + pct(c.score) + "%" }));
        const target = find(other);
        if (target) { const b = UI.btn("Open", { cls: "xs" }); b.addEventListener("click", () => UI.showAccount(target)); li.append(" ", b); }
        li.append(el("div", { class: "hint" }, ...c.signals.flatMap((s, i) => [i ? "  ·  " : "", el("span", { text: s.kind }), " " + pct(s.weight) + "%: ", el("span", { text: s.reason })])));
        ul.append(li);
      }
      sec("May be the same person as", ul, K.hint("Similarity is not proof of identity."));
    }
    const myrels = rels(M).filter((r) => r.from === a.key || r.to === a.key).slice(0, 12);
    if (myrels.length) sec("Connections", K.table([{ label: "Kind", get: (r) => r.kind }, { label: "From", get: (r) => r.from }, { label: "To", get: (r) => r.to }, { label: "Times", cls: "r", get: (r) => r.count }], myrels));
    const posts = (R(M).posts || []).filter((p) => p.platform.toLowerCase().replace(/[^a-z0-9]/g, "") === a.platform.toLowerCase().replace(/[^a-z0-9]/g, "") && p.handle.split("@")[0].toLowerCase() === a.handle.split("@")[0]).slice(0, 5);
    if (posts.length) sec("Latest public posts read (click one for its details)", el("ul", { class: "plain" }, ...posts.map((p) => { const li = el("li", { class: "clickable", tabindex: "0", role: "button" }, el("span", { class: "muted", text: K.date(p.time) + " · " }), UI.clip(p.text || "(picture)", 160)); li.addEventListener("click", () => UI.showPost(p)); li.addEventListener("keydown", (e) => { if (e.key === "Enter") UI.showPost(p); }); return li; })));
    if ((a.evidence || []).length) sec("Where each part was read", el("ul", { class: "plain" }, ...a.evidence.map((id) => evidenceRow(M, id))), K.hint("Each item is a page read without signing in: the address, when, the access result and a SHA-256 of what was read."));
    if ((a.sources || []).length) sec("Findings", K.chips(a.sources.map((s) => ({ v: s }))));
    sec("Your notes", UI.notes.box("account:" + a.key, "Why this matters, what you verified…"));
    sec("Raw record", el("details", { class: "raw" }, el("summary", { text: "Show JSON" }), el("pre", { class: "mono", text: JSON.stringify(a, null, 2) })));
  };

  UI.showAccountByKey = function showAccountByKey(key) {
    const a = find(key);
    if (!a) return false;
    UI.showAccount(a);
    return true;
  };

  function showEvidence(e) {
    const kv = { id: e.id, kind: e.kind, address: e.url };
    if (e.final && e.final !== e.url) kv["ended up at"] = e.final;
    Object.assign(kv, { "read on": e.fetched_at, access: e.access, "HTTP status": e.status || "—", size: e.bytes ? UI.fmtBytes(e.bytes) : "—", "SHA-256": e.sha256 || "—", "from the short cache": e.cached ? "yes" : "no", collector: e.module || "—" });
    const M = UI.M();
    const used = ((R(M).accounts) || []).filter((a) => (a.evidence || []).includes(e.id));
    UI.showCard({ kicker: "Evidence " + e.id, title: UI.clip(e.url, 80), sub: e.access + (e.status ? " (HTTP " + e.status + ")" : ""), stats: [[e.access, "access"], [e.status || "—", "HTTP"], [e.bytes ? UI.fmtBytes(e.bytes) : "—", "size"]], links: [[e.url, "Open the address"]], copy: e.sha256 || e.url,
      sections: [["Record", UI.kvTable(kv)], ["Note", e.note ? el("p", { text: e.note }) : null], ["Accounts read from it", used.length ? el("ul", { class: "plain" }, ...used.map((a) => { const b = UI.btn("Open", { cls: "xs" }); b.addEventListener("click", () => UI.showAccount(a)); return el("li", {}, el("b", { text: a.platform }), " @" + a.handle + " ", b); })) : null]], json: e, noteKey: "evidence:" + e.id });
  }
  function showSignal(c, sg) {
    UI.showCard({ kicker: "Signal · " + c.a + " ~ " + c.b, title: sg.kind, sub: sg.reason, stats: [[pct(sg.weight) + "%", sg.kind === "against" ? "lowers by" : "weight"], [pct(c.score) + "%", "pair score"]],
      sections: [["Why", el("p", { text: sg.reason })], ["Read from", el("p", { text: sg.source || "—" })], ["Caution", K.hint(c.caveat || "Similarity is not proof of identity.")]], json: sg, noteKey: "signal:" + c.a + "|" + c.b + "|" + sg.kind });
  }
  UI.showCorrelation = function showCorrelation(c) {
    const a = find(c.a), b = find(c.b);
    const btns = [a, b].filter(Boolean).map((acc) => { const bt = UI.btn("Open " + acc.platform + " @" + acc.handle, { cls: "sm" }); bt.addEventListener("click", () => UI.showAccount(acc)); return bt; });
    UI.showCard({ kicker: "Possible link", title: c.a + "  ~  " + c.b, sub: VERDICT[c.verdict] || c.verdict, badges: [VERDICT[c.verdict] || c.verdict], stats: [[pct(c.score) + "%", "score"], [(c.signals || []).length, "signals"]], actions: btns,
      sections: [["Signals", K.table([{ label: "Signal", get: (s) => s.kind }, { label: "Weight", cls: "r", get: (s) => pct(s.weight) + "%" }, { label: "Why", get: (s) => s.reason }, { label: "Read from", get: (s) => s.source }], c.signals || [], { tools: false, onRow: (sg) => showSignal(c, sg) })], ["Caution", K.hint(c.caveat || "Similarity is not proof of identity.")]], json: c, noteKey: "corr:" + c.a + "|" + c.b });
  };

  // --------------------------------------------------------------- sections
  // The same bio under different names on different platforms: one profile may be a copy. Shown on the accounts list and in the brief.
  UI.copyAlert = function copyAlert(M) {
    const items = ((M.rep || {}).findings || []).filter((f) => f.module === "integrity");
    if (!items.length) return null;
    return K.panel("Possible copied profile", "alert", K.opts({ count: items.length }),
      ...items.map((f) => el("div", { class: "alert-row" },
        el("p", { class: "post-t", text: "“" + ((f.details || {}).text || "") + "”" }),
        el("p", { class: "muted", text: "Found on: " + ((f.details || {})["found on"] || "") }),
        el("p", { text: (f.details || {}).note || "" }))));
  };

  const list = {
    id: "list", label: "Accounts", icon: "at", group: "Public accounts", always: true, count: (M) => accounts(M).length,
    render(page, M) {
      const a = accounts(M);
      if (!R(M).finished_at && !a.length) { wait(page); return; }
      if (!a.length) { none(page, "No accounts were read", "Accounts come from public profile pages (the profile cards, the username scan, the optional posts collectors).", "enter a username and run again."); return; }
      const changed = a.filter((x) => (x.changes || []).length).length;
      const cp = UI.copyAlert(M); if (cp) page.append(cp);
      page.append(K.stats([[a.length, "accounts", { lead: true }], [a.filter((x) => x.verified).length, "verified"], [corrs(M).length, "possible links"], [changed, "changed since the last reading", { warn: changed > 0 }]]));
      page.append(K.hint("Click an account for everything ARGUS gathered about it and the page each part was read from."));
      const acctCell = (x) => {
        const th = x.photo ? UI.queueImg(el("img", { class: "acct-thumb", alt: "", loading: "lazy" }), x.photo) : null;
        if (th) th.addEventListener("error", () => th.replaceWith(el("span", { class: "acct-thumb none" }, UI.icon("user"))));
        return el("span", { class: "acct-cell" }, th || el("span", { class: "acct-thumb none" }, UI.icon("user")), el("span", {}, "@" + x.handle, x.verified ? el("span", { class: "tag ok", title: "The platform marks this account as verified", text: "verified" }) : null));
      };
      const cols = [
        { label: "Platform", get: (x) => x.platform }, { label: "Account", get: (x) => "@" + x.handle + (x.verified ? " verified" : ""), cell: acctCell }, { label: "Name", get: (x) => x.name || "" },
        { label: "Kind", get: (x) => (x.org ? "looks like an organisation" : ""), cell: (x) => (x.org ? el("span", { class: "tag weak", title: x.org, text: "looks like an organisation" }) : "") },
        { label: "Followers", cls: "r", get: (x) => (x.numbers || {}).followers || (x.numbers || {}).subscribers || (x.numbers || {}).audience || "" },
        { label: "Created", get: (x) => x.created || "" }, { label: "Posts read", cls: "r", get: (x) => (x.activity ? x.activity.posts : "") },
        { label: "Names", cls: "r", get: (x) => (x.claimed || []).length || "" }, { label: "Changes", cls: "r", get: (x) => (x.changes || []).length || "" },
      ];
      const holder = el("div", {});
      const acctEnt = (x) => ({ type: "account", value: x.url || x.key, handle: x.handle, key: x.key });
      const grouped = UI.store.get("accts_group", "0") === "1";
      const cb = el("input", { type: "checkbox" });
      cb.checked = grouped;
      const draw = () => {
        const on = cb.checked;
        UI.store.set("accts_group", on ? "1" : "0");
        if (!on) { holder.replaceChildren(K.table(cols, a, { onRow: (x) => UI.showAccount(x), name: "accounts", entity: acctEnt })); return; }
        const by = new Map();
        for (const x of a) (by.get(x.platform) || by.set(x.platform, []).get(x.platform)).push(x);
        holder.replaceChildren(...[...by.entries()].sort((p, q) => q[1].length - p[1].length || p[0].localeCompare(q[0])).map(([plat, xs]) =>
          el("div", { class: "acct-group" }, el("h4", { class: "sec-title" }, UI.icon("at"), plat, el("span", { class: "count", text: String(xs.length) })), K.table(cols, xs, { onRow: (x) => UI.showAccount(x), name: "accounts", tools: xs.length > 8, entity: acctEnt }))));
      };
      cb.addEventListener("change", draw);
      draw();
      page.append(K.panel("Every public account read", "at", el("div", { class: "tabletools" }, el("label", { class: "inline" }, cb, el("span", { text: " Group by platform" }))), holder));
    },
  };

  const correlations = {
    id: "correlations", label: "Possible links", icon: "link", group: "Public accounts", always: true, count: (M) => corrs(M).length,
    render(page, M) {
      const c = corrs(M);
      if (!R(M).finished_at && !c.length) { wait(page); return; }
      if (!c.length) { none(page, "No two accounts look linked", "ARGUS lists a pair when accounts name each other, share an e-mail, a personal site or an identifier, or look alike in several ways at once.", "read more accounts: add a username, or tick the optional posts collectors."); return; }
      page.append(K.hint("Each pair is scored from the signals under it. Every signal has a weight, the pages it came from and a reason. Similarity is not proof of identity: a copied picture, name and bio is also what an impersonation looks like."));
      for (const x of c.slice(0, 60)) {
        const a = find(x.a), b = find(x.b);
        const open = (acc) => { if (acc) UI.showAccount(acc); };
        const head = el("div", { class: "corr-h" }, el("b", { text: x.a }), el("span", { class: "muted", text: " ~ " }), el("b", { text: x.b }), el("span", { class: "grow" }), tag(VERDICT[x.verdict] || x.verdict, x.verdict === "same" || x.verdict === "likely" ? "" : "weak"), el("span", { class: "num", text: pct(x.score) + "%" }));
        const btns = el("div", { class: "actions" });
        { const db = UI.btn("Details", { cls: "xs", icon: "list" }); db.addEventListener("click", () => UI.showCorrelation(x)); btns.append(db); }
        for (const [acc, k] of [[a, x.a], [b, x.b]]) { if (acc) { const bt = UI.btn("Open " + k, { cls: "xs" }); bt.addEventListener("click", () => open(acc)); btns.append(bt); } }
        page.append(K.panel("", "link", head, K.table([{ label: "Signal", get: (s) => s.kind }, { label: "Weight", cls: "r", get: (s) => pct(s.weight) + "%" }, { label: "Why", get: (s) => s.reason }, { label: "Read from", get: (s) => UI.clip(s.source, 90) }], x.signals, { onRow: (sg) => showSignal(x, sg) }), btns));
      }
    },
  };

  const changes = {
    id: "changes", label: "Profile changes", icon: "clock", group: "Public accounts", always: true,
    count: (M) => accounts(M).reduce((n, a) => n + (a.changes || []).length, 0),
    render(page, M) {
      const rows = [];
      for (const a of accounts(M)) for (const c of a.changes || []) rows.push({ a, c });
      if (!rows.length) { none(page, "No profile changed", "ARGUS keeps, on this machine only, what each public profile looked like when it was read, and lists what differs the next time. Nothing differs yet, or this is the first reading.", "read the same account again later."); return; }
      page.append(K.hint("Compared with the last reading kept on this machine (ARGUS_NO_HISTORY=1 turns the history off). A different picture means the fingerprint changed, not just the address."));
      page.append(K.panel("What changed", "clock", K.table([{ label: "Account", get: (r) => r.a.platform + " @" + r.a.handle }, { label: "What", get: (r) => r.c.field }, { label: "Before", get: (r) => UI.clip(r.c.old || "", 90) }, { label: "Now", get: (r) => UI.clip(r.c.new || "", 90) }, { label: "Between", get: (r) => r.c.from + " → " + r.c.to }], rows, { onRow: (r) => UI.showAccount(r.a) })));
    },
  };

  const relations = {
    id: "relations", label: "Mentions, replies & forwards", icon: "network", group: "Public accounts", always: true, count: (M) => rels(M).length,
    render(page, M) {
      const r = rels(M);
      if (!r.length) { none(page, "No connections", "Connections come from the public posts that were copied (mentions, replies, forwards) and from the accounts each profile names.", "tick an optional posts collector."); return; }
      page.append(K.hint("Who mentions, replies to, forwards or names whom. An account that was not itself read can still appear as the other end. Select an account in the Graph to see how it connects."));
      page.append(K.panel("Connections", "network", K.table([{ label: "From", get: (x) => x.from }, { label: "Kind", get: (x) => x.kind }, { label: "To", get: (x) => x.to }, { label: "Times", cls: "r", get: (x) => x.count }, { label: "Last", get: (x) => x.last || "" }], r.slice(0, 200),
        { onRow: (x) => { const a = find(x.from) || find(x.to); if (a) UI.showAccount(a); } })));
    },
  };

  const proof = {
    id: "evidence", label: "Account evidence", icon: "file", group: "Traceability", always: true, count: (M) => evidence(M).length,
    render(page, M) {
      const e = evidence(M);
      if (!e.length) { none(page, "No pages were recorded", "Every page ARGUS reads for the profile cards and the posts collectors is recorded here with its time, access result and SHA-256.", "run an investigation with the profile card collector."); return; }
      const bad = e.filter((x) => x.access !== "ok").length;
      page.append(K.stats([[e.length, "pages read", { lead: true }], [e.length - bad, "read"], [bad, "could not be read", { warn: bad > 0 }], [e.filter((x) => x.cached).length, "from the short cache"]]));
      page.append(K.hint("An access result other than ok (sign-in page, rate limit, block…) means the page could not be read. It does not show that an account does not exist."));
      page.append(K.panel("Every page read", "file", K.table([{ label: "Id", get: (x) => x.id }, { label: "Address", get: (x) => UI.clip(x.url, 80) }, { label: "When", get: (x) => K.dt(Date.parse(x.fetched_at)) }, { label: "Access", get: (x) => x.access }, { label: "HTTP", cls: "r", get: (x) => x.status || "" }, { label: "SHA-256", get: (x) => (x.sha256 ? x.sha256.slice(0, 16) + "…" : "") }, { label: "By", get: (x) => x.module || "" }], e, { onRow: showEvidence })));
    },
  };

  UI.defineTab({ id: "accounts", label: "Accounts", icon: "at", count: (M) => accounts(M).length, sections: [list, correlations, changes, relations, proof] });
})();
