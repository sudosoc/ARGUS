"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Shared pieces of the person views: the profile block of one account (picture, name, handle, bio, public numbers, links,
// badges), the title of a person who has no display name, compact numbers, and the words of the resolver's merge codes and
// match chips. Sentences that carry values are built here from fixed templates (UI.fmt) so Arabic mode shows them whole,
// instead of a translated frame around English words.
(function () {
  const { el } = UI;
  const AR = UI.lang === "ar";
  const lc = (s) => String(s || "").toLowerCase();

  /**
   * Fills a fixed English template ("{} and {} …") with values, in the interface language. The Arabic template is taken from
   * the dictionary (i18n-ar.js); values are never translated. Returns a span the page translator leaves alone.
   */
  UI.fmt = function fmt(template, ...args) {
    const t = (AR && UI.AR && UI.AR[template]) || template;
    let i = 0;
    return t.replace(/\{\}/g, () => String(args[i++] ?? ""));
  };
  const said = (template, ...args) => el("span", { translate: "no", text: UI.fmt(template, ...args) });
  /** A fixed English word or phrase in the interface language (the dictionary entry, or the English when there is none). */
  UI.word = (s) => (AR && UI.AR && UI.AR[s]) || s;

  // ---------------------------------------------------------------- numbers
  /** The number at the start of a count as a page writes it: "1,234", "1.2K", "3 M", "56 members, 3 online". null when none. */
  UI.statNumber = function statNumber(v) {
    if (typeof v === "number") return Number.isFinite(v) ? v : null;
    const m = /^\s*(\d[\d,.\s]*)([kmb])?(?![a-z])/i.exec(String(v || ""));
    if (!m) return null;
    let s = m[1].replace(/[\s,.]+$/, "").replace(/\s+/g, "");
    if (/^\d{1,3}(\.\d{3})+$/.test(s)) s = s.replace(/\./g, ""); // 1.234.567 written with dots
    if (/^\d{1,3},\d{1,2}$/.test(s)) s = s.replace(",", "."); // "1,5 K": a decimal comma, not a thousands separator
    else s = s.replace(/,/g, "");
    let n = parseFloat(s);
    if (!Number.isFinite(n)) return null;
    const mul = { k: 1e3, m: 1e6, b: 1e9 }[lc(m[2])];
    if (mul) n *= mul;
    return n > 1e15 ? null : n;
  };
  const SUFFIX = AR ? { K: " ألف", M: " مليون", B: " مليار" } : { K: "K", M: "M", B: "B" };
  /** 1234 → "1.2K", 12 → "12" (Arabic mode: "1.2 ألف"). */
  UI.compactNum = function compactNum(n) {
    if (n == null || !Number.isFinite(n)) return "";
    const a = Math.abs(n);
    const one = (x, s) => (Math.round(x * 10) / 10).toString().replace(/\.0$/, "") + SUFFIX[s];
    if (a >= 1e9) return one(n / 1e9, "B");
    if (a >= 1e6) return one(n / 1e6, "M");
    if (a >= 1e4) return one(n / 1e3, "K");
    if (a >= 1e3) return UI.n(Math.round(n));
    return String(Math.round(n * 10) / 10);
  };
  /** A count as the page wrote it, made compact; the raw text when it holds no number. */
  UI.statText = (v) => { const n = UI.statNumber(v); return n == null ? String(v ?? "") : UI.compactNum(n); };

  // Public numbers of an account, in the order they are shown, with their labels (stable keys of Record.Stats).
  const STATS = [["followers", "followers"], ["following", "following"], ["posts", "posts"], ["subscribers", "subscribers"], ["members", "members"],
    ["audience", "audience"], ["friends", "friends"], ["likes", "likes"], ["videos", "videos"], ["long_videos", "long videos"], ["threads", "threads"],
    ["photos", "photos"], ["files", "files"], ["repos", "repositories"], ["gists", "gists"], ["stars", "stars"], ["packages", "packages"],
    ["projects", "projects"], ["karma", "karma"], ["link_karma", "link karma"], ["comment_karma", "comment karma"], ["reputation", "reputation"]];
  UI.STAT_LABELS = Object.fromEntries(STATS);
  /** [[key, label, raw value]] of the numbers an account shows, in display order. */
  UI.statList = (stats) => STATS.filter(([k]) => stats && stats[k] != null && stats[k] !== "").map(([k, l]) => [k, l, stats[k]]);

  /** A row of compact numbers: "12 followers · 46 following · 0 posts". The full value is the tooltip. */
  UI.statLine = function statLine(stats, max) {
    const list = UI.statList(stats).slice(0, max || 6);
    if (!list.length) return null;
    return el("div", { class: "acctstats" }, ...list.map(([, l, v]) => el("span", { class: "acctstat", title: l + ": " + v },
      el("b", { class: "num", text: UI.statText(v) }), el("span", { class: "acctstat-l", text: l }))));
  };

  // ---------------------------------------------------------------- titles
  /** The handle that names a person who has no display name: the username you gave when the person has it, else the first account's. */
  UI.idHandle = function idHandle(id) {
    const typed = lc(((UI.S && UI.S.target) || {}).username).replace(/^@/, "");
    const hs = [];
    for (const a of id.accounts || []) if (a.handle) hs.push(String(a.handle).replace(/^@/, ""));
    for (const f of id.usernames || []) { const v = String(f.value || ""); const h = v.includes(":") ? v.split(":").pop() : v; if (h) hs.push(h.replace(/^@/, "")); }
    return hs.find((h) => lc(h) === typed) || hs[0] || "";
  };
  /** {title, noName}: the person's name, or "@handle" with noName set when no display name is stated (only a handle, or nothing). */
  UI.idName = function idName(id) {
    const n = String(((id.names || [])[0] || {}).value || "").trim();
    const h = UI.idHandle(id);
    if (n && lc(n).replace(/^@/, "") !== lc(h)) return { title: n, noName: false };
    return h ? { title: "@" + h, noName: true } : { title: n || "Unnamed profile", noName: !n };
  };
  /** The resolver's one-line label, with "@handle" in place of "Unnamed profile". */
  UI.idLabel = function idLabel(id) {
    const l = String((id && id.label) || "");
    if (!id) return l;
    if (!l || l.startsWith("Unnamed profile")) { const h = UI.idHandle(id); if (h) return "@" + h + l.slice("Unnamed profile".length); }
    return l || "Unnamed profile";
  };
  /** The label of a related person, from the identity itself when it is in the case. */
  UI.relLabel = (r) => { const o = ((UI.S && UI.S.identities) || []).find((x) => x.id === r.id); return o ? UI.idLabel(o) : r.label; };

  // ---------------------------------------------------------------- reasons
  const MATCHED = {
    name: "matches the name you gave", "name (partial)": "partly matches the name you gave", "e-mail": "matches the e-mail you gave",
    phone: "matches the phone number you gave", username: "matches the username you gave", alias: "matches the alias you gave",
    domain: "matches the domain you gave", company: "matches the company you gave", location: "matches the location you gave",
    "profile link": "matches a profile link you gave", "linked by identifier": "linked to your input by a shared identifier",
    "linked by a shared picture": "linked to your input by a shared picture", "linked by name and details": "linked to your input by name and details",
  };
  /** The words of one item of Identity.matched. */
  UI.matchedText = (m) => UI.word(MATCHED[m] || "matches: " + m);
  /** A chip for one item of Identity.matched. */
  UI.matchedChip = (m) => el("span", { class: "chip strong", translate: "no" }, UI.icon("check"), el("span", { class: "chip-v", text: UI.matchedText(m) }));

  const VERDICT = { same: "same person", likely: "likely the same", possible: "possibly the same", unlikely: "unlikely the same" };
  UI.verdictText = (v) => UI.word(VERDICT[v] || v);

  const WHAT = { location: "location", employer: "employer", school: "school", "e-mail domain": "e-mail domain", "bio text": "bio text" };
  const whatList = (xs) => xs.map((w) => UI.word(WHAT[w] || w)).join(AR ? "، " : ", ");
  const platOf = (p, a, b) => (lc(p) === lc(a) ? a : lc(p) === lc(b) ? b : p);

  /** The sentence of one merge (Identity.merges[i]) from its code; the stored English reason for older cases. */
  UI.mergeText = function mergeText(m) {
    const a = m.args || [];
    const [A, B] = a;
    const same = /_same$/.test(m.code || "");
    switch (m.code) {
      case "shared_key": case "shared_key_same": {
        const kind = a[2], v1 = a[3] || "", v2 = a[4] || "";
        if (kind === "email") return said(same ? "Two readings of the same {} account show the e-mail address {}" : "{} and {} show the same e-mail address {}", ...(same ? [A, v1] : [A, B, v1]));
        if (kind === "phone") return said(same ? "Two readings of the same {} account show the phone number {}" : "{} and {} show the same phone number {}", ...(same ? [A, v1] : [A, B, v1]));
        if (kind === "site") return said(same ? "Two readings of the same {} account link to the personal site {}" : "{} and {} link to the same personal site {}", ...(same ? [A, v1] : [A, B, v1]));
        if (kind === "acct") return said(same ? "Two readings of the same {} account @{} agree" : "{} and {} point to the same {} account @{}", ...(same ? [platOf(v1, A, B), v2] : [A, B, platOf(v1, A, B), v2]));
        if (kind === "id") return said(same ? "Two readings of the same {} account carry the same {} identifier {}" : "{} and {} carry the same {} identifier {}", ...(same ? [A, v1, v2] : [A, B, v1, v2]));
        break;
      }
      case "same_picture": return said("{} and {} use the same profile picture", A, B);
      case "same_picture_same": return said("Two readings of the same {} account use the same profile picture", A);
      case "same_name": case "same_name_handle": {
        const what = a.slice(2);
        const s = what.length ? UI.fmt("{} and {} state the same name, and their {} agree", A, B, whatList(what)) : UI.fmt("{} and {} state the same name", A, B);
        return el("span", { translate: "no", text: s + (m.code === "same_name_handle" ? " " + UI.word("(the same handle on both is not counted as evidence)") : "") });
      }
    }
    return el("span", { text: m.reason || "" });
  };
  const MKIND = { identifier: "shared identifier", picture: "same picture", name: "same name and details" };
  UI.mergeKind = (k) => MKIND[k] || k;

  /** Words of Identity.notes (codes). */
  UI.noteText = function noteText(n) {
    const a = n.args || [];
    if (n.code === "duplicate_of") return said("Looks like a duplicate of the better-matching person #{} (same platform, same details)", a[0]);
    if (n.code === "name_borrowed") return said("The name is taken from the {} account with the same handle; the accounts were not merged", a[0]);
    return null;
  };

  // ---------------------------------------------------------------- account block
  const host = (u) => { try { const x = new URL(u); return (x.hostname.replace(/^www\./, "") + x.pathname.replace(/\/$/, "")).slice(0, 48); } catch (e) { return UI.clip(u, 48); } };
  const tb = (icon, text, title) => el("span", { class: "tbadge", title }, UI.icon(icon), text);

  /**
   * The profile block of one account (Identity.accounts[i]): picture, display name (or the handle), @handle and platform,
   * verified / private badges, bio, public numbers, the links it lists, career lines (LinkedIn) and a link to the profile.
   * opts.onOpen: what clicking the name does (the account panel); opts.compact: fewer lines.
   */
  UI.accountBlock = function accountBlock(a, opts = {}) {
    const box = el("div", { class: "acctblk" + (opts.compact ? " compact" : "") });
    const handle = String(a.handle || "").replace(/^@/, "");
    const ph = el("span", { class: "acctblk-photo none" }, UI.icon("user"));
    if (a.photo) {
      const img = UI.queueImg(el("img", { class: "acctblk-photo", alt: "profile picture", loading: "lazy", tabindex: "0", role: "button", title: "Open full screen" }), a.photo);
      const open = () => UI.viewPhoto({ url: a.photo, sources: [a.platform + (handle ? " @" + handle : "")] });
      img.addEventListener("load", () => ph.replaceWith(img));
      img.addEventListener("click", open);
      img.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } });
    }
    const title = a.name || (handle ? "@" + handle : a.platform);
    const nameEl = opts.onOpen ? el("button", { type: "button", class: "acctblk-name linkish", title: "Open this account", text: title }) : el("b", { class: "acctblk-name", text: title });
    if (opts.onOpen) nameEl.addEventListener("click", opts.onOpen);
    const badges = [a.verified ? tb("check", "verified", "The platform marks this account as verified") : null, a.private ? tb("shield", "private", "Only the card of this account is public") : null, a.self && opts.showSelf ? tb("user", "own profile", "Stated in the person's own profile") : null].filter(Boolean);
    const sub = el("div", { class: "acctblk-sub" }, a.name && handle ? el("span", { class: "mono", text: "@" + handle }) : null, a.name && handle ? " · " : null, el("span", { text: a.platform }));
    const href = UI.safeHref(a.url);
    const go = href ? el("a", { class: "btn icon-btn xs", href, target: "_blank", rel: "noopener noreferrer", title: "Open the profile", "aria-label": "Open the profile" }, UI.icon("external")) : null;
    box.append(el("div", { class: "acctblk-head" }, ph, el("div", { class: "acctblk-id" }, el("div", { class: "acctblk-top" }, nameEl, ...badges), sub), go));
    if (a.headline) box.append(el("div", { class: "acctblk-line", text: a.headline }));
    if (a.bio && a.bio !== a.headline) box.append(el("p", { class: "acctblk-bio", text: UI.clip(a.bio, opts.compact ? 160 : 320) }));
    const st = UI.statLine(a.stats, opts.compact ? 4 : 8);
    if (st) box.append(st);
    const kv = [];
    if (a.location) kv.push(["Location", a.location]);
    if ((a.employers || []).length) kv.push(["Works at", a.employers.slice(0, 4).join(", ")]);
    if ((a.education || []).length) kv.push(["Studied at", a.education.slice(0, 3).join(", ")]);
    if (kv.length) box.append(el("div", { class: "acctblk-kv" }, ...kv.map(([k, v]) => el("div", {}, el("span", { class: "muted", text: k }), " ", el("span", { text: v })))));
    const sites = (a.websites || []).map((u) => [u, UI.safeHref(/^https?:\/\//i.test(u) ? u : "https://" + u)]).filter(([, h]) => h);
    if (sites.length) box.append(el("div", { class: "acctblk-links" }, ...sites.slice(0, 5).map(([u, h]) => el("a", { class: "chip", href: h, target: "_blank", rel: "noopener noreferrer", title: u }, UI.icon("link"), el("span", { class: "chip-v", text: host(u) })))));
    if ((a.readers || []).length > 1 && !opts.compact) box.append(el("div", { class: "acctblk-from", title: a.readers.join("\n"), text: UI.fmt("read by {} collectors", a.readers.length) }));
    return box;
  };

  /** The account panel for a summary, when the report holds that account. */
  UI.reportAccountFor = function reportAccountFor(a) {
    const M = UI.M && UI.M();
    const list = ((M && M.rep) || (UI.S && UI.S.report) || {}).accounts || [];
    const h = lc(a.handle).replace(/^@/, "");
    const p = lc(a.platform).replace(/[^a-z0-9]/g, "");
    return list.find((x) => lc(x.platform).replace(/[^a-z0-9]/g, "") === p && lc(x.handle).split("@")[0] === h) || list.find((x) => a.url && x.url === a.url) || null;
  };

  /** The account blocks of a person, at most max before a "show all" button; null when the identity has no account summaries. */
  UI.accountBlocks = function accountBlocks(id, max) {
    const list = id.accounts || [];
    if (!list.length) return null;
    const wrap = el("div", { class: "acctlist" });
    const add = (a) => { const full = UI.reportAccountFor(a); wrap.append(UI.accountBlock(a, { onOpen: full && UI.showAccount ? () => UI.showAccount(full) : null })); };
    const cap = max || list.length;
    list.slice(0, cap).forEach(add);
    if (list.length > cap) {
      const more = UI.btn(UI.fmt("Show all {} accounts", list.length), { cls: "sm ghost" });
      more.addEventListener("click", () => { more.remove(); list.slice(cap).forEach(add); });
      wrap.append(more);
    }
    return wrap;
  };

  /** Records that are not one of the person's accounts (a website, a CV, pasted text). */
  UI.otherRecords = function otherRecords(id) {
    const accs = id.accounts || [];
    const norm = (u) => lc(u).replace(/^https?:\/\/(www\.)?/, "").replace(/\/+$/, "");
    return (id.records || []).filter((r) => !accs.some((a) => (a.url && r.url && norm(a.url) === norm(r.url)) || (lc(a.platform) === lc(r.platform) && (a.readers || []).some((x) => x.endsWith(": " + r.source) || x === r.source))));
  };
})();
