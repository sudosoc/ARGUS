"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Big lists stay fast. Above UI.BIG rows a table draws only the rows in view (plus a margin) between two spacer rows that
// keep its scroll height, and a list that must stay whole is drawn in slices, one per frame, so its first rows show at once.
// Smaller lists never come here: they keep exactly the DOM they always had. Printing draws everything first.
(function () {
  const { el } = UI;
  UI.BIG = 300;
  const OVER = 15; // rows drawn above and below the visible part
  const FIRST = 40; // rows drawn before anything is measured
  const live = new Set(); // windowed tables and unfinished slices, so printing can draw them whole
  const raf = window.requestAnimationFrame ? (f) => window.requestAnimationFrame(f) : (f) => setTimeout(f, 16);
  const prune = () => { for (const j of live) if (!j.alive()) { live.delete(j); if (j.kill) j.kill(); } };

  /** render(from, to) draws items [from, to). The first `first` are drawn now, the rest `chunk` per frame. Returns cancel(). */
  UI.inSlices = function inSlices(total, render, { first = 120, chunk = 120 } = {}) {
    let at = Math.min(total, first);
    render(0, at);
    if (at >= total) return () => {};
    let dead = false;
    const stop = () => { dead = true; live.delete(job); };
    const job = { alive: () => !dead, print() { if (!dead) { stop(); render(at, total); at = total; } }, after() {} };
    const step = () => {
      if (dead) return;
      const to = Math.min(total, at + chunk);
      render(at, to);
      at = to;
      if (at >= total) stop(); else raf(step);
    };
    prune();
    live.add(job);
    raf(step);
    return stop;
  };

  /**
   * Draw only the visible rows of a table whose body scrolls inside `wrap`. make(row, i) builds one <tr>. Column widths are taken
   * from a first, normally laid-out slice and then fixed, so they do not jump while scrolling; cells stay on one line (the full
   * text is in their tooltip). Up/Down on a focused row move to the next row even when it is not drawn yet.
   * Returns { destroy() }.
   */
  UI.windowRows = function windowRows(wrap, table, tbody, rows, make, cols) {
    const n = rows.length;
    const gap = () => el("tr", { class: "vt-spacer", "aria-hidden": "true" }, el("td", { colspan: String(cols) }));
    const top = gap(), bot = gap();
    const drawn = new Map(); // index -> <tr> now in the body
    let rowH = 0, from = 0, to = 0, whole = false, dead = false, seen = false, lastSeen = 0;
    const born = Date.now();
    table.setAttribute("aria-rowcount", String(n + 1));
    if (!wrap.hasAttribute("tabindex")) wrap.tabIndex = -1; // focus lands here when the focused row scrolls away

    const build = (i) => {
      const tr = make(rows[i], i);
      tr.setAttribute("aria-rowindex", String(i + 2));
      for (const td of tr.children) if (!td.title && td.textContent.length > 40) td.title = td.textContent;
      return tr;
    };
    const setGap = (tr, h) => { tr.hidden = h <= 0; tr.firstChild.style.height = Math.max(0, h) + "px"; };
    const bodyTop = () => tbody.getBoundingClientRect().top - wrap.getBoundingClientRect().top + wrap.scrollTop;

    // First slice in the normal table layout: its column widths become the fixed ones.
    to = Math.min(n, FIRST);
    for (let i = 0; i < to; i++) drawn.set(i, build(i));
    tbody.replaceChildren(top, ...drawn.values(), bot);
    setGap(top, 0);
    function settle() {
      if (rowH || dead) return;
      const ths = [...table.querySelectorAll("thead th")];
      const total = ths.reduce((s, th) => s + th.getBoundingClientRect().width, 0);
      if (!total) return; // not laid out yet (hidden): measured on the next scroll or resize
      const cg = el("colgroup", {}, ...ths.map((th) => { const c = el("col"); c.style.width = ((th.getBoundingClientRect().width / total) * 100).toFixed(2) + "%"; return c; }));
      table.insertBefore(cg, table.firstChild);
      table.classList.add("vt");
      const list = [...drawn.values()];
      rowH = list.reduce((s, tr) => s + tr.getBoundingClientRect().height, 0) / Math.max(1, list.length) || 0;
      if (rowH) paint(true);
    }
    setGap(bot, 0);

    function paint(force) {
      if (whole || dead) return;
      if (!rowH) { settle(); return; }
      const y = wrap.scrollTop - bodyTop();
      const vh = wrap.clientHeight || 600;
      const a = Math.max(0, Math.min(n, Math.floor(y / rowH) - OVER));
      const b = Math.max(a, Math.min(n, Math.ceil((y + vh) / rowH) + OVER));
      if (a === from && b === to && !force) return;
      const act = document.activeElement;
      const lose = act && tbody.contains(act);
      // drop rows that left the range, add the ones that entered, keep the rest as they are (focus, expanded state, images)
      for (const [i, tr] of drawn) if (i < a || i >= b) { tr.remove(); drawn.delete(i); }
      if (!drawn.size) { for (let i = a; i < b; i++) { const tr = build(i); drawn.set(i, tr); bot.before(tr); } }
      else {
        const first = drawn.get(Math.max(a, from));
        for (let i = a; i < Math.min(b, from); i++) { const tr = build(i); drawn.set(i, tr); first.before(tr); }
        for (let i = Math.max(a, to); i < b; i++) { const tr = build(i); drawn.set(i, tr); bot.before(tr); }
      }
      from = a; to = b;
      setGap(top, a * rowH);
      setGap(bot, (n - b) * rowH);
      if (lose && !tbody.contains(document.activeElement)) wrap.focus({ preventScroll: true });
    }
    let queued = false;
    const onScroll = () => { if (queued || dead) return; queued = true; raf(() => { queued = false; if (table.isConnected) { seen = true; lastSeen = Date.now(); paint(); } /* a drawer step-back keeps the table detached for a while: it must survive and redraw when it is back */ }); };
    wrap.addEventListener("scroll", onScroll, { passive: true });
    // a size change (the window, the panel, or a tab that was hidden becoming visible) re-measures and redraws
    const ro = window.ResizeObserver ? new ResizeObserver(onScroll) : null;
    if (ro) ro.observe(wrap); else window.addEventListener("resize", onScroll, { passive: true });
    function destroy() { dead = true; live.delete(job); wrap.removeEventListener("scroll", onScroll); if (ro) ro.disconnect(); else window.removeEventListener("resize", onScroll); }

    /** Bring row i into the drawn range and focus it. */
    function focusRow(i) {
      i = Math.max(0, Math.min(n - 1, i));
      if (!whole && rowH && (i < from || i >= to)) {
        wrap.scrollTop = bodyTop() + i * rowH - wrap.clientHeight / 2;
        paint(true);
      }
      const tr = drawn.get(i) || (whole && tbody.querySelector('tr[aria-rowindex="' + (i + 2) + '"]'));
      if (tr) { if (tr.tabIndex < 0) tr.tabIndex = 0; tr.focus({ preventScroll: false }); }
    }
    tbody.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
      const tr = e.target.closest && e.target.closest("tr[aria-rowindex]");
      if (!tr || e.target !== tr) return;
      e.preventDefault();
      focusRow(parseInt(tr.getAttribute("aria-rowindex"), 10) - 2 + (e.key === "ArrowDown" ? 1 : -1));
    });

    const job = {
      kill: destroy,
      // a table not yet in the page is still being built: it gets a few seconds before it counts as thrown away
      // a table the drawer set aside (Back/Forward keep it detached) stays alive for a while and redraws when it returns
      alive: () => !dead && (table.isConnected ? ((seen = true), (lastSeen = Date.now()), true) : seen ? Date.now() - lastSeen < 30 * 60 * 1000 : Date.now() - born < 5000),
      // printing: every row, in order, no spacers
      print() {
        if (whole || dead) return;
        whole = true;
        const all = [];
        for (let i = 0; i < n; i++) all.push(drawn.get(i) || build(i));
        tbody.replaceChildren(...all);
      },
      after() {
        if (!whole || dead) return;
        whole = false;
        tbody.replaceChildren(top, ...[...drawn.keys()].sort((x, y) => x - y).map((i) => drawn.get(i)), bot);
      },
    };
    prune();
    live.add(job);
    raf(settle);
    return { destroy, focusRow };
  };

  window.addEventListener("beforeprint", () => { prune(); for (const j of [...live]) j.print(); });
  window.addEventListener("afterprint", () => { for (const j of [...live]) j.after(); });
})();
