"use strict";
// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Posts: what the accounts the operator opted in have published in public (Mastodon, Bluesky, GitHub, Reddit),
// copied without signing in, and what it adds up to. The analysis is computed on the server (internal/insights)
// and never lists religion, health, sexual orientation or political affiliation.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const INS = (M) => (M.rep && M.rep.insights && M.rep.insights.content) || null;
  const pct = (x) => Math.round((x || 0) * 100);

  // The copied items: from the finished report, or live from the findings that carry them.
  function postsOf(M) {
    if (M.rep && Array.isArray(M.rep.posts)) return M.rep.posts;
    const out = [];
    for (const f of (M.S && M.S.findings) || []) if (Array.isArray(f.posts)) out.push(...f.posts);
    return out.sort((a, b) => String(b.time).localeCompare(String(a.time)));
  }
  function sourcesOf(M) {
    if (M.rep && Array.isArray(M.rep.post_sources)) return M.rep.post_sources;
    const out = [];
    for (const f of (M.S && M.S.findings) || []) if (f.post_source) out.push(f.post_source);
    return out;
  }

  const askFirst = (page) => page.append(K.empty("layers", "No posts were copied", "Posts are copied only from the accounts you choose. In “What will be collected”, tick one of the optional collectors (Mastodon, Bluesky, GitHub or Reddit). Only the username you typed is used; nothing is signed in and nothing private is read.", "start an investigation and tick an optional posts collector."));
  const tag = (text, cls) => el("span", { class: "tag" + (cls ? " " + cls : ""), text });

  /** Right-hand list of the copied items that match, each opening its own post panel. */
  function showPostList(title, kicker, pred, extra) {
    const M = UI.M();
    const hit = postsOf(M).filter(pred);
    const ul = el("ul", { class: "plain" });
    for (const p of hit.slice(0, 40)) {
      const li = el("li", { class: "clickable", tabindex: "0", role: "button" }, el("span", { class: "muted num", text: K.date(p.time) + "  " }), el("b", { text: p.platform + " @" + p.handle + "  " }), el("span", { text: UI.clip(p.text || "", 140) }));
      const open = () => UI.showPost(p, hit);
      li.addEventListener("click", open);
      li.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } });
      ul.append(li);
    }
    UI.showCard({ kicker, title, stats: [[hit.length, "copied items match"]], copy: title, sections: [...(extra || []), [hit.length > 40 ? "First 40 of " + hit.length : "Items", hit.length ? ul : K.hint("No copied item matches (the figure comes from the analysis, which may count more than was kept).")]], noteKey: "postfilter:" + kicker + ":" + title });
  }
  const mentions = (h) => { const n = String(h).toLowerCase().replace(/^@/, ""); return (p) => String(p.reply_to || "").toLowerCase().includes(n) || String(p.author || "").toLowerCase().includes(n) || String(p.text || "").toLowerCase().includes("@" + n); };

  // ----------------------------------------------------------------- feed
  const f = { q: "", platform: "", kind: "", from: "", to: "", pics: false, loc: false, shown: 40 };
  const hasLoc = (p) => !!(p.place || p.lat || p.lon);
  function card(p, needle) {
    const href = p.url ? UI.safeHref(p.url) : null;
    const badges = el("span", { class: "post-badges" });
    if (hasLoc(p)) badges.append(el("span", { class: "badge-i", title: p.place || "Has coordinates" }, UI.icon("pin"), p.place ? UI.clip(p.place, 24) : "location"));
    if ((p.media || []).length) badges.append(el("span", { class: "badge-i", title: "Pictures in this post" }, UI.icon("image"), String((p.media || []).length)));
    if (p.likes) badges.append(el("span", { class: "badge-i", title: "Likes" }, UI.icon("pulse"), UI.n(p.likes)));
    const head = el("div", { class: "post-h" }, tag(p.platform), tag(p.kind, p.kind === "boost" ? "weak" : ""), el("span", { class: "muted num", text: K.date(p.time) }),
      el("span", { class: "muted", text: "@" + p.handle }), badges.children.length ? badges : null, el("span", { class: "grow" }),
      href ? el("a", { class: "btn xs", href, target: "_blank", rel: "noopener noreferrer", title: "Open the original" }, UI.icon("external")) : null);
    const body = [];
    if (p.kind === "boost" && p.author) body.push(el("div", { class: "muted", text: "shared a post by " + p.author }));
    if (p.reply_to) body.push(el("div", { class: "muted", text: "replying to " + p.reply_to }));
    if (p.place) body.push(el("div", { class: "muted", text: "at " + p.place }));
    if (p.text) body.push(el("p", { class: "post-t" }, needle ? K.mark(p.text, needle) : document.createTextNode(p.text)));
    const foot = [];
    for (const t of p.tags || []) foot.push(el("span", { class: "tag" }, K.mark("#" + t.replace(/^#/, ""), needle)));
    if (p.likes || p.reposts || p.replies || p.views) foot.push(el("span", { class: "muted num", text: [p.views ? UI.n(p.views) + " views" : "", p.likes ? p.likes + " likes" : "", p.reposts ? p.reposts + " shares" : "", p.replies ? p.replies + " replies" : ""].filter(Boolean).join(" · ") }));
    const mediaItems = (p.media || []).slice(0, 4).map((u) => ({ url: u, sources: ["post by @" + p.handle + (p.url ? " · " + p.url : "")] }));
    const pics = mediaItems.map((it) => { const im = UI.queueImg(el("img", { class: "post-img", alt: "picture in the post" }), it.url); im.addEventListener("error", () => im.remove()); im.addEventListener("click", () => UI.showPhoto(it, mediaItems)); return im; });
    const art = el("article", { class: "post clickable", tabindex: "0", role: "button", "aria-label": "Open the details of this post" }, head, ...body, pics.length ? el("div", { class: "post-pics" }, ...pics) : null, foot.length ? el("div", { class: "post-f" }, ...foot) : null);
    const open = (e) => { if (e.target.closest("a, .post-img")) return; UI.showPost(p); };
    art.addEventListener("click", open);
    art.addEventListener("keydown", (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === art) { e.preventDefault(); UI.showPost(p); } });
    return art;
  }
  const feed = {
    id: "feed", label: "Posts", icon: "layers", group: "Copied", always: true,
    count: (M) => postsOf(M).length,
    render(page, M) {
      const all = postsOf(M);
      if (!all.length) { askFirst(page); return; }
      const platforms = [...new Set(all.map((p) => p.platform))];
      const kinds = [...new Set(all.map((p) => p.kind))];
      const q = el("input", { type: "search", placeholder: "Search the copied text…", "aria-label": "Search the copied text", value: f.q });
      const sp = el("select", { "aria-label": "Place" }, el("option", { value: "", text: "All places" }), ...platforms.map((x) => el("option", { value: x, text: x, selected: x === f.platform ? "" : null })));
      const sk = el("select", { "aria-label": "Kind" }, el("option", { value: "", text: "All kinds" }), ...kinds.map((x) => el("option", { value: x, text: x, selected: x === f.kind ? "" : null })));
      const dFrom = el("input", { type: "date", "aria-label": "From date", value: f.from }), dTo = el("input", { type: "date", "aria-label": "To date", value: f.to });
      const cbPics = el("input", { type: "checkbox" }), cbLoc = el("input", { type: "checkbox" });
      cbPics.checked = f.pics; cbLoc.checked = f.loc;
      const list = el("div", { class: "postlist" });
      const more = el("button", { type: "button", class: "btn", text: "Show more" });
      const count = el("span", { class: "muted num", role: "status" });
      const clear = UI.btn("Clear filters", { cls: "sm ghost" });
      const top = UI.btn("Back to the top", { cls: "sm totop", icon: "chevron" });
      top.addEventListener("click", () => { const ws = document.getElementById("workspace"); (ws || window).scrollTo({ top: 0, behavior: "smooth" }); q.focus({ preventScroll: true }); });
      const draw = () => {
        const needle = f.q.trim().toLowerCase();
        const rows = all.filter((p) => (!f.platform || p.platform === f.platform) && (!f.kind || p.kind === f.kind) &&
          (!f.from || K.date(p.time) >= f.from) && (!f.to || (K.date(p.time) && K.date(p.time) <= f.to)) &&
          (!f.pics || (p.media || []).length) && (!f.loc || hasLoc(p)) &&
          (!needle || (p.text || "").toLowerCase().includes(needle) || (p.tags || []).some((t) => t.toLowerCase().includes(needle))));
        list.replaceChildren(...rows.slice(0, f.shown).map((p) => card(p, needle)));
        count.textContent = UI.n(rows.length) + " of " + UI.n(all.length);
        more.hidden = rows.length <= f.shown;
        top.hidden = rows.length <= 10;
        clear.hidden = !(f.q || f.platform || f.kind || f.from || f.to || f.pics || f.loc);
        if (!rows.length) {
          const b = UI.btn("Clear filters", { cls: "sm" });
          b.addEventListener("click", () => clear.click());
          list.append(el("p", { class: "hint", text: "Nothing matches. " }, b));
        }
      };
      const bind = (node, ev, fn) => node.addEventListener(ev, () => { fn(); f.shown = 40; draw(); });
      bind(q, "input", () => (f.q = q.value));
      bind(sp, "change", () => (f.platform = sp.value));
      bind(sk, "change", () => (f.kind = sk.value));
      bind(dFrom, "change", () => (f.from = dFrom.value));
      bind(dTo, "change", () => (f.to = dTo.value));
      bind(cbPics, "change", () => (f.pics = cbPics.checked));
      bind(cbLoc, "change", () => (f.loc = cbLoc.checked));
      clear.addEventListener("click", () => { Object.assign(f, { q: "", platform: "", kind: "", from: "", to: "", pics: false, loc: false, shown: 40 }); q.value = ""; sp.value = ""; sk.value = ""; dFrom.value = ""; dTo.value = ""; cbPics.checked = false; cbLoc.checked = false; draw(); });
      more.addEventListener("click", () => { f.shown += 40; draw(); });
      page.append(K.hint("Copied as it was public, without signing in. It is evidence kept with this case; it is not analysed for religion, health, sexual orientation or political affiliation."));
      page.append(el("div", { class: "ftool" }, q, sp, sk, count, clear),
        el("div", { class: "post-tools" }, el("label", {}, el("span", { text: "From" }), dFrom), el("label", {}, el("span", { text: "To" }), dTo),
          el("label", {}, cbPics, el("span", { text: "Has pictures" })), el("label", {}, cbLoc, el("span", { text: "Has location" }))),
        list, more, top);
      draw();
    },
  };

  // ------------------------------------------------------------- activity
  const wait = (page) => page.append(K.empty("clock", "The analysis is written when the investigation finishes", "Rhythm, topics, people and writing habits are computed from everything that was copied.", "wait for the run to finish, or open a saved case."));
  const activity = {
    id: "activity", label: "Activity", icon: "clock", group: "Analysis", always: true, count: (M) => (INS(M) ? INS(M).authored : 0),
    render(page, M) {
      const c = INS(M);
      if (!c) { if (postsOf(M).length) wait(page); else askFirst(page); return; }
      if (!c.total) { page.append(K.empty("layers", "Nothing to analyse", "No public items could be copied; the Sources section says why.")); return; }
      page.append(K.stats([[c.total, "items copied", { lead: true }], [c.authored, "written by the person"], [c.first ? c.first.slice(0, 4) : "—", "oldest"], [c.last ? K.date(c.last) : "—", "newest"]]));
      if (c.engagement) page.append(K.panel("How much reaction the items get", "pulse", K.kv({ "Average likes": c.engagement.avg_likes, "Average replies": c.engagement.avg_replies, "Most liked": c.engagement.top_likes + " likes", "Based on": c.engagement.items + " items that show a count" }), c.engagement.top_url && UI.safeHref(c.engagement.top_url) ? el("a", { class: "btn sm", href: UI.safeHref(c.engagement.top_url), target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: "Open the most liked" })) : null));
      if ((c.kinds || []).length) page.append(K.panel("What the items are", "list", K.bars(c.kinds.map((k) => [k.label, k.n]), { onClick: (l) => showPostList(l, "Kind of item", (p) => p.kind === l) })));
      if ((c.per_month || []).length) page.append(K.panel("Items per month", "clock", K.bars(c.per_month.map((m) => [m.month, m.n]))));
      if (c.authored >= 5) {
        page.append(K.panel("Hour of the day (UTC)", "clock", K.bars(c.hours.map((n, h) => [String(h).padStart(2, "0") + ":00", n]).filter((r) => r[1] > 0)), K.hint("Peak at " + String(c.peak_hour).padStart(2, "0") + ":00 UTC. Add the person's UTC offset to read local time.")));
        const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
        page.append(K.panel("Day of the week", "clock", K.bars(c.weekdays.map((n, d) => [days[d], n]))));
      }
      for (const n of c.notes || []) page.append(K.hint(n));
    },
  };

  // --------------------------------------------------------------- topics
  const topics = {
    id: "topics", label: "Topics & people", icon: "hash", group: "Analysis", always: true, count: (M) => (INS(M) ? (INS(M).topics || []).length + (INS(M).interactions || []).length : 0),
    render(page, M) {
      const c = INS(M);
      if (!c) { if (postsOf(M).length) wait(page); else askFirst(page); return; }
      if ((c.topics || []).length) page.append(K.panel("Most used tags and subjects", "hash", K.bars(c.topics.map((t) => ["#" + t.label.replace(/^#/, ""), t.n]), { onClick: (l) => showPostList(l, "Topic", (p) => (p.tags || []).some((t) => "#" + t.replace(/^#/, "") === l) || String(p.text || "").toLowerCase().includes(l.toLowerCase())) })));
      if ((c.interactions || []).length) page.append(K.panel("Who they talk to and share", "network", K.table([{ label: "Account", get: (x) => x.label }, { label: "Score", cls: "r", get: (x) => x.n }, { label: "How", get: (x) => x.note }], c.interactions, { onRow: (x) => showPostList(x.label, "Interaction", mentions(x.label), [["How", x.note ? el("p", { text: x.note }) : null]]) }), K.hint("A reply counts 3, a share 2, a mention 1. Public interaction is a lead about contact, not proof of a relationship.")));
      if ((c.domains || []).length) page.append(K.panel("Sites they link to", "link", K.bars(c.domains.map((d) => [d.label, d.n]), { onClick: (l) => showPostList(l, "Site linked to", (p) => String(p.text || "").toLowerCase().includes(l.toLowerCase())) })));
      if ((c.languages || []).length) page.append(K.panel("Languages written", "list", K.bars(c.languages.map((l) => [l.label, pct(l.share)]), { max: 100 })));
      if (c.style) {
        const s = c.style;
        page.append(K.panel("Writing habits", "code", K.kv({ "Average length": s.avg_words + " words", "With a link": pct(s.link_share) + "%", "With a picture": pct(s.media_share) + "%", "Asks a question": pct(s.question_share) + "%", "Uses emoji": pct(s.emoji_share) + "%", "Mostly capitals": pct(s.shout_share) + "%", "Answers someone": pct(s.reply_share) + "%" }),
          K.hint("Habits are counted, not interpreted. They are useful to compare two accounts, not to describe a person.")));
      }
      if (!(c.topics || []).length && !(c.interactions || []).length && !(c.domains || []).length) page.append(K.empty("hash", "No topics or people to show", "Too few tagged items, or the ones found were left out by the protected-characteristics rule."));
      for (const n of c.notes || []) page.append(K.hint(n));
    },
  };

  // -------------------------------------------------------------- sources
  const sources = {
    id: "sources", label: "Sources", icon: "tool", group: "Copied", always: true, count: (M) => sourcesOf(M).length,
    render(page, M) {
      const s = sourcesOf(M);
      if (!s.length) { askFirst(page); return; }
      page.append(K.hint("What was copied from each account, and why a place may be partial or empty: a limit, a refusal, or an account that asked not to be shown to people without an account."));
      page.append(K.panel("Where the items came from", "tool", K.table([{ label: "Place", get: (x) => x.platform }, { label: "Account", get: (x) => x.handle }, { label: "Items", cls: "r", get: (x) => x.count },
        { label: "From", get: (x) => K.date(x.oldest) }, { label: "To", get: (x) => K.date(x.newest) }, { label: "Note", get: (x) => x.note || "" }], s,
        { onRow: (x) => { const a = UI.findAccountFor ? UI.findAccountFor(x) : null; const ob = a ? UI.btn("Open the account", { cls: "sm" }) : null; if (ob) ob.addEventListener("click", () => UI.showAccount(a));
          UI.showCard({ kicker: "Posts source · " + x.platform, title: "@" + x.handle, sub: x.note || "", stats: [[x.count, "items"], [K.date(x.oldest) || "—", "oldest"], [K.date(x.newest) || "—", "newest"]], links: x.url ? [[x.url, "Open the source"]] : [], actions: ob ? [ob] : [],
            sections: [["Note", x.note ? el("p", { text: x.note }) : K.hint("Nothing unusual: the copy ended at the limit or at the oldest public item.")]], json: x, noteKey: "postsource:" + x.platform + ":" + x.handle }); } })));
    },
  };

  UI.defineTab({ id: "posts", label: "Posts", icon: "layers", count: (M) => postsOf(M).length, sections: [feed, sources, activity, topics] });
})();
