"use strict";
// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Posts: what the person's accounts have published in public, copied without signing in, from the usernames the operator typed
// and from the accounts found for the best-matching person. One feed for every place, filtered and grouped by place, by account and
// by time; every post opens its own panel, every account its own card, and both lead to the person they belong to. The analysis is
// computed on the server (internal/insights) and never lists religion, health, sexual orientation or political affiliation.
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
  const findingsOf = (M) => (M.rep && M.rep.findings) || (M.S && M.S.findings) || [];
  const peopleOf = (M) => (UI.S && UI.S.identities) || (M.rep && M.rep.identities) || [];

  /** The account key the server uses (platform letters and digits, then the handle), so posts, sources and links meet. */
  const plat = (p) => String(p || "").toLowerCase().replace(/[^a-z0-9]/g, "").replace(/^x$/, "twitter");
  const keyOf = (platform, handle) => plat(platform) + ":" + String(handle || "").trim().replace(/^@/, "").toLowerCase();
  UI.postKey = keyOf;

  /** One entry per account that posts were copied from (or that could not be read), with its posts, newest first. */
  function accountsOf(M) {
    const map = new Map();
    const get = (platform, handle) => {
      const k = keyOf(platform, handle);
      if (!map.has(k)) map.set(k, { key: k, platform, handle: String(handle || "").replace(/^@/, ""), posts: [], count: 0, notes: [] });
      return map.get(k);
    };
    for (const s of sourcesOf(M)) {
      const a = get(s.platform, s.handle);
      a.url = a.url || s.url;
      a.followed = a.followed || s.followed;
      a.person = a.person || s.person;
      a.gap = a.gap || s.gap;
      a.count = Math.max(a.count, s.count || 0);
      if (s.note && !a.notes.includes(s.note)) a.notes.push(s.note);
      if (s.oldest && (!a.oldest || s.oldest < a.oldest)) a.oldest = s.oldest;
      if (s.newest && (!a.newest || s.newest > a.newest)) a.newest = s.newest;
    }
    for (const p of postsOf(M)) get(p.platform, p.handle).posts.push(p);
    for (const a of map.values()) {
      a.count = Math.max(a.count, a.posts.length);
      if (a.posts.length) { a.newest = a.newest || a.posts[0].time; a.oldest = a.oldest || a.posts[a.posts.length - 1].time; }
      a.pics = a.posts.reduce((n, p) => n + (p.media || []).length, 0);
      a.places = a.posts.filter(hasLoc).length;
    }
    return [...map.values()].sort((x, y) => (y.posts.length - x.posts.length) || x.key.localeCompare(y.key));
  }
  UI.postAccounts = () => { const M = UI.M(); return M ? accountsOf(M) : []; };

  /** The resolved person an account belongs to: by the account itself, then by the name the server gave when it followed it. */
  function personOf(M, a) {
    const k = keyOf(a.platform, a.handle);
    const ids = peopleOf(M);
    for (const id of ids) {
      if ((id.accounts || []).some((x) => keyOf(x.platform, x.handle) === k || (a.url && x.url && UI.normUrl(x.url) === UI.normUrl(a.url)))) return id;
    }
    if (a.followed) for (const id of ids) if ((id.accounts || []).some((x) => x.url && UI.normUrl(x.url) === UI.normUrl(a.followed)) || (id.records || []).some((r) => r.url && UI.normUrl(r.url) === UI.normUrl(a.followed))) return id;
    if (a.person) return ids.find((id) => id.label === a.person) || null;
    return null;
  }
  UI.postPerson = (p) => { const M = UI.M(); if (!M) return null; const a = accountsOf(M).find((x) => x.key === keyOf(p.platform, p.handle)) || { platform: p.platform, handle: p.handle, url: p.url }; return personOf(M, a); };
  /** The findings that say two accounts published the same text or link close in time, for one account. */
  UI.crossPostsOf = (platform, handle) => {
    const M = UI.M(); if (!M) return [];
    const k = keyOf(platform, handle);
    return findingsOf(M).filter((f) => f.category === "cross-posting" && f.details && (f.details["account a"] === k || f.details["account b"] === k));
  };

  const askFirst = (page) => page.append(K.empty("layers", "No posts were copied", "Posts are copied from the username you typed when you tick a posts collector, and from the accounts found for the best-matching person when “Copy the posts of found accounts” is on (it is on by default). Nothing is signed in and nothing private is read. Places that show posts only after a sign-in (X, TikTok, Facebook, LinkedIn, Threads) cannot be copied.", "start an investigation with a username, or tick a posts collector."));
  const tag = (text, cls) => el("span", { class: "tag" + (cls ? " " + cls : ""), text });
  const hasLoc = (p) => !!(p.place || p.lat || p.lon);
  const reach = (p) => (p.likes || 0) + (p.reposts || 0) * 2 + (p.replies || 0);
  const acctLabel = (a) => a.platform + " · @" + a.handle;
  const pressable = (node, fn) => {
    node.classList.add("clickable");
    node.setAttribute("tabindex", "0");
    node.setAttribute("role", "button");
    node.addEventListener("click", (e) => { if (e.target.closest("a, button, .post-img") && e.target.closest("a, button, .post-img") !== node) return; fn(e); });
    node.addEventListener("keydown", (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === node) { e.preventDefault(); fn(e); } });
    return node;
  };

  /** Right-hand list of the copied items that match, each opening its own post panel. */
  function showPostList(title, kicker, pred, extra) {
    const M = UI.M();
    const hit = postsOf(M).filter(pred);
    const ul = el("ul", { class: "plain" });
    for (const p of hit.slice(0, 40)) {
      const li = el("li", {}, el("span", { class: "muted num", text: K.date(p.time) + "  " }), el("b", { text: p.platform + " @" + p.handle + "  " }), el("span", { text: UI.clip(p.text || "", 140) }));
      ul.append(pressable(li, () => UI.showPost(p, hit)));
    }
    UI.showCard({ kicker, title, stats: [[hit.length, "copied items match"]], copy: title, sections: [...(extra || []), [hit.length > 40 ? UI.fmt("First 40 of {}", hit.length) : "Items", hit.length ? ul : K.hint("No copied item matches (the figure comes from the analysis, which may count more than was kept).")]], noteKey: "postfilter:" + kicker + ":" + title });
  }
  const mentions = (h) => { const n = String(h).toLowerCase().replace(/^@/, ""); return (p) => String(p.reply_to || "").toLowerCase().includes(n) || String(p.author || "").toLowerCase().includes(n) || String(p.text || "").toLowerCase().includes("@" + n); };

  // ------------------------------------------------------------ one account
  /** Show only this account's posts in the feed. */
  function feedOf(a) {
    Object.assign(f, { q: "", platform: "", kind: "", person: "", from: "", to: "", pics: false, loc: false, acct: a.key, view: "time", shown: 40 });
    UI.go("posts", "feed");
  }
  UI.showPostsOf = (platform, handle) => feedOf({ key: keyOf(platform, handle) });

  /** Card of one account: what was copied, where it was found, who it belongs to, its latest posts and the posts it shares. */
  function showSource(a) {
    const M = UI.M();
    const person = personOf(M, a);
    const acct = UI.findAccountFor ? UI.findAccountFor(a) : null;
    const actions = [];
    if (a.posts.length) { const b = UI.btn("Show its posts", { cls: "sm primary", icon: "layers" }); b.addEventListener("click", () => { UI.closeDrawer && UI.closeDrawer(); feedOf(a); }); actions.push(b); }
    if (acct) { const b = UI.btn("Open the account", { cls: "sm", icon: "at" }); b.addEventListener("click", () => UI.showAccount(acct)); actions.push(b); }
    if (person) { const b = UI.btn(UI.fmt("Open {}", UI.idLabel ? UI.idLabel(person) : person.label), { cls: "sm", icon: "id" }); b.addEventListener("click", () => UI.showIdentity(person)); actions.push(b); }
    const where = [];
    if (a.followed) where.push(["Found for the person at", a.followed]);
    else where.push(["How it was chosen", "the username you typed"]);
    if (person) where.push(["Belongs to", person.label]);
    if (a.url) where.push(["Posts read from", a.url]);
    const secs = [["Where it comes from", UI.kvTable(Object.fromEntries(where))]];
    if (a.notes.length) secs.push([a.gap ? "Why nothing was copied" : "Note", el("div", {}, ...a.notes.map((n) => el("p", { text: n })))]);
    if (a.posts.length) {
      const ul = el("ul", { class: "plain" });
      for (const p of a.posts.slice(0, 8)) ul.append(pressable(el("li", {}, el("span", { class: "muted num", text: K.date(p.time) + "  " }), el("span", { text: UI.clip(p.text || p.url || "", 140) })), () => UI.showPost(p, a.posts)));
      secs.push([a.posts.length > 8 ? UI.fmt("Latest 8 of {}", a.posts.length) : "Posts", ul]);
    }
    const cross = UI.crossPostsOf(a.platform, a.handle);
    if (cross.length) secs.push(["Same words or link on another account", el("ul", { class: "plain" }, ...cross.map((x) => pressable(el("li", {}, el("b", { text: x.details.accounts || x.source }), el("span", { class: "muted", text: "  " + UI.fmt("{} same text · {} same link", x.details["same text"] || 0, x.details["same link"] || 0) })), () => UI.showFinding(x))))]);
    UI.showCard({ kicker: "Posts · " + a.platform, title: "@" + a.handle, sub: a.gap ? "Not copied: this place shows posts only after a sign-in" : "",
      stats: [[a.count, "posts copied"], [K.date(a.oldest) || "—", "oldest"], [K.date(a.newest) || "—", "newest"], [a.pics || 0, "pictures"]],
      links: a.url ? [[a.url, "Open the account page"]] : [], actions, sections: secs, json: a.posts.length ? undefined : a, noteKey: "postsource:" + a.key });
  }
  UI.showPostSource = (platform, handle) => { const a = UI.postAccounts().find((x) => x.key === keyOf(platform, handle)); if (a) showSource(a); };

  /** What a person's (or one account's) posts add up to, for the person and account panels: accounts, latest posts, a way to the feed. */
  function postsBlock(M, accts, onAll) {
    const posts = accts.flatMap((a) => a.posts).sort((a, b) => String(b.time).localeCompare(String(a.time)));
    const box = el("div", { class: "posts-block" });
    if (accts.length > 1 || accts.some((a) => a.gap)) {
      box.append(el("div", { class: "chips" }, ...accts.map((a) => {
        const b = el("button", { type: "button", class: "pchip", "data-plat": plat(a.platform) }, el("b", { text: a.platform }), el("span", { translate: "no", text: "@" + a.handle }), el("span", { class: "num", text: a.gap ? "—" : UI.n(a.posts.length || a.count) }));
        b.addEventListener("click", () => showSource(a));
        return b;
      })));
    }
    if (posts.length) {
      const ul = el("ul", { class: "plain" });
      for (const p of posts.slice(0, 4)) ul.append(pressable(el("li", {}, el("span", { class: "muted num", text: K.date(p.time) + "  " }), el("b", { text: p.platform + "  " }), el("span", { text: UI.clip(p.text || p.url || "", 110) })), () => UI.showPost(p, posts)));
      box.append(ul);
      const b = UI.btn(UI.fmt("Show all {} posts", posts.length), { cls: "sm", icon: "layers" });
      b.addEventListener("click", () => { UI.closeDrawer && UI.closeDrawer(); onAll(); });
      box.append(b);
    } else box.append(K.hint("Nothing could be copied from these accounts; their cards say why."));
    return { node: box, count: posts.length };
  }
  UI.postsBlockFor = (id) => {
    const M = UI.M(); if (!M || !id) return null;
    const accts = accountsOf(M).filter((a) => { const p = personOf(M, a); return p && p.id === id.id; });
    if (!accts.length) return null;
    return postsBlock(M, accts, () => { Object.assign(f, { q: "", platform: "", kind: "", acct: "", person: String(id.id), from: "", to: "", pics: false, loc: false, view: "time", shown: 40 }); UI.go("posts", "feed"); });
  };
  UI.postsBlockForAccount = (platform, handle) => {
    const M = UI.M(); if (!M) return null;
    const a = accountsOf(M).find((x) => x.key === keyOf(platform, handle));
    return a ? postsBlock(M, [a], () => feedOf(a)) : null;
  };

  // ----------------------------------------------------------------- feed
  const f = { q: "", platform: "", kind: "", acct: "", person: "", from: "", to: "", pics: false, loc: false, sort: "new", view: "time", shown: 40 };
  function card(p, needle, M) {
    const href = p.url ? UI.safeHref(p.url) : null;
    const badges = el("span", { class: "post-badges" });
    if (hasLoc(p)) badges.append(el("span", { class: "badge-i", title: p.place || "Has coordinates" }, UI.icon("pin"), p.place ? UI.clip(p.place, 24) : "location"));
    if ((p.media || []).length) badges.append(el("span", { class: "badge-i", title: "Pictures in this post" }, UI.icon("image"), String((p.media || []).length)));
    if (p.likes) badges.append(el("span", { class: "badge-i", title: "Likes" }, UI.icon("pulse"), UI.n(p.likes)));
    const who = el("button", { type: "button", class: "post-who", title: "Open this account's card" }, el("b", { text: p.platform }), el("span", { text: "@" + p.handle }));
    who.addEventListener("click", (e) => { e.stopPropagation(); UI.showPostSource(p.platform, p.handle); });
    const person = UI.postPerson(p);
    let pbtn = null;
    if (person) {
      pbtn = el("button", { type: "button", class: "post-person", title: "Open the person this account belongs to" }, UI.icon("id"), el("span", { text: UI.clip(UI.idLabel ? UI.idLabel(person) : person.label, 28) }));
      pbtn.addEventListener("click", (e) => { e.stopPropagation(); UI.showIdentity(person); });
    }
    const head = el("div", { class: "post-h" }, who, p.kind && p.kind !== "post" ? tag(p.kind, p.kind === "boost" ? "weak" : "") : null, el("span", { class: "muted num", title: p.time || "", text: K.date(p.time) }),
      pbtn, badges.children.length ? badges : null, el("span", { class: "grow" }),
      href ? el("a", { class: "btn xs", href, target: "_blank", rel: "noopener noreferrer", title: "Open the original" }, UI.icon("external")) : null);
    const body = [];
    if (p.kind === "boost" && p.author) body.push(el("div", { class: "muted", text: "shared a post by " + p.author }));
    if (p.reply_to) body.push(el("div", { class: "muted", text: "replying to " + p.reply_to }));
    if (p.place) body.push(el("div", { class: "muted", text: "at " + p.place }));
    if (p.text) body.push(el("p", { class: "post-t" }, needle ? K.mark(p.text, needle) : document.createTextNode(p.text)));
    const foot = [];
    for (const t of p.tags || []) foot.push(el("span", { class: "tag" }, K.mark("#" + t.replace(/^#/, ""), needle)));
    if (p.likes || p.reposts || p.replies || p.views) foot.push(el("span", { class: "muted num", text: [p.views ? UI.fmt("{} views", UI.n(p.views)) : "", p.likes ? UI.fmt("{} likes", UI.n(p.likes)) : "", p.reposts ? UI.fmt("{} shares", UI.n(p.reposts)) : "", p.replies ? UI.fmt("{} replies", UI.n(p.replies)) : ""].filter(Boolean).join(" · ") }));
    const mediaItems = (p.media || []).slice(0, 4).map((u) => ({ url: u, sources: ["post by @" + p.handle + (p.url ? " · " + p.url : "")] }));
    const pics = mediaItems.map((it) => { const im = UI.queueImg(el("img", { class: "post-img", alt: "picture in the post" }), it.url); im.addEventListener("error", () => im.remove()); im.addEventListener("click", (e) => { e.stopPropagation(); UI.viewPhoto(it, mediaItems); }); return im; });
    const art = el("article", { class: "post", "data-plat": plat(p.platform), "aria-label": "Open the details of this post" }, head, ...body, pics.length ? el("div", { class: "post-pics" }, ...pics) : null, foot.length ? el("div", { class: "post-f" }, ...foot) : null);
    return pressable(art, () => UI.showPost(p, M ? postsOf(M) : null));
  }

  const feed = {
    id: "feed", label: "Posts", icon: "layers", group: "Copied", always: true,
    count: (M) => postsOf(M).length,
    render(page, M) {
      const all = postsOf(M);
      if (!all.length) { askFirst(page); return; }
      const accts = accountsOf(M).filter((a) => a.posts.length);
      const byKey = new Map(accts.map((a) => [a.key, a]));
      const platforms = [...new Set(all.map((p) => p.platform))].sort();
      const kinds = [...new Set(all.map((p) => p.kind).filter(Boolean))];
      const opt = (v, t, cur) => el("option", { value: v, text: t, selected: v === cur ? "" : null });
      const q = el("input", { type: "search", placeholder: "Search the copied text…", "aria-label": "Search the copied text", value: f.q });
      const sp = el("select", { "aria-label": "Place" }, opt("", "All places", f.platform), ...platforms.map((x) => opt(x, x, f.platform)));
      const sa = el("select", { "aria-label": "Account" }, opt("", "All accounts", f.acct), ...accts.map((a) => opt(a.key, acctLabel(a) + " (" + a.posts.length + ")", f.acct)));
      const sk = el("select", { "aria-label": "Kind" }, opt("", "All kinds", f.kind), ...kinds.map((x) => opt(x, x, f.kind)));
      const owner = new Map(accts.map((a) => [a.key, personOf(M, a)]));
      const owners = [...new Map([...owner.values()].filter(Boolean).map((id) => [String(id.id), id])).values()];
      const spp = owners.length ? el("select", { "aria-label": "Person" }, opt("", "All people", f.person), ...owners.map((id) => opt(String(id.id), UI.idLabel ? UI.idLabel(id) : id.label, f.person))) : null;
      const so = el("select", { "aria-label": "Order" }, opt("new", "Newest first", f.sort), opt("old", "Oldest first", f.sort), opt("reach", "Most reaction first", f.sort));
      const dFrom = el("input", { type: "date", "aria-label": "From date", value: f.from }), dTo = el("input", { type: "date", "aria-label": "To date", value: f.to });
      const cbPics = el("input", { type: "checkbox" }), cbLoc = el("input", { type: "checkbox" });
      cbPics.checked = f.pics; cbLoc.checked = f.loc;
      const views = el("div", { class: "segmented", role: "group", "aria-label": "Show as" });
      for (const [v, t, ic] of [["time", "Timeline", "clock"], ["acct", "By account", "at"], ["place", "By place", "layers"]]) {
        const b = el("button", { type: "button", class: "seg" + (f.view === v ? " on" : ""), "aria-pressed": f.view === v ? "true" : "false" }, UI.icon(ic), el("span", { text: t }));
        b.addEventListener("click", () => { f.view = v; f.shown = 40; for (const x of views.children) { x.classList.toggle("on", x === b); x.setAttribute("aria-pressed", x === b ? "true" : "false"); } draw(); });
        views.append(b);
      }
      // One chip per place: how many posts each gave, and a click filters to it.
      const chips = el("div", { class: "pchips", role: "group", "aria-label": "Places" });
      const drawChips = () => {
        chips.replaceChildren(...platforms.map((x) => {
          const n = all.filter((p) => p.platform === x).length;
          const b = el("button", { type: "button", class: "pchip" + (f.platform === x ? " on" : ""), "data-plat": plat(x), "aria-pressed": f.platform === x ? "true" : "false" }, el("b", { text: x }), el("span", { class: "num", text: UI.n(n) }));
          b.addEventListener("click", () => { f.platform = f.platform === x ? "" : x; sp.value = f.platform; f.shown = 40; draw(); });
          return b;
        }));
      };
      const list = el("div", { class: "postlist" });
      const more = el("button", { type: "button", class: "btn", text: "Show more" });
      const count = el("span", { class: "muted num", role: "status" });
      const clear = UI.btn("Clear filters", { cls: "sm ghost" });
      const top = UI.btn("Back to the top", { cls: "sm totop", icon: "chevron" });
      top.addEventListener("click", () => { const ws = document.getElementById("workspace"); (ws || window).scrollTo({ top: 0, behavior: "smooth" }); q.focus({ preventScroll: true }); });
      const filtered = () => {
        const needle = f.q.trim().toLowerCase();
        const rows = all.filter((p) => (!f.platform || p.platform === f.platform) && (!f.acct || keyOf(p.platform, p.handle) === f.acct) && (!f.person || String((owner.get(keyOf(p.platform, p.handle)) || {}).id) === f.person) && (!f.kind || p.kind === f.kind) &&
          (!f.from || K.date(p.time) >= f.from) && (!f.to || (K.date(p.time) && K.date(p.time) <= f.to)) &&
          (!f.pics || (p.media || []).length) && (!f.loc || hasLoc(p)) &&
          (!needle || (p.text || "").toLowerCase().includes(needle) || (p.tags || []).some((t) => t.toLowerCase().includes(needle)) || String(p.handle || "").toLowerCase().includes(needle)));
        if (f.sort === "old") rows.sort((a, b) => String(a.time || "~").localeCompare(String(b.time || "~")));
        else if (f.sort === "reach") rows.sort((a, b) => reach(b) - reach(a) || String(b.time).localeCompare(String(a.time)));
        else rows.sort((a, b) => String(b.time).localeCompare(String(a.time)));
        return { rows, needle };
      };
      // A group head: the account (or place), who it belongs to, how many posts and over which dates, and a way to see them all.
      const groupHead = (title, sub, n, onOpen, onAll, person) => {
        const h = el("div", { class: "pgroup-h" }, el("b", { text: title }), sub ? el("span", { class: "muted", text: sub }) : null, el("span", { class: "tag num", text: UI.fmt("{} posts", n) }));
        if (person) { const pb = el("button", { type: "button", class: "post-person" }, UI.icon("id"), el("span", { text: UI.clip(UI.idLabel ? UI.idLabel(person) : person.label, 28) })); pb.addEventListener("click", (e) => { e.stopPropagation(); UI.showIdentity(person); }); h.append(pb); }
        h.append(el("span", { class: "grow" }));
        if (onOpen) { const b = UI.btn("Details", { cls: "xs" }); b.addEventListener("click", (e) => { e.stopPropagation(); onOpen(); }); h.append(b); }
        if (onAll) { const b = UI.btn("Show all", { cls: "xs" }); b.addEventListener("click", (e) => { e.stopPropagation(); onAll(); }); h.append(b); }
        return h;
      };
      const draw = () => {
        drawChips();
        const { rows, needle } = filtered();
        const out = [];
        if (f.view === "time") {
          let month = "";
          for (const p of rows.slice(0, f.shown)) {
            const m = String(p.time || "").slice(0, 7);
            if (m !== month) { month = m; out.push(el("h4", { class: "post-month", text: m || "Undated" })); }
            out.push(card(p, needle, M));
          }
          more.hidden = rows.length <= f.shown;
        } else {
          const groups = new Map();
          for (const p of rows) {
            const k = f.view === "acct" ? keyOf(p.platform, p.handle) : p.platform;
            if (!groups.has(k)) groups.set(k, []);
            groups.get(k).push(p);
          }
          for (const [k, ps] of groups) {
            const a = f.view === "acct" ? byKey.get(k) : null;
            const range = [K.date(ps[ps.length - 1].time), K.date(ps[0].time)].filter(Boolean);
            const sub = range.length ? (f.sort === "new" ? range.join(" → ") : range.reverse().join(" → ")) : "";
            const head = f.view === "acct"
              ? groupHead(a ? acctLabel(a) : k, sub, ps.length, a ? () => showSource(a) : null, ps.length > 5 ? () => { f.acct = k; sa.value = k; f.view = "time"; for (const x of views.children) x.classList.toggle("on", x === views.children[0]); draw(); } : null, a ? personOf(M, a) : null)
              : groupHead(k, UI.fmt("{} accounts", new Set(ps.map((p) => keyOf(p.platform, p.handle))).size) + (sub ? " · " + sub : ""), ps.length, null, ps.length > 5 ? () => { f.platform = k; sp.value = k; f.view = "time"; for (const x of views.children) x.classList.toggle("on", x === views.children[0]); draw(); } : null);
            out.push(el("section", { class: "pgroup", "data-plat": plat(f.view === "acct" ? (a ? a.platform : "") : k) }, head, ...ps.slice(0, 5).map((p) => card(p, needle, M))));
          }
          more.hidden = true;
        }
        list.replaceChildren(...out);
        count.textContent = UI.fmt("{} of {}", UI.n(rows.length), UI.n(all.length));
        top.hidden = rows.length <= 10;
        clear.hidden = !(f.q || f.platform || f.acct || f.person || f.kind || f.from || f.to || f.pics || f.loc);
        if (!rows.length) {
          const b = UI.btn("Clear filters", { cls: "sm" });
          b.addEventListener("click", () => clear.click());
          list.append(el("p", { class: "hint", text: "Nothing matches. " }, b));
        }
      };
      const bind = (node, ev, fn) => node.addEventListener(ev, () => { fn(); f.shown = 40; draw(); });
      bind(q, "input", () => (f.q = q.value));
      bind(sp, "change", () => (f.platform = sp.value));
      bind(sa, "change", () => (f.acct = sa.value));
      if (spp) bind(spp, "change", () => (f.person = spp.value));
      bind(sk, "change", () => (f.kind = sk.value));
      bind(so, "change", () => (f.sort = so.value));
      bind(dFrom, "change", () => (f.from = dFrom.value));
      bind(dTo, "change", () => (f.to = dTo.value));
      bind(cbPics, "change", () => (f.pics = cbPics.checked));
      bind(cbLoc, "change", () => (f.loc = cbLoc.checked));
      clear.addEventListener("click", () => { Object.assign(f, { q: "", platform: "", acct: "", person: "", kind: "", from: "", to: "", pics: false, loc: false, shown: 40 }); q.value = ""; sp.value = ""; sa.value = ""; if (spp) spp.value = ""; sk.value = ""; dFrom.value = ""; dTo.value = ""; cbPics.checked = false; cbLoc.checked = false; draw(); });
      more.addEventListener("click", () => { f.shown += 40; draw(); });
      const typed = accts.filter((a) => !a.followed).length, found = accts.length - typed;
      const gaps = accountsOf(M).filter((a) => a.gap).length;
      page.append(K.stats([[all.length, "posts copied", { lead: true }], [accts.length, "accounts"], [platforms.length, "places"], [found, "found for the person"], gaps ? [gaps, "places that need a sign-in"] : null]));
      page.append(K.hint("Copied as it was public, without signing in. It is evidence kept with this case; it is not analysed for religion, health, sexual orientation or political affiliation."));
      page.append(chips, el("div", { class: "ftool" }, q, sp, sa, spp, sk, so, count, clear),
        el("div", { class: "post-tools" }, views, el("label", {}, el("span", { text: "From" }), dFrom), el("label", {}, el("span", { text: "To" }), dTo),
          el("label", {}, cbPics, el("span", { text: "Has pictures" })), el("label", {}, cbLoc, el("span", { text: "Has location" }))),
        list, more, top);
      draw();
    },
  };

  // -------------------------------------------------------------- accounts
  const sources = {
    id: "sources", label: "Accounts & sources", icon: "at", group: "Copied", always: true, count: (M) => accountsOf(M).length,
    render(page, M) {
      const accts = accountsOf(M);
      if (!accts.length) { askFirst(page); return; }
      const read = accts.filter((a) => !a.gap), gaps = accts.filter((a) => a.gap);
      page.append(K.hint("Every account posts were copied from: the ones you typed and the ones found for the person. A card opens what was copied, where the account was found and who it belongs to; a place that is partial or empty says why."));
      const grid = el("div", { class: "acct-tiles" });
      for (const a of read) {
        const person = personOf(M, a);
        const t = el("article", { class: "acct-tile", "data-plat": plat(a.platform) },
          el("div", { class: "at-h" }, el("b", { text: a.platform }), a.followed ? tag("found", "ok") : tag("typed"), el("span", { class: "grow" }), el("span", { class: "num big", text: UI.n(a.posts.length || a.count) })),
          el("div", { class: "at-handle", translate: "no", text: "@" + a.handle }),
          person ? el("div", { class: "muted", text: UI.fmt("belongs to {}", UI.idLabel ? UI.idLabel(person) : person.label) }) : null,
          el("div", { class: "muted num", text: [K.date(a.oldest), K.date(a.newest)].filter(Boolean).join(" → ") || (a.notes[0] ? UI.clip(a.notes[0], 80) : "") }),
          el("div", { class: "at-f" }, a.pics ? el("span", { class: "badge-i" }, UI.icon("image"), String(a.pics)) : null, a.places ? el("span", { class: "badge-i" }, UI.icon("pin"), String(a.places)) : null, UI.crossPostsOf(a.platform, a.handle).length ? el("span", { class: "badge-i", title: "Shares posts with another account" }, UI.icon("link"), String(UI.crossPostsOf(a.platform, a.handle).length)) : null));
        grid.append(pressable(t, () => showSource(a)));
      }
      if (read.length) page.append(K.panel(UI.fmt("Accounts read ({})", read.length), "at", grid));
      if (gaps.length) {
        page.append(K.panel(UI.fmt("Found, but they show posts only after a sign-in ({})", gaps.length), "key",
          el("ul", { class: "plain" }, ...gaps.map((a) => pressable(el("li", {}, el("b", { text: a.platform + "  " }), el("span", { translate: "no", text: "@" + a.handle }), el("span", { class: "muted", text: personOf(M, a) ? "  · " + UI.fmt("belongs to {}", (UI.idLabel ? UI.idLabel(personOf(M, a)) : personOf(M, a).label)) : "" })), () => showSource(a)))),
          K.hint("ARGUS never signs in, so these posts are not copied. Open the account in your own browser if you need them.")));
      }
      page.append(K.panel("Where the items came from", "tool", K.table([{ label: "Place", get: (x) => x.platform }, { label: "Account", get: (x) => x.handle }, { label: "Chosen", get: (x) => (x.followed ? "found" : "typed") }, { label: "Items", cls: "r", get: (x) => x.posts.length || x.count },
        { label: "From", get: (x) => K.date(x.oldest) }, { label: "To", get: (x) => K.date(x.newest) }, { label: "Note", get: (x) => x.notes.join(" · ") }], accts, { onRow: showSource })));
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


  UI.defineTab({ id: "posts", label: "Posts", icon: "layers", count: (M) => postsOf(M).length, sections: [feed, sources, activity, topics] });
})();
