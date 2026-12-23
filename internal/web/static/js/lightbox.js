"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Picture viewer: a full-screen look at one picture of a set (the gallery, a post's
// pictures, an avatar), with zoom (buttons, wheel, double-click, pinch), drag to pan,
// previous / next across the set, and what the case knows about the picture beside it.
// Only the picture on screen and the next one are fetched, through the same server
// queue as every other picture (UI.queueImg), so opening the viewer never floods it.
(function () {
  const { el } = UI;
  const MAX = 8, STEP = 1.25;
  let V = null; // the open viewer

  const rtl = () => document.documentElement.dir === "rtl";
  const uniq = (a) => [...new Set(a.filter(Boolean))];
  const clean = (s) => String(s || "").replace(/^[a-z]+: /, "");

  /** What the report says about this picture: the gallery record, plus the findings that reported it. */
  function about(p0) {
    const known = (UI.photoList ? UI.photoList() : []).find((x) => x.url === p0.url);
    const p = known ? Object.assign({}, known, p0, { sources: (p0.sources && p0.sources.length ? p0.sources : known.sources), group: p0.group || known.group, width: p0.width || known.width, height: p0.height || known.height, bytes: p0.bytes || known.bytes }) : p0;
    const ent = UI.S && UI.S.entities && UI.S.entities.get("image:" + String(p.url || "").toLowerCase());
    return { p, findings: (ent && ent.findings) || [] };
  }

  // What the file of a picture says about itself, read on demand for a picture the report has not described yet.
  const fileInfo = new Map(); // url -> the /api/img/info answer, or {failed: reason}
  const needsInfo = (p) => !p.sha256 && !p.error && !p.brand && !fileInfo.has(p.url);
  function readInfo(url) {
    if (fileInfo.has(url)) return Promise.resolve(fileInfo.get(url));
    return UI.api("/api/img/info?u=" + encodeURIComponent(url)).then((d) => { fileInfo.set(url, d || {}); return d; },
      (e) => { const f = { failed: (e && e.message) || "could not be read" }; fileInfo.set(url, f); return f; });
  }
  /** p with what the file said merged in (fields the report already has win). */
  function withInfo(p) {
    const d = fileInfo.get(p.url);
    if (!d || d.failed) return p;
    const out = Object.assign({}, p);
    for (const k of ["content_type", "bytes", "width", "height", "sha256", "dhash", "taken", "camera", "gps"]) if (!out[k] && d[k]) out[k] = d[k];
    if (d.meta && !out.meta) out.meta = d.meta;
    return out;
  }

  /** The people and accounts of the case that use this picture. */
  function owners(url) {
    const ids = (UI.S && UI.S.identities) || [];
    const out = [];
    for (const id of ids) {
      const accts = (id.accounts || []).filter((a) => a.photo === url);
      if ((id.photos || []).includes(url) || accts.length) out.push({ id, accts });
    }
    return out;
  }

  function caption(p, findings, natural, reading) {
    const wrap = el("div", { class: "lb-about" });
    const link = (u, text) => { const h = UI.safeHref(u); return h ? el("a", { href: h, target: "_blank", rel: "noopener noreferrer", translate: "no", text: text || UI.clip(u, 70) }) : null; };
    const list = (items) => (items.length ? el("span", {}, ...items.map((x) => el("span", { class: "block" }, x))) : "");
    const group = (heading, icon) => {
      const dl = el("dl", { class: "lb-facts" });
      const sec = el("section", { class: "lb-sec" }, el("h3", { class: "lb-h" }, UI.icon(icon), el("span", { text: heading })), dl);
      const row = (label, value, mono) => {
        if (value === undefined || value === null || value === "") return;
        const dd = el("dd", { class: mono ? "mono" : null, translate: mono ? "no" : null });
        if (value instanceof Node) dd.append(value); else dd.textContent = String(value);
        dl.append(el("dt", { text: label }), dd);
      };
      return { sec, row, empty: () => !dl.children.length };
    };
    const meta = p.meta || {};

    // where it was found and whose it is
    const where = group("Where it was found", "at");
    const who = owners(p.url);
    if (who.length) {
      where.row("Used by", list(who.slice(0, 4).map(({ id, accts }) => {
        const name = UI.idLabel ? UI.idLabel(id) : id.label;
        const b = el("button", { type: "button", class: "linkish", translate: "no", title: "Open this person", text: name });
        b.addEventListener("click", () => { close(); UI.showIdentity(id); });
        const handles = accts.map((a) => a.platform + (a.handle ? " @" + String(a.handle).replace(/^@/, "") : "")).slice(0, 3).join(" · ");
        return el("span", {}, b, handles ? el("span", { class: "muted", translate: "no", text: " · " + handles }) : null);
      })));
    }
    where.row("Found at", list((p.sources || []).slice(0, 6).map((s) => document.createTextNode(clean(s)))));
    const pages = uniq(findings.map((f) => f.url)).filter((u) => u !== p.url && UI.safeHref(u)).slice(0, 5);
    where.row("Source page", list(pages.map((u) => link(u))));
    where.row("Platform", uniq(findings.map((f) => f.source)).slice(0, 4).join(" · "));
    where.row("Found by", uniq(findings.map((f) => f.module)).slice(0, 4).join(" · "));
    where.row("Picture address", link(p.url, UI.clip(p.url, 90)));
    if (p.group) where.row("Same picture", UI.fmt ? UI.fmt("group {}: used by more than one source", p.group) : "group " + p.group);
    wrap.append(where.sec);

    // the file
    const file = group("The file", "image");
    const w = p.width || (natural && natural[0]), h = p.height || (natural && natural[1]);
    file.row("Dimensions", w ? `${w} × ${h} px` + (w * h >= 1e5 ? " · " + ((w * h) / 1e6).toFixed(1) + " MP" : "") : "");
    file.row("Type", (p.content_type || "").replace("image/", "").toUpperCase());
    file.row("Size", p.bytes ? UI.fmtBytes(p.bytes) : "");
    for (const [label, v] of [["SHA-256", p.sha256], ["Perceptual hash", p.dhash]]) {
      if (v) file.row(label, el("span", { class: "lb-hash" }, el("span", { text: v }), UI.copyBtn(v, "hash")), true);
    }
    if (reading) file.row("Reading", el("span", { class: "muted" }, el("span", { class: "spin", "aria-hidden": "true" }), " ", el("span", { text: "Reading what the file says…" })));
    wrap.append(file.sec);

    // camera, time and place
    const cam = group("Camera, time and place", "camera");
    cam.row("Taken with", [meta.Make, meta.Model].filter(Boolean).join(" ") || p.camera);
    cam.row("Taken on", p.taken);
    cam.row("Lens", meta.LensModel || meta.Lens);
    cam.row("Settings", [meta.ISO && "ISO " + meta.ISO, meta.FNumber && "f/" + meta.FNumber, meta.ExposureTime && meta.ExposureTime + " s", meta.FocalLength].filter(Boolean).join(" · "));
    cam.row("Software", meta.Software);
    cam.row("Author", meta.Artist || meta.Creator);
    cam.row("Serial number", meta.SerialNumber || meta.BodySerialNumber, true);
    if (p.gps) {
      const [lat, lon] = String(p.gps).split(",").map((x) => x.trim());
      const osm = lat && lon ? link(`https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=15/${lat}/${lon}`, "OpenStreetMap") : null;
      cam.row("GPS", el("span", {}, el("span", { class: "mono", translate: "no", text: p.gps }), osm ? " · " : null, osm));
    }
    if (!cam.empty()) wrap.append(cam.sec);

    if (meta.OCRText) wrap.append(el("section", { class: "lb-sec" }, el("h3", { class: "lb-h" }, UI.icon("file"), el("span", { text: "Text read inside the picture (OCR)" })), el("p", { class: "lb-ocr", text: UI.clip(meta.OCRText, 600) })));

    const shown = new Set(["Make", "Model", "OCRText", "LensModel", "Lens", "ISO", "FNumber", "ExposureTime", "FocalLength", "Software", "Artist", "Creator", "SerialNumber", "BodySerialNumber"]);
    const extra = Object.entries(meta).filter(([k, v]) => !shown.has(k) && v !== "" && v != null).slice(0, 20);
    if (extra.length) {
      const more = group("Other details in the file", "list");
      for (const [k, v] of extra) more.row(k, UI.clip(String(v), 120), true);
      wrap.append(more.sec);
    }

    const notes = [];
    const info = fileInfo.get(p.url);
    if (info && info.failed) notes.push("The file could not be read just now: " + info.failed);
    if (p.brand) notes.push("Site artwork or a shared default picture (" + p.brand + "): never compared with other pictures.");
    if (p.error) notes.push("The server could not read this picture: " + p.error);
    if (!reading && !p.taken && !meta.Make && !p.camera && !p.gps) notes.push("No camera, time or place is in this file. Most sites strip them when a picture is uploaded, so this usually means removed by the site, not that none existed.");
    for (const t of notes) wrap.append(el("p", { class: "hint", text: t }));
    return wrap;
  }

  function close() {
    if (!V) return;
    const { root, opener, off } = V;
    off();
    root.remove();
    V = null;
    if (opener && document.contains(opener)) opener.focus({ preventScroll: true });
  }
  UI.closeViewer = close;

  /** Open the viewer on picture p0; siblings is the set it was opened from (prev / next walk it). */
  UI.viewPhoto = function viewPhoto(p0, siblings) {
    if (!p0 || !p0.url) return;
    const opener = V ? V.opener : document.activeElement;
    if (V) { V.off(); V.root.remove(); V = null; }
    const set = (siblings && siblings.length ? siblings : [p0]).filter((x) => x && x.url);
    let at = Math.max(0, set.findIndex((x) => x.url === p0.url));
    if (set[at].url !== p0.url) { set.unshift(p0); at = 0; }

    const tb = (icon, title, cls) => UI.btn("", { icon, cls: "icon-btn " + (cls || ""), title });
    const count = el("span", { class: "lb-count num", "aria-live": "polite" });
    const zOut = tb("minus", "Zoom out (-)"), zIn = tb("plus", "Zoom in (+)");
    const zPct = el("button", { type: "button", class: "btn sm lb-pct num", title: "Fit to the screen (0)" });
    const openSrc = el("a", { class: "btn sm", target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: "Open the source" }));
    const copyUrl = UI.btn("Copy picture link", { icon: "copy", cls: "sm" });
    const details = UI.btn("Notes and more", { icon: "panel", cls: "sm", title: "Your notes, reverse image search and the map, in the side drawer" });
    const infoBtn = UI.btn("About this picture", { icon: "list", cls: "sm lb-infobtn", title: "Show or hide what is known about this picture (i)" });
    const shut = tb("x", "Close (Esc)");
    const prev = tb("chevron-l", "Previous picture", "lb-nav lb-prev flip-rtl");
    const next = tb("chevron", "Next picture", "lb-nav lb-next flip-rtl");
    const img = el("img", { class: "lb-img", alt: "", draggable: "false" });
    const status = el("div", { class: "lb-status" });
    const stage = el("div", { class: "lb-stage" }, img, status);
    const title = el("h2", { class: "lb-title", translate: "no" });
    const info = el("aside", { class: "lb-info", "aria-label": "About this picture" });
    const head = el("div", { class: "lb-bar" }, count, el("span", { class: "grow" }), zOut, zPct, zIn, el("span", { class: "lb-sep" }), openSrc, copyUrl, details, infoBtn, shut);
    const root = el("div", { class: "lb", role: "dialog", "aria-modal": "true", "aria-label": "Picture viewer", tabindex: "-1" },
      head, el("div", { class: "lb-main" }, el("div", { class: "lb-view" }, stage, prev, next), info));
    if (set.length < 2) { prev.hidden = true; next.hidden = true; }
    const showInfo = UI.store.get("lb_info", "1") === "1";
    root.classList.toggle("noinfo", !showInfo);
    infoBtn.setAttribute("aria-pressed", String(showInfo));

    // ---------------------------------------------------------- zoom & pan
    let s = 1, tx = 0, ty = 0, token = 0, infoTimer = 0;
    const clamp = () => {
      const W = stage.clientWidth, H = stage.clientHeight, w = img.offsetWidth * s, h = img.offsetHeight * s;
      const mx = Math.max(0, (w - W) / 2), my = Math.max(0, (h - H) / 2);
      tx = Math.min(mx, Math.max(-mx, tx)); ty = Math.min(my, Math.max(-my, ty));
    };
    const apply = () => {
      clamp();
      img.style.transform = `translate(${tx}px, ${ty}px) scale(${s})`;
      zPct.textContent = Math.round(s * 100) + "%";
      zOut.disabled = s <= 1; zIn.disabled = s >= MAX;
      // a disabled button that had focus drops it to <body>: keep the keys working inside the viewer
      if (document.activeElement && document.activeElement.disabled) root.focus();
      stage.classList.toggle("zoomed", s > 1);
    };
    /** Zoom to scale s2 keeping the point under (cx, cy) (screen coordinates) where it is. */
    const zoomTo = (s2, cx, cy) => {
      s2 = Math.min(MAX, Math.max(1, s2));
      const r = stage.getBoundingClientRect();
      const px = (cx === undefined ? r.left + r.width / 2 : cx) - (r.left + r.width / 2);
      const py = (cy === undefined ? r.top + r.height / 2 : cy) - (r.top + r.height / 2);
      tx = px - ((px - tx) * s2) / s; ty = py - ((py - ty) * s2) / s;
      s = s2;
      if (s === 1) { tx = 0; ty = 0; }
      apply();
    };
    const fit = () => { s = 1; tx = 0; ty = 0; apply(); };
    zIn.addEventListener("click", () => zoomTo(s * STEP));
    zOut.addEventListener("click", () => zoomTo(s / STEP));
    zPct.addEventListener("click", fit);
    stage.addEventListener("wheel", (e) => { e.preventDefault(); zoomTo(s * Math.exp(-Math.max(-60, Math.min(60, e.deltaY)) * 0.006), e.clientX, e.clientY); }, { passive: false });
    stage.addEventListener("dblclick", (e) => (s > 1 ? fit() : zoomTo(2.5, e.clientX, e.clientY)));

    // one finger / the mouse pans a zoomed picture or swipes to the next one; two fingers pinch
    const pts = new Map();
    let g = null, moved = false;
    stage.addEventListener("pointerdown", (e) => {
      if (e.button !== 0 || img.hidden) return;
      stage.setPointerCapture(e.pointerId);
      pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      moved = false;
      const [a, b] = [...pts.values()];
      g = b ? { pinch: Math.hypot(a.x - b.x, a.y - b.y) || 1, s } : { x: e.clientX, y: e.clientY, tx, ty };
      stage.classList.add("dragging");
    });
    stage.addEventListener("pointermove", (e) => {
      if (!pts.has(e.pointerId) || !g) return;
      pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      const [a, b] = [...pts.values()];
      if (b && g.pinch) { moved = true; zoomTo(g.s * (Math.hypot(a.x - b.x, a.y - b.y) / g.pinch), (a.x + b.x) / 2, (a.y + b.y) / 2); return; }
      if (g.pinch) return;
      const dx = e.clientX - g.x, dy = e.clientY - g.y;
      if (Math.abs(dx) + Math.abs(dy) > 4) moved = true;
      if (s > 1) { tx = g.tx + dx; ty = g.ty + dy; apply(); }
    });
    const up = (e) => {
      if (!pts.has(e.pointerId)) return;
      pts.delete(e.pointerId);
      if (g && !g.pinch && s === 1 && e.type === "pointerup") {
        const dx = e.clientX - g.x;
        if (Math.abs(dx) > 60 && Math.abs(dx) > Math.abs(e.clientY - g.y)) step((dx < 0) !== rtl() ? 1 : -1);
      }
      g = pts.size === 1 ? (() => { const [a] = [...pts.values()]; return { x: a.x, y: a.y, tx, ty, pinch: 0 }; })() : null;
      if (!pts.size) stage.classList.remove("dragging");
    };
    stage.addEventListener("pointerup", up);
    stage.addEventListener("pointercancel", up);
    // a click on the empty area around a picture that is not zoomed closes the viewer
    stage.addEventListener("click", (e) => { if (!moved && s === 1 && e.target === stage) close(); });

    // ------------------------------------------------------------- showing
    function show(i) {
      at = (i + set.length) % set.length;
      const { p, findings } = about(set[at]);
      const mine = ++token;
      count.textContent = set.length > 1 ? `${at + 1} / ${set.length}` : "";
      title.textContent = clean((p.sources || [])[0]) || UI.host(p.url) || "";
      const page = findings.map((f) => f.url).find((u) => u && u !== p.url && UI.safeHref(u));
      const href = UI.safeHref(page || p.url);
      openSrc.hidden = !href;
      if (href) openSrc.href = href;
      openSrc.title = page ? "Open the page where it was found" : "Open the picture itself";
      const pp = withInfo(p);
      const reading = needsInfo(p);
      let natural = null;
      const render = () => { const cur = withInfo(p); info.replaceChildren(title, caption(cur, findings, natural, reading && !fileInfo.has(p.url))); };
      info.replaceChildren(title, caption(pp, findings, null, reading));
      // stepping quickly through many pictures must not send one server read per picture passed
      clearTimeout(infoTimer);
      if (reading) infoTimer = setTimeout(() => { if (mine === token) readInfo(p.url).then(() => { if (mine === token) render(); }); }, 300);
      fit();
      img.hidden = true;
      img.removeAttribute("src");
      img.alt = "";
      status.className = "lb-status";
      status.replaceChildren(el("span", { class: "spin", "aria-hidden": "true" }), el("span", { text: "Loading the picture…" }));
      const probe = UI.queueImg(el("img", { alt: "" }), p.url, true);
      probe.addEventListener("load", () => {
        if (mine !== token) return;
        img.src = probe.src;
        img.alt = "picture from " + (title.textContent || "the case");
        img.hidden = false;
        status.replaceChildren();
        if (!pp.width && probe.naturalWidth) { natural = [probe.naturalWidth, probe.naturalHeight]; render(); }
        apply();
        if (set.length > 1) UI.queueImg(el("img", { alt: "" }), set[(at + 1) % set.length].url); // the next one, ahead of time
      }, { once: true });
      probe.addEventListener("error", () => {
        if (mine !== token) return;
        status.className = "lb-status failed";
        status.replaceChildren(el("img", { src: "/img/argus-placeholder.webp", alt: "" }),
          el("span", { text: "The picture could not be loaded (the host may have removed it or blocked the download)." }));
      }, { once: true });
    }
    const step = (d) => { if (set.length > 1) show(at + d); };
    prev.addEventListener("click", () => step(-1));
    next.addEventListener("click", () => step(1));
    copyUrl.addEventListener("click", () => UI.copy(set[at].url, "picture link"));
    details.addEventListener("click", () => { const p = set[at]; close(); UI.showPhoto(p, set); });
    infoBtn.addEventListener("click", () => {
      const on = root.classList.toggle("noinfo") === false;
      infoBtn.setAttribute("aria-pressed", String(on));
      UI.store.set("lb_info", on ? "1" : "0");
      apply();
    });
    shut.addEventListener("click", close);

    // -------------------------------------------------------------- keyboard
    root.addEventListener("keydown", (e) => {
      e.stopPropagation(); // nothing behind the viewer reacts while it is open
      if (e.key === "Tab") { UI.trapTab(e, root); return; }
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const inField = e.target.closest && e.target.closest("a, button") && (e.key === "Enter" || e.key === " ");
      if (inField) return;
      const k = e.key;
      let done = true;
      if (k === "Escape") close();
      else if (k === "ArrowLeft") step(rtl() ? 1 : -1);
      else if (k === "ArrowRight") step(rtl() ? -1 : 1);
      else if (k === "Home") show(0);
      else if (k === "End") show(set.length - 1);
      else if (k === "+" || k === "=") zoomTo(s * STEP);
      else if (k === "-" || k === "_") zoomTo(s / STEP);
      else if (k === "0") fit();
      else if (k === "i") infoBtn.click();
      else done = false;
      if (done) e.preventDefault();
    });
    const onResize = () => apply();
    window.addEventListener("resize", onResize);
    const off = () => window.removeEventListener("resize", onResize);

    (document.getElementById("overlays") || document.body).append(root);
    V = { root, opener, off };
    show(at);
    shut.focus();
  };

  /** Make an element that shows a picture open the viewer on click and on Enter / Space. */
  UI.viewable = function viewable(node, p, siblings) {
    if (node.tagName === "IMG") { node.tabIndex = 0; node.setAttribute("role", "button"); node.classList.add("clickable"); }
    const open = () => UI.viewPhoto(p, typeof siblings === "function" ? siblings() : siblings);
    node.addEventListener("click", open);
    if (node.tagName !== "BUTTON") node.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } });
    return node;
  };
})();
