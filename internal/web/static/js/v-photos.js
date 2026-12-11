"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Photos tab: a gallery of pictures found on profiles. Pictures are fetched by
// the server (never by the browser) and compared; a thick red frame plus a
// "same picture" label marks one used by several sources.
(function () {
  const { $, el } = UI;
  let filter = "all";

  const isCand = (p) => (p.sources || []).length > 0 && (p.sources || []).every((x) => /^images:/.test(x));

  function tile(p, siblings) {
    const ph = el("div", { class: "ph" }, el("span", { class: "ph-load", text: "loading…" }));
    const img = UI.queueImg(el("img", { alt: "picture" }), p.url);
    img.addEventListener("load", () => ph.replaceChildren(img));
    img.addEventListener("error", () => ph.replaceChildren(el("img", { class: "ph-off", src: "/img/argus-placeholder.webp", alt: "", title: "The picture could not be loaded right now; open it for its source and fingerprint" })));
    const cap = el("div", { class: "cap" }, el("div", { class: "src", text: UI.clip((p.sources && p.sources[0]) || "picture", 70).replace(/^[a-z]+: /, "") }));
    const tags = el("div", { class: "tags" });
    const badges = el("div", { class: "ph-badges" });
    if (p.gps) badges.append(el("span", { class: "badge-i", title: "The picture carries GPS coordinates" }, UI.icon("pin")));
    if (p.camera || (p.meta && (p.meta.Make || p.meta.Model))) badges.append(el("span", { class: "badge-i", title: p.camera || [p.meta.Make, p.meta.Model].filter(Boolean).join(" ") }, UI.icon("camera")));
    if (p.group) tags.append(el("span", { class: "tag same" }, UI.icon("link"), "same picture · G" + p.group));
    if (isCand(p)) tags.append(el("span", { class: "tag cand" }, UI.icon("uncertain"), "unverified"));
    if (p.gps) tags.append(el("span", { class: "tag" }, UI.icon("pin"), "GPS"));
    if (p.taken) tags.append(el("span", { class: "tag" }, UI.icon("clock"), String(p.taken).slice(0, 10)));
    if (tags.children.length) cap.append(tags);
    if ((p.sources || []).length > 1) cap.append(el("div", { class: "m", text: "also: " + UI.clip(p.sources.slice(1).join(" · ").replace(/[a-z]+: /g, ""), 80) }));
    const meta = [p.width ? p.width + "×" + p.height : "", p.camera || ""].filter(Boolean).join(" · ");
    if (meta) cap.append(el("div", { class: "m num", text: meta }));
    const t = el("button", { type: "button", class: "tile" + (p.group ? " grouped" : "") + (isCand(p) ? " candidate" : "") }, ph, badges.children.length ? badges : null, cap);
    t.addEventListener("click", () => UI.viewPhoto(p, siblings));
    return t;
  }

  const G = { sort: "default", loc: false, cam: false, size: 168 };
  try { const v = parseInt(UI.store.get("gallery_size", "168"), 10); if (v >= 100 && v <= 320) G.size = v; } catch (e) { /* ignore */ }
  const hasCam = (p) => !!(p.camera || (p.meta && (p.meta.Make || p.meta.Model)));
  const SORTS = {
    default: null,
    size: (a, b) => ((b.width || 0) * (b.height || 0)) - ((a.width || 0) * (a.height || 0)),
    date: (a, b) => String(b.taken || "").localeCompare(String(a.taken || "")),
    camera: (a, b) => (a.camera ? 0 : 1) - (b.camera ? 0 : 1) || String(a.camera || "").localeCompare(String(b.camera || "")),
  };

  // Arrow keys move between the pictures of a grid; Enter opens one (the tile is a button).
  function gridKeys(e) {
    const t = e.target.closest && e.target.closest(".tile");
    if (!t || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(e.key)) return;
    const tiles = [...e.currentTarget.querySelectorAll(".tile")];
    const i = tiles.indexOf(t);
    const rtl = document.documentElement.dir === "rtl";
    const cols = Math.max(1, tiles.filter((x) => x.offsetTop === tiles[0].offsetTop).length);
    let n = i;
    if (e.key === "ArrowRight") n = i + (rtl ? -1 : 1);
    else if (e.key === "ArrowLeft") n = i + (rtl ? 1 : -1);
    else if (e.key === "ArrowDown") n = i + cols;
    else if (e.key === "ArrowUp") n = i - cols;
    else if (e.key === "Home") n = 0;
    else n = tiles.length - 1;
    if (n < 0 || n >= tiles.length) return;
    e.preventDefault();
    tiles[n].focus();
  }
  const gridOf = (list) => {
    const grid = el("div", { class: "gallery", role: "list", "aria-label": "Pictures" });
    grid.style.setProperty("--tile", G.size + "px");
    grid.addEventListener("keydown", gridKeys);
    list.forEach((p) => { const t = tile(p, list); t.setAttribute("role", "listitem"); grid.append(t); });
    return grid;
  };

  let showHidden = false;
  function photos() {
    const S = UI.S, root = $("tab-photos");
    root.replaceChildren();
    const listed = UI.photoList();
    const all = showHidden ? listed : listed.filter((p) => !p.brand);
    const hiddenBrand = listed.filter((p) => p.brand).length;
    // a picture source that refused (unavatar.io rate limit) is said out loud: "no photos" would read as "none exist"
    const unavailable = ((S.report && S.report.failures) || []).filter((f) => f.module === "images" && /photos unavailable/.test(f.error || ""));
    if (unavailable.length) root.append(el("div", { class: "callout warn" }, UI.icon("alert"), el("span", {}, el("b", { text: "Photos unavailable. " }), unavailable[0].error)));
    if (hiddenBrand) {
      const tg = el("button", { type: "button", class: "btn sm", "aria-pressed": String(showHidden) }, showHidden ? "Hide logos and default pictures" : `Show hidden pictures (${hiddenBrand})`);
      tg.addEventListener("click", () => { showHidden = !showHidden; photos(); });
      root.append(el("p", { class: "hint" }, `${hiddenBrand} site logos or default pictures are hidden: they are not portraits and are never compared or grouped. `, tg));
    }
    if (!all.length) {
      root.append(UI.emptyState("image", S.state === "running" ? "No pictures yet…" : "No profile pictures were found",
        S.state === "running" ? "Pictures appear as profiles are read." : "Platforms that need a login (Instagram, Facebook, X, LinkedIn) are listed under Coverage → manual leads. To get more pictures, add a username or e-mail and run the investigation again."));
      return;
    }
    const sets = {
      all: all, grouped: all.filter((p) => p.group), verified: all.filter((p) => !isCand(p)), cand: all.filter(isCand),
    };
    const seg = el("div", { class: "segmented", role: "group", "aria-label": "Show pictures" });
    for (const [k, label] of [["all", "All"], ["grouped", "Same picture"], ["verified", "From accounts"], ["cand", "Unverified"]]) {
      const b = el("button", { type: "button", class: "seg" + (filter === k ? " on" : ""), "aria-pressed": String(filter === k) }, label, el("span", { class: "count", text: String(sets[k].length) }));
      b.addEventListener("click", () => { filter = k; photos(); });
      seg.append(b);
    }
    root.append(el("div", { class: "ptool" }, seg, el("span", { class: "hint", text: "Downloaded by SUDOSOC ARGUS, not your browser. A default avatar, logo or stock image can repeat too: open a picture to confirm it shows a person." })));

    // sort, filter by what the file carries, size slider
    const sortSel = el("select", { "aria-label": "Sort pictures" }, ...[["default", "Sort: same picture first"], ["size", "Sort: largest first"], ["date", "Sort: newest taken first"], ["camera", "Sort: camera"]].map(([v, t]) => el("option", { value: v, text: t, selected: G.sort === v ? "" : null })));
    sortSel.addEventListener("change", () => { G.sort = sortSel.value; photos(); });
    const chk = (key, label) => { const cb = el("input", { type: "checkbox" }); cb.checked = G[key]; cb.addEventListener("change", () => { G[key] = cb.checked; photos(); }); return el("label", {}, cb, el("span", { text: label })); };
    const sizeIn = el("input", { type: "range", min: "100", max: "320", step: "20", value: String(G.size), "aria-label": "Picture size" });
    const total = sets[filter].length;
    let list = sets[filter].filter((p) => (!G.loc || p.gps) && (!G.cam || hasCam(p)));
    if (SORTS[G.sort]) list = list.slice().sort(SORTS[G.sort]);
    const clear = UI.btn("Clear filters", { cls: "sm ghost" });
    clear.hidden = !(G.loc || G.cam);
    clear.addEventListener("click", () => { G.loc = false; G.cam = false; photos(); });
    root.append(el("div", { class: "gtool" }, sortSel, chk("loc", "Has location"), chk("cam", "Has camera"), el("label", {}, el("span", { text: "Size" }), sizeIn),
      el("span", { class: "muted num", role: "status", text: (G.loc || G.cam) ? `${UI.n(list.length)} of ${UI.n(total)} pictures` : `${UI.n(total)} pictures` }), clear,
      el("span", { class: "hint", text: "Arrow keys move between pictures, Enter opens one." })));
    sizeIn.addEventListener("input", () => { G.size = parseInt(sizeIn.value, 10); UI.store.set("gallery_size", String(G.size)); root.querySelectorAll(".gallery").forEach((g) => g.style.setProperty("--tile", G.size + "px")); });

    if (!list.length) {
      const e = UI.emptyState("image", "Nothing in this view", G.loc || G.cam ? "No picture carries that. Most sites strip the camera and place when a picture is uploaded; clear the filters to see them all." : "Choose another filter.");
      if (G.loc || G.cam) { const b = UI.btn("Clear filters", { cls: "sm" }); b.addEventListener("click", () => { G.loc = false; G.cam = false; photos(); }); e.append(b); }
      root.append(e);
      return;
    }
    if (filter === "grouped") {
      const byG = new Map();
      for (const p of list) (byG.get(p.group) || byG.set(p.group, []).get(p.group)).push(p);
      for (const [g, ps] of byG) {
        root.append(el("h3", { class: "sec-title" }, UI.icon("link"), `Same picture · group ${g}`, el("span", { class: "count", text: String(ps.length) })));
        root.append(gridOf(ps));
      }
      return;
    }
    root.append(gridOf(list));
  }

  UI.views.photos = photos;
})();
