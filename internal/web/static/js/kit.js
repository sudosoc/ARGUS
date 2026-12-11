"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Building blocks for the section pages of the two-level navigation: panels,
// KPI strips, tables, finding lists, empty states. Sections are written as a
// few calls to these, so every page looks and behaves the same.
(function () {
  const { el } = UI;
  const K = (UI.kit = {});

  K.page = (...kids) => el("div", { class: "secpage" }, ...kids.flat().filter(Boolean));

  K.panel = (title, icon, ...kids) => {
    let count = null, sub = null;
    kids = kids.flat().filter((k) => {
      if (k && k.__opts) { ({ count = count, sub = sub } = k.__opts); return false; }
      return true;
    });
    return el("section", { class: "panel" },
      el("h3", { class: "ph" }, icon ? UI.icon(icon) : null, title, count != null ? el("span", { class: "count", text: UI.n(count) }) : null, sub ? el("span", { class: "ph-sub", text: sub }) : null),
      ...kids);
  };
  K.opts = (o) => ({ __opts: o });

  K.hint = (t) => el("p", { class: "hint", text: t });

  /** "N unverified hits are hidden" with a switch; shown on the lists that would otherwise contain them. */
  K.unverifiedBar = (M) => {
    const n = (M.unverifiedAll || []).length;
    if (!n) return null;
    const cb = el("input", { type: "checkbox", id: "unvToggle" });
    cb.checked = UI.unverified.shown();
    cb.addEventListener("change", () => { UI.unverified.set(cb.checked); UI.render(); });
    return el("div", { class: "callout" }, UI.icon("alert"), el("span", {},
      el("b", { text: UI.n(n) + " unverified hits" }), document.createTextNode(" "),
      document.createTextNode("A site answered, but the answer cannot be told apart from the page it shows for any name, or only a site search matched. They are kept in the case and hidden here. "),
      el("label", { class: "inline" }, cb, document.createTextNode(" Show unverified hits"))));
  };

  /** KPI strip: [[n, label, {warn, icon}], ...] */
  K.stats = (items) => el("div", { class: "kpis" }, ...items.filter(Boolean).map(([n, label, o = {}]) =>
    el("div", { class: "kpi static" + (o.warn ? " warn" : "") + (o.lead ? " lead" : "") }, el("span", { class: "n num", text: typeof n === "number" ? UI.n(n) : String(n) }), el("span", { class: "l" }, o.icon ? UI.icon(o.icon) : null, label))));

  /** Empty state that also says what would fill the page. */
  K.empty = (icon, title, text, unlock) => el("div", { class: "empty-state" }, UI.icon(icon, "big"), el("h3", { text: title }), el("p", { text }),
    unlock ? el("p", { class: "unlock" }, el("b", { text: "To fill this page: " }), unlock) : null,
    unlock ? (() => { const b = el("button", { type: "button", class: "btn sm", text: "Add it and search again" }); b.addEventListener("click", () => { UI.showPanel(true); UI.panelTab("new"); }); return b; })() : null);

  /** Meter + percent. */
  K.conf = (c) => UI.meter ? UI.meter(UI.pct(c), true) : el("span", { text: UI.pct(c) + "%" });

  K.chips = (list, onClick) => el("div", { class: "chips" }, ...list.map((x) => {
    const b = el("span", { class: "chip" }, x.icon ? UI.icon(x.icon) : null, x.k ? el("span", { class: "k", text: x.k }) : null, el("span", { class: "chip-v", text: x.v }));
    return b;
  }));

  K.entityChips = (ents, max = 60) => {
    const box = el("div", { class: "chips" });
    ents.slice(0, max).forEach((e) => box.append(UI.entityChip(e)));
    if (ents.length > max) box.append(el("span", { class: "hint", text: `+${UI.n(ents.length - max)} more` }));
    return box;
  };

  // ------------------------------------------------------------ shared bits
  const store = {
    get(k) { try { return localStorage.getItem(k); } catch (e) { return null; } },
    set(k, v) { try { localStorage.setItem(k, v); } catch (e) { /* storage unavailable */ } },
  };
  K.store = store;

  /** Text with every match of `needle` wrapped in <mark>; plain text when there is no needle. */
  K.mark = (text, needle) => {
    const s = text == null ? "" : String(text);
    const n = (needle || "").trim().toLowerCase();
    if (!n) return document.createTextNode(s);
    const low = s.toLowerCase();
    const frag = document.createDocumentFragment();
    let at = 0, i;
    while ((i = low.indexOf(n, at)) >= 0) {
      if (i > at) frag.append(document.createTextNode(s.slice(at, i)));
      frag.append(el("mark", { class: "hl", text: s.slice(i, i + n.length) }));
      at = i + n.length;
    }
    if (at < s.length) frag.append(document.createTextNode(s.slice(at)));
    return frag;
  };

  const csvCell = (v) => {
    let s = String(v == null ? "" : v);
    if (/^[=+\-@\t\r]/.test(s)) s = "'" + s; // neutralise spreadsheet formula injection
    return /[",\n\r]/.test(s) ? '"' + s.replace(/"/g, '""') + '"' : s;
  };
  const mdCell = (s) => String(s == null ? "" : s).replace(/\|/g, "\\|").replace(/\s*\n\s*/g, " ");
  const cellText = (v) => (v instanceof Node ? v.textContent : v == null ? "" : String(v)).replace(/\s+/g, " ").trim();
  K.toCSV = (head, rows) => [head, ...rows].map((r) => r.map(csvCell).join(",")).join("\r\n");
  K.toMarkdown = (head, rows) => "| " + head.map(mdCell).join(" | ") + " |\n|" + head.map(() => "---").join("|") + "|\n" + rows.map((r) => "| " + r.map(mdCell).join(" | ") + " |").join("\n") + "\n";

  const numOf = (v) => { const n = typeof v === "number" ? v : parseFloat(String(v).replace(/[, %]/g, "")); return Number.isFinite(n) && /^[\s\d.,%+-]+[kKmM]?$/.test(String(v)) ? n : null; };
  const compare = (x, y) => {
    const a = numOf(x), b = numOf(y);
    if (a != null && b != null) return a - b;
    if (x === "" || x == null) return y === "" || y == null ? 0 : 1; // blanks last
    if (y === "" || y == null) return -1;
    return String(x).localeCompare(String(y), undefined, { numeric: true, sensitivity: "base" });
  };

  /**
   * Table. cols: [{label, get(row) -> string|Node, cell(row) -> Node (optional display, get stays the text used to sort, filter and copy), cls, sort(row), sortable:false}]. Rows paginate by 100 (or the number chosen in Settings).
   * onRow(row) makes rows clickable. Headers sort (the choice is remembered per table), a filter box and
   * copy-as-CSV / Markdown buttons appear above tables with more than a couple of rows.
   * name: stable id for the remembered sort; defaults to the column labels. entity(row) -> {type, value} marks the row as that
   * value for the right-click menu. Above UI.BIG rows only the rows in view are drawn (vlist.js) instead of "Show more" pages.
   */
  K.table = (cols, rows, { onRow, page = UI.rowsPerPage ? UI.rowsPerPage(100) : 100, empty = "Nothing to show.", cls = "", name, tools = true, entity } = {}) => {
    if (!rows.length) return el("p", { class: "empty-line", text: empty });
    const skey = "argus_tsort:" + (name || cols.map((c) => c.label).join("|"));
    let shown = page, needle = "", sortCol = -1, dir = 1;
    try { const sv = JSON.parse(store.get(skey) || "null"); if (sv && sv.i >= 0 && sv.i < cols.length && cols[sv.i].sortable !== false) { sortCol = sv.i; dir = sv.d === -1 ? -1 : 1; } } catch (e) { /* ignore */ }

    const texts = new Map(); // row -> [cell text per column], computed once
    const textsOf = (r) => { let t = texts.get(r); if (!t) { t = cols.map((c) => cellText(c.get(r))); texts.set(r, t); } return t; };
    const keyOf = (c, i, r) => (c.sort ? c.sort(r) : textsOf(r)[i]);
    let view = rows;
    const recompute = () => {
      const q = needle.trim().toLowerCase();
      view = q ? rows.filter((r) => textsOf(r).some((t) => t.toLowerCase().includes(q))) : rows.slice();
      if (sortCol >= 0) {
        const c = cols[sortCol], keys = new Map(view.map((r) => [r, keyOf(c, sortCol, r)]));
        view = view.map((r, i) => [r, i]).sort((a, b) => compare(keys.get(a[0]), keys.get(b[0])) * dir || a[1] - b[1]).map((x) => x[0]);
      }
    };

    const wrap = el("div", { class: "tablewrap sticky" });
    const table = el("table", { class: "ctable " + cls });
    const ths = cols.map((c, i) => {
      const th = el("th", { scope: "col", class: c.cls || "" });
      if (c.sortable === false) th.textContent = c.label;
      else {
        const b = el("button", { type: "button", class: "th-btn", title: "Sort by this column" }, el("span", { text: c.label }), UI.icon("sort"));
        b.addEventListener("click", () => { if (sortCol === i) dir = -dir; else { sortCol = i; dir = 1; } store.set(skey, JSON.stringify({ i: sortCol, d: dir })); shown = page; draw(); });
        th.append(b);
      }
      return th;
    });
    table.append(el("thead", {}, el("tr", {}, ...ths)));
    const tb = el("tbody");
    table.append(tb);
    const more = UI.btn("", { cls: "sm" });
    const count = el("span", { class: "muted num tt-count", "aria-live": "polite" });
    const clear = UI.btn("Clear filter", { cls: "sm ghost" });
    clear.hidden = true;
    const filterBox = el("input", { type: "search", class: "tt-filter", placeholder: "Filter this table…", "aria-label": "Filter this table", autocomplete: "off" });

    const makeRow = (r) => {
      const tr = el("tr", { class: onRow ? "clickable" : "" });
      cols.forEach((c, i) => {
        const v = c.cell ? c.cell(r) : c.get(r);
        const td = el("td", { class: c.cls || "" });
        if (v instanceof Node) td.append(v);
        else td.append(needle ? K.mark(v, needle) : document.createTextNode(v == null ? "" : String(v)));
        tr.append(td);
      });
      if (onRow) { tr.tabIndex = 0; tr.addEventListener("click", (e) => { if (e.target.closest("a, button, input")) return; onRow(r); }); tr.addEventListener("keydown", (e) => { if (e.key === "Enter" && e.target === tr) onRow(r); }); }
      if (entity && UI.tagEntity) { const en = entity(r); if (en) UI.tagEntity(tr, en.type, en.value, en); }
      return tr;
    };
    let win = null, note = null;
    const draw = () => {
      recompute();
      ths.forEach((th, i) => { const on = i === sortCol; th.setAttribute("aria-sort", on ? (dir > 0 ? "ascending" : "descending") : "none"); th.classList.toggle("sorted", on); });
      if (win) { win.destroy(); win = null; table.classList.remove("vt"); table.removeAttribute("aria-rowcount"); const cg = table.querySelector("colgroup"); if (cg) cg.remove(); }
      tb.replaceChildren();
      const big = view.length > UI.BIG && !!UI.windowRows;
      if (big) { wrap.scrollTop = 0; win = UI.windowRows(wrap, table, tb, view, makeRow, cols.length); }
      else for (const r of view.slice(0, shown)) tb.append(makeRow(r));
      if (big && !note) { note = el("span", { class: "hint vt-note", text: "Long table: only the rows in view are drawn. Use the filter box to search all of it." }); count.after(note); }
      else if (!big && note) { note.remove(); note = null; }
      if (!view.length) {
        const b = UI.btn("Clear filter", { cls: "sm" });
        b.addEventListener("click", () => { filterBox.value = ""; needle = ""; draw(); });
        tb.append(el("tr", {}, el("td", { colspan: String(cols.length) }, el("span", { class: "empty-line", text: "No row matches this filter. " }), b)));
      }
      count.textContent = needle ? `${UI.n(view.length)} of ${UI.n(rows.length)} rows` : `${UI.n(rows.length)} rows`;
      clear.hidden = !needle;
      more.hidden = big || shown >= view.length;
      more.replaceChildren(el("span", { text: `Show ${Math.min(page, view.length - shown)} more (${UI.n(view.length - shown)} left)` }));
    };
    more.addEventListener("click", () => { shown += page; draw(); });
    filterBox.addEventListener("input", UI.debounce(() => { needle = filterBox.value; shown = page; draw(); }, 120));
    clear.addEventListener("click", () => { filterBox.value = ""; needle = ""; shown = page; draw(); });

    const exportRows = () => view.map((r) => textsOf(r));
    const head = cols.map((c) => c.label);
    const bar = el("div", { class: "tabletools" });
    if (rows.length > 8) bar.append(el("div", { class: "searchbox" }, UI.icon("search"), filterBox));
    bar.append(count, clear, el("span", { class: "grow" }));
    bar.append(UI.btn("CSV", { cls: "sm", icon: "copy", title: "Copy the rows shown (after filtering and sorting) as CSV", on: () => UI.copy(K.toCSV(head, exportRows()), "table as CSV") }),
      UI.btn("Markdown", { cls: "sm", icon: "copy", title: "Copy the rows shown (after filtering and sorting) as a Markdown table", on: () => UI.copy(K.toMarkdown(head, exportRows()), "table as Markdown") }));
    const isCompact = () => document.documentElement.getAttribute("data-density") === "compact";
    const dens = UI.btn(isCompact() ? "Comfortable rows" : "Compact rows", { cls: "sm", icon: "rows", title: "Switch row density for every table (remembered)" });
    dens.addEventListener("click", () => { if (UI.toggleDensity) UI.toggleDensity(); dens.replaceChildren(UI.icon("rows"), document.createTextNode(isCompact() ? "Comfortable rows" : "Compact rows")); });
    bar.append(dens);

    draw();
    wrap.append(table);
    return el("div", { class: "ktable" }, tools && rows.length > 3 ? bar : null, wrap, more);
  };

  /** What a finding's attribution says in words: existence and ownership are different questions. */
  UI.attribution = (f) => {
    if (f.attribution != null) return `Belongs to the subject ${UI.pct(f.attribution)}%`;
    const person = f.record || (["social", "profiles", "profilecard", "people"].includes(f.module) && f.url && f.category !== "toolrun" && (f.status === "found" || f.status === "uncertain"));
    return person ? "Not linked to any resolved person" : "";
  };

  /** One finding as a compact row: status, source, category, confidence and its first details. */
  K.findingRow = (f, { showModule = true, needle = "" } = {}) => {
    const d = Object.entries(f.details || {}).filter(([k]) => !["note", "http_status", "md5"].includes(k)).slice(0, 3);
    const row = el("button", { type: "button", class: "frow2" },
      el("span", { class: "fr-status" }, UI.statusBadge(f.status, true)),
      el("span", { class: "fr-main" },
        el("span", { class: "fr-title" }, K.mark(f.source, needle)),
        el("span", { class: "fr-meta" }, showModule ? el("span", { class: "tag mod", text: f.module }) : null, el("span", { class: "tag" }, UI.icon(UI.cat(f.category).icon), UI.cat(f.category).label),
          f.via ? el("span", { class: "tag via", text: "via " + f.via }) : null,
          UI.attribution(f) ? el("span", { class: "tag attr", title: "Confidence says the page exists; this says whether it is the subject's", text: UI.attribution(f) }) : null),
        d.length ? el("span", { class: "fr-det" }, d.map(([k, v]) => el("span", { class: "fr-kv" }, el("i", { text: k + " " }), K.mark(UI.clip(String(v).replace(/\s+/g, " "), 110), needle)))) : null),
      el("span", { class: "fr-conf" }, K.conf(f.confidence)));
    row.addEventListener("click", () => UI.showFinding(f));
    return row;
  };

  /** Panel with a paginated list of findings. Long lists get a filter box with highlighted matches and a result count. */
  K.findings = (title, icon, list, { empty = "No findings in this group.", page = UI.rowsPerPage ? UI.rowsPerPage(50) : 50, showModule = true, sub } = {}) => {
    const p = K.panel(title, icon, K.opts({ count: list.length, sub }));
    if (!list.length) { p.append(el("p", { class: "empty-line", text: empty })); return p; }
    const box = el("div", { class: "flist" });
    let shown = page, needle = "", view = list;
    const more = UI.btn("", { cls: "sm" });
    const count = el("span", { class: "muted num tt-count", "aria-live": "polite" });
    const clear = UI.btn("Clear filter", { cls: "sm ghost" });
    clear.hidden = true;
    const hay = (f) => (UI.haystack ? UI.haystack(f) : (f.source + " " + (f.url || "")).toLowerCase());
    const draw = () => {
      const q = needle.trim().toLowerCase();
      view = q ? list.filter((f) => hay(f).includes(q)) : list;
      box.replaceChildren(...view.slice(0, shown).map((f) => K.findingRow(f, { showModule, needle: q })));
      if (!view.length) box.append(el("p", { class: "empty-line", text: "No finding matches this filter." }));
      count.textContent = q ? `${UI.n(view.length)} of ${UI.n(list.length)} findings` : "";
      clear.hidden = !q;
      more.hidden = shown >= view.length;
      more.replaceChildren(el("span", { text: `Show ${Math.min(page, view.length - shown)} more (${UI.n(view.length - shown)} left)` }));
    };
    more.addEventListener("click", () => { shown += page; draw(); });
    if (list.length > 12) {
      const q = el("input", { type: "search", class: "tt-filter", placeholder: "Filter these findings…", "aria-label": "Filter these findings", autocomplete: "off" });
      q.addEventListener("input", UI.debounce(() => { needle = q.value; shown = page; draw(); }, 120));
      clear.addEventListener("click", () => { q.value = ""; needle = ""; shown = page; draw(); });
      p.append(el("div", { class: "tabletools" }, el("div", { class: "searchbox" }, UI.icon("search"), q), count, clear));
    }
    draw();
    p.append(box, more);
    return p;
  };

  /** Horizontal bars: [[label, n], ...] */
  K.bars = (rows, { max, onClick } = {}) => {
    const m = max || Math.max(1, ...rows.map((r) => r[1]));
    return el("div", { class: "hbars" }, ...rows.map(([label, n, sub]) => {
      const r = el("div", { class: "kbar" + (onClick ? " clickable" : ""), role: onClick ? "button" : null, tabindex: onClick ? 0 : null },
        el("span", { class: "hb-l", text: label }), el("span", { class: "hb-t" }, el("span", { class: "hb-f", style: `width:${Math.round((n / m) * 100)}%` })), el("span", { class: "hb-n num", text: UI.n(n) + (sub ? " · " + sub : "") }));
      if (onClick) r.addEventListener("click", () => onClick(label));
      return r;
    }));
  };

  /** Links the analyst can open: [{label, url, why}] */
  K.links = (list) => el("div", { class: "leadlist" }, ...list.map((l) => {
    const href = UI.safeHref(l.url);
    return el("div", { class: "lead" }, href ? el("a", { href, target: "_blank", rel: "noopener noreferrer", text: l.label }) : el("span", { text: l.label }), l.why ? el("span", { class: "why", text: l.why }) : null);
  }));

  K.kv = (o) => UI.kvTable(o);

  /** Short timestamp / date helpers. */
  K.date = (iso) => (iso ? String(iso).slice(0, 10) : "");
  K.dt = (ms) => (ms ? new Date(ms).toISOString().replace("T", " ").slice(0, 19) + "Z" : "");

  /** Score gauge: big number + bar. */
  K.gauge = (score, label, note) => el("div", { class: "gauge" },
    el("div", { class: "g-n num", text: String(Math.round(score)) }), el("div", { class: "g-body" }, el("div", { class: "g-l", text: label }), el("div", { class: "g-bar" }, el("span", { class: "g-fill", style: `width:${Math.max(2, Math.min(100, score))}%` })), note ? el("div", { class: "hint", text: note }) : null));

  /** A section that lists the findings `pick(M)` returns, with a short KPI strip. */
  K.section = (id, label, icon, pick, { group, empty, intro, unlock, showModule = true } = {}) => ({
    id, label, icon, group,
    count: (M) => pick(M).length,
    render(page, M) {
      const list = pick(M);
      if (!list.length) { page.append(K.empty(icon, "Nothing here yet", empty || "No findings in this group.", unlock)); return; }
      if (intro) page.append(K.hint(intro));
      page.append(K.stats([[list.length, "findings", { lead: true }], [new Set(list.map((f) => f.source)).size, "sources"], [list.filter((f) => f.confidence >= 0.8).length, "high confidence"]]));
      page.append(K.findings(label, icon, list, { showModule }));
    },
  });

  /** Blocks -> DOM and Markdown, so a report page and its download are the same content. */
  K.blocksToNode = (blocks) => {
    const root = el("div", { class: "report-doc" });
    for (const b of blocks) {
      if (b.h) root.append(el("h" + b.h, { text: b.t }));
      else if (b.p) root.append(el("p", { text: b.p }));
      else if (b.ul) root.append(el("ul", {}, ...b.ul.map((x) => el("li", { text: x }))));
      else if (b.table) {
        const t = el("table", { class: "ctable" }, el("thead", {}, el("tr", {}, ...b.table.head.map((h) => el("th", { text: h })))), el("tbody", {}, ...b.table.rows.map((r) => el("tr", {}, ...r.map((c) => el("td", { text: String(c) }))))));
        root.append(el("div", { class: "tablewrap" }, t));
      } else if (b.kv) root.append(UI.kvTable(b.kv));
    }
    return root;
  };
  const esc = (s) => String(s).replace(/\|/g, "\\|").replace(/\n/g, " ");
  K.blocksToMarkdown = (blocks) => blocks.map((b) => {
    if (b.h) return "#".repeat(b.h) + " " + b.t + "\n";
    if (b.p) return b.p + "\n";
    if (b.ul) return b.ul.map((x) => "- " + x).join("\n") + "\n";
    if (b.table) return "| " + b.table.head.map(esc).join(" | ") + " |\n|" + b.table.head.map(() => "---").join("|") + "|\n" + b.table.rows.map((r) => "| " + r.map(esc).join(" | ") + " |").join("\n") + "\n";
    if (b.kv) return Object.entries(b.kv).map(([k, v]) => `- **${k}:** ${String(v).replace(/\n/g, " ")}`).join("\n") + "\n";
    return "";
  }).join("\n");
})();
