"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Review queue: the questions the case itself raises (a merge the resolver made, two accounts that may be one person, two
// people who fit about equally, a lead nobody followed), answered one at a time with one key. The verdict is the analyst's own,
// saved with the case, dated and undoable. It never changes a confidence figure; "keep apart" is also an identity split.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const pct = (x) => Math.round((x || 0) * 100);
  const undo = [], redo = []; // each entry: { add: [decision], remove: [decision] } (the inverse is built when it is used)
  let skipped = new Set(), host = null, cur = null;

  const rep = () => (UI.S && UI.S.report) || null;
  const decided = () => (rep() && rep().decisions) || [];
  const keyOf = (d) => [d.kind, d.ref, d.ref2 || ""].join("\u0000");
  const verdictOf = (kind, ref, ref2) => decided().find((d) => keyOf(d) === keyOf({ kind, ref, ref2 }));

  /** The open questions, most informative first: a question near 50% (and one that more of the case depends on) teaches the most. */
  UI.reviewQueue = function reviewQueue(M) {
    const r = (M && M.rep) || rep() || {};
    const out = [];
    const add = (q) => { if (!verdictOf(q.kind, q.ref, q.ref2)) out.push(q); };
    const gain = (score, weight) => (1 - Math.abs((score == null ? 0.5 : score) - 0.5) * 2) * (1 + (weight || 0) / 10);
    const ids = (M && M.ids) || r.identities || [];
    ids.forEach((id) => {
      (id.merges || []).forEach((m) => {
        const a = (id.records || [])[m.a], b = (id.records || [])[m.b];
        if (!a || !b || !a.key || !b.key || (m.strength || 0) >= 0.9) return; // a shared identifier is not a judgement call
        add({ type: "merge", kind: "merge", ref: a.key, ref2: b.key, label: `${a.platform} + ${b.platform}`, score: m.strength, gain: gain(m.strength, (id.records || []).length), id, m, a, b, canApart: true });
      });
    });
    for (const c of r.correlations || []) {
      if (c.verdict !== "likely" && c.verdict !== "possible") continue;
      add({ type: "corr", kind: "account", ref: c.a, ref2: c.b, label: `${c.a} + ${c.b}`, score: c.score, gain: gain(c.score, 2), c });
    }
    const near = ids.filter((i) => !i.weak).slice(0, 2);
    if (near.length === 2 && Math.abs((near[0].score || 0) - (near[1].score || 0)) < 0.15) {
      for (const id of near) {
        const key = ((id.records || [])[0] || {}).key || UI.idLabel(id);
        add({ type: "person", kind: "person", ref: key, label: UI.idLabel(id), score: id.score, gain: gain(id.score, 6), id });
      }
    }
    for (const o of r.offers || []) add({ type: "offer", kind: "lead", ref: o.value, label: o.value, score: o.trust === "weak" ? 0.3 : 0.5, gain: gain(o.trust === "weak" ? 0.3 : 0.5, 1), o });
    return out.sort((x, y) => y.gain - x.gain);
  };

  async function send(op, label) {
    const S = UI.S;
    const d = await UI.api(`/api/scans/${S.id}/decisions`, { method: "POST", body: JSON.stringify(op) });
    if (S.report) { S.report.decisions = d.decisions; S.report.identity_splits = d.splits; S.report.identities = d.identities; S.report.ambiguity = d.ambiguity; }
    if (UI.onIdentities) UI.onIdentities({ identities: d.identities, ambiguity: d.ambiguity });
    if (label) UI.toast(label);
  }
  const dec = (q, verdict) => ({ kind: q.kind, ref: q.ref, ref2: q.ref2 || "", verdict, label: UI.clip ? UI.clip(q.label, 280) : q.label });

  async function decide(q, verdict) {
    const d = dec(q, verdict);
    try {
      await send({ add: [d] });
      undo.push({ add: [d], remove: [] }); redo.length = 0;
      UI.toast({ confirm: "Marked as the subject", reject: "Marked as not the subject", apart: "The two are kept apart" }[verdict] || "Saved", { action: { label: "Undo", run: () => stepBack() } });
      draw();
    } catch (e) { UI.toast("Could not save: " + e.message); }
  }
  async function stepBack() {
    const op = undo.pop();
    if (!op) return;
    try { await send({ remove: op.add }); redo.push(op); draw(); } catch (e) { undo.push(op); UI.toast("Could not undo: " + e.message); }
  }
  async function stepForward() {
    const op = redo.pop();
    if (!op) return;
    try { await send({ add: op.add }); undo.push(op); draw(); } catch (e) { redo.push(op); UI.toast("Could not redo: " + e.message); }
  }
  async function withdraw(d) {
    try { await send({ remove: [d] }); undo.push({ add: [], remove: [d] }); draw(); } catch (e) { UI.toast("Could not undo: " + e.message); }
  }

  const acct = (k) => ((rep() && rep().accounts) || []).find((a) => a.key === k);
  const side = (title, sub, a) => el("div", { class: "rv-side" }, el("b", { translate: "no", text: title }), el("span", { class: "muted", translate: "no", text: sub || "" }),
    a && UI.safeHref(a.url) ? el("a", { href: UI.safeHref(a.url), target: "_blank", rel: "noopener noreferrer", class: "mono", text: UI.clip ? UI.clip(a.url, 70) : a.url }) : null);

  function body(q) {
    const wrap = el("div", { class: "rv-body" });
    if (q.type === "merge") {
      wrap.append(el("div", { class: "rv-pair" }, side(q.a.platform, q.a.source, q.a), el("span", { class: "rv-vs", text: "↔" }), side(q.b.platform, q.b.source, q.b)),
        el("p", { class: "rv-why" }, el("span", { class: "tag", text: UI.fmt("{}% evidence", pct(q.score)) }), " ", UI.mergeText ? UI.mergeText(q.m) : q.m.reason),
        K.hint("The resolver put these two records in one person. Keeping them apart re-resolves the people from what is already collected; nothing is fetched."));
    } else if (q.type === "corr") {
      const A = acct(q.c.a), B = acct(q.c.b);
      wrap.append(el("div", { class: "rv-pair" }, side(A ? A.platform + " · @" + A.handle : q.c.a, A && A.name, A), el("span", { class: "rv-vs", text: "↔" }), side(B ? B.platform + " · @" + B.handle : q.c.b, B && B.name, B)),
        el("p", { class: "rv-why" }, el("span", { class: "tag", text: pct(q.c.score) + "% " + q.c.verdict })),
        el("ul", { class: "plain" }, ...(q.c.signals || []).filter((s) => s.kind !== "against").slice(0, 4).map((s) => el("li", { text: s.reason })),
          ...(q.c.signals || []).filter((s) => s.kind === "against").slice(0, 2).map((s) => el("li", { class: "muted", text: "Against: " + s.reason }))),
        q.c.caveat ? K.hint(q.c.caveat) : null);
    } else if (q.type === "person") {
      wrap.append(el("p", { class: "rv-why" }, el("span", { class: "tag", text: UI.fmt("{}% match to what you gave", pct(q.score)) })),
        (q.id.matched || []).length ? el("p", { class: "muted", text: "Matches what you gave: " + q.id.matched.join(", ") }) : null,
        el("p", { class: "muted", translate: "no", text: (q.id.records || []).map((x) => x.platform).slice(0, 5).join(", ") }),
        K.hint("Two people fit about equally. Marking one as the subject is your decision, kept with the date; it does not change the scores."));
    } else {
      wrap.append(el("p", { class: "rv-why" }, el("b", { class: "mono", text: q.o.value }), " ", el("span", { class: "tag", text: q.o.type })), el("p", { class: "muted", text: q.o.why || "" }),
        q.o.source ? el("p", { class: "muted", text: "Source: " + q.o.source }) : null,
        K.hint("Nothing is sent. “Worth following” keeps your decision and offers the plan step; “Not relevant” hides it from this list."));
    }
    return wrap;
  }

  function draw() {
    if (!host || !host.isConnected) return;
    const M = UI.M ? UI.M() : null;
    const queue = UI.reviewQueue(M);
    const open = queue.filter((q) => !skipped.has(q.kind + q.ref + (q.ref2 || "")));
    host.replaceChildren();
    cur = open[0] || null;
    const done = decided();
    host.append(el("div", { class: "rv-head" }, el("b", { class: "num", text: UI.fmt("{} open", UI.n(queue.length)) }), el("span", { class: "muted", text: UI.fmt("{} decided", UI.n(done.length)) }),
      el("span", { class: "grow" }),
      (() => { const b = UI.btn("Undo", { cls: "sm ghost", title: "Take back the last decision (u)" }); b.disabled = !undo.length; b.addEventListener("click", stepBack); return b; })(),
      (() => { const b = UI.btn("Redo", { cls: "sm ghost", title: "Put it back (z)" }); b.disabled = !redo.length; b.addEventListener("click", stepForward); return b; })()));
    if (!cur) {
      host.append(K.empty("check", queue.length ? "You skipped the rest" : "Nothing is waiting for a decision", queue.length ? "Skipped questions come back when you reopen this page." : "Questions appear here when the case has a merge, a close pair of accounts or people, or a lead you can judge.", ""));
      if (skipped.size) { const b = UI.btn("Show skipped again", { cls: "sm" }); b.addEventListener("click", () => { skipped = new Set(); draw(); }); host.append(el("div", { class: "detail-actions" }, b)); }
    } else {
      const q = cur;
      const btn = (label, cls, verdict, key) => { const b = el("button", { type: "button", class: "btn " + cls }, el("span", { text: label }), el("kbd", { text: key })); b.addEventListener("click", () => act(verdict)); return b; };
      host.append(el("article", { class: "rv-card", "aria-live": "polite" },
        el("div", { class: "rv-kicker muted", text: { merge: "A merge the resolver made", corr: "Two accounts that may be one person", person: "Is this the subject?", offer: "A lead nobody followed" }[q.type] }),
        el("h4", { class: "rv-title", translate: "no", text: q.label }), body(q),
        el("div", { class: "rv-actions" },
          q.type === "offer" ? btn("Worth following", "primary", "confirm", "y") : q.type === "person" ? btn("This is the subject", "primary", "confirm", "y") : btn("Same person", "primary", "confirm", "y"),
          q.type === "offer" ? btn("Not relevant", "", "reject", "n") : q.type === "person" ? btn("Not the subject", "", "reject", "n") : btn("Different people", "", "reject", "n"),
          q.canApart ? btn("Keep apart", "", "apart", "a") : null,
          (() => { const b = el("button", { type: "button", class: "btn ghost" }, el("span", { text: "Skip" }), el("kbd", { text: "s" })); b.addEventListener("click", skip); return b; })()),
        el("p", { class: "hint", text: "Your decision is saved with the case, dated, and can be undone. It never changes a score." })));
      if (open.length > 1) host.append(el("p", { class: "muted rv-next", text: UI.fmt("Next: {}", open[1].label) }));
    }
    if (done.length) {
      const list = el("div", { class: "rv-done" });
      for (const d of done.slice().reverse()) {
        const b = UI.btn("Undo", { cls: "sm ghost" });
        b.addEventListener("click", () => withdraw(d));
        list.append(el("div", { class: "rv-drow" }, el("span", { class: "tag " + (d.verdict === "confirm" ? "" : "weak"), text: { confirm: "Confirmed", reject: "Rejected", apart: "Kept apart", defer: "Deferred" }[d.verdict] }),
          el("span", { class: "rv-dl", translate: "no", text: d.label || d.ref }), el("span", { class: "muted num", text: K.date(d.at) }), b));
      }
      host.append(el("details", { class: "fold rv-fold" }, el("summary", { text: UI.fmt("Decided ({})", UI.n(done.length)) }), list));
    }
  }
  function skip() { if (cur) { skipped.add(cur.kind + cur.ref + (cur.ref2 || "")); draw(); focusRoot(); } }
  async function act(verdict) {
    const q = cur;
    if (!q) return;
    if (q.type === "offer" && verdict === "confirm") {
      await decide(q, verdict);
      UI.toast("Marked as worth following", { action: { label: "Plan…", run: () => UI.followOffer(q.o) } });
      return;
    }
    await decide(q, verdict);
    focusRoot();
  }
  const focusRoot = () => { if (host && host.isConnected) host.focus({ preventScroll: true }); };

  function onKey(e) {
    if (e.ctrlKey || e.metaKey || e.altKey || /^(input|textarea|select)$/i.test(e.target.tagName)) return;
    const k = e.key.toLowerCase();
    const map = { y: () => act("confirm"), n: () => act("reject"), a: () => cur && cur.canApart && act("apart"), s: skip, u: stepBack, z: stepForward };
    if (!map[k]) return;
    e.preventDefault(); e.stopPropagation();
    map[k]();
  }

  UI.reviewNext = () => UI.go("review", "queue");

  function render(page) {
    if (!UI.notes.ready()) { page.append(K.hint("Decisions can be recorded once the scan has finished.")); return; }
    host = el("div", { class: "rv-root", tabindex: "0", role: "region", "aria-label": "Review queue" });
    host.addEventListener("keydown", onKey);
    page.append(K.panel("Review", "check", K.hint("The questions this case raises, one at a time. y = this is the subject, n = it is not, a = keep the two records apart, s = skip, u = undo, z = redo."), host));
    draw();
    focusRoot();
  }

  UI.defineTab({ id: "review", label: "Review", icon: "check", sections: [{ id: "queue", label: "Review queue", icon: "check", group: "Your analysis",
    count: (M) => UI.reviewQueue(M).length + decided().length, render }] });
})();
