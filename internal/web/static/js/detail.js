"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The right-hand detail panel for a picture and for a post: what it is, where and with what it was taken,
// how people reacted, and a ready link. A picture opened from a post or a profile uses the same panel, so
// "click the picture" always leads to its own details. Every value is shown as read; nothing is guessed.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const OSM = (lat, lon) => `https://www.openstreetmap.org/?mlat=${lat}&mlon=${lon}#map=15/${lat}/${lon}`;

  UI.fmtBytes = function fmtBytes(n) {
    if (!n) return "";
    if (n < 1024) return n + " B";
    if (n < 1048576) return (n / 1024).toFixed(n < 10240 ? 1 : 0) + " KB";
    return (n / 1048576).toFixed(1) + " MB";
  };

  /** "30.04,31.23" → {lat, lon} or null. */
  function parseGPS(s) {
    const m = /^\s*(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)\s*$/.exec(s || "");
    if (!m) return null;
    const lat = +m[1], lon = +m[2];
    return Math.abs(lat) <= 90 && Math.abs(lon) <= 180 ? { lat, lon } : null;
  }

  /** One street-map tile (through this server) with a marker; loads only when asked, because tiles tell OpenStreetMap which area is viewed. */
  UI.mapPreview = function mapPreview(lat, lon, label) {
    const z = 15, n = 2 ** z;
    const x = ((lon + 180) / 360) * n;
    const r = (lat * Math.PI) / 180;
    const y = ((1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2) * n;
    const box = el("div", { class: "map-prev" });
    const load = UI.btn("Show the map", { icon: "map", cls: "sm", title: "The tile is downloaded by SUDOSOC ARGUS from tile.openstreetmap.org; it tells OpenStreetMap which area you are viewing, nothing about the subject." });
    load.addEventListener("click", () => {
      const img = el("img", { alt: label || "map", class: "map-tile", src: `/api/tile/${z}/${Math.floor(x)}/${Math.floor(y)}` });
      const pin = el("span", { class: "map-pin", title: lat + ", " + lon });
      pin.style.left = ((x - Math.floor(x)) * 100).toFixed(2) + "%";
      pin.style.top = ((y - Math.floor(y)) * 100).toFixed(2) + "%";
      img.addEventListener("error", () => box.replaceChildren(el("p", { class: "hint", text: "The map tile could not be loaded. The coordinates and the OpenStreetMap link still work." })));
      box.replaceChildren(el("div", { class: "map-frame" }, img, pin));
    });
    box.append(load);
    return box;
  };

  const facts = (rows) => {
    const g = el("div", { class: "facts" });
    for (const [k, v, wide] of rows) {
      if (v === undefined || v === null || v === "") continue;
      g.append(el("div", { class: "fact" + (wide ? " wide" : "") }, el("span", { class: "fk", text: k }), el("span", { class: "fv" }, v instanceof Node ? v : document.createTextNode(String(v)))));
    }
    return g;
  };
  const linkTo = (url, text) => { const h = UI.safeHref(url); return h ? el("a", { href: h, target: "_blank", rel: "noopener noreferrer", text: text || url }) : document.createTextNode(url || ""); };

  // ------------------------------------------------------------------ photo
  const camKeys = ["Make", "Model", "LensModel", "Lens", "Software", "Artist", "Creator", "Copyright", "SerialNumber", "BodySerialNumber", "ISO", "ExposureTime", "FNumber", "FocalLength", "Flash", "Orientation", "OCRText"];

  /** Fill what the report knows about this picture when the caller has only an address (a picture inside a post, a profile avatar). */
  function enrich(p) {
    const known = (UI.photoList ? UI.photoList() : []).find((x) => x.url === p.url);
    return known ? Object.assign({}, known, p, { sources: (p.sources && p.sources.length ? p.sources : known.sources) }) : p;
  }

  UI.showPhoto = function showPhoto(p0, siblings) {
    const p = enrich(p0);
    const list = siblings || null;
    const at = list ? list.findIndex((x) => x.url === p.url) : -1;
    const body = UI.openDrawer("Picture", p.group ? "Same picture · group " + p.group : (p.sources || [])[0] || "");

    // the picture itself, large, then what it is
    const img = UI.queueImg(el("img", { class: "bigimg", alt: "picture" }), p.url, true);
    img.addEventListener("error", () => img.replaceWith(el("div", { class: "empty-line", text: "The image could not be loaded (the host may have removed it or blocked the download)." })));
    img.title = "Open full screen";
    body.append(UI.viewable(img, p, list && at >= 0 ? list : null));
    if (list && list.length > 1 && at >= 0) {
      const prev = UI.btn("Previous", { icon: "chevron-l", cls: "sm" }), next = UI.btn("Next", { icon: "chevron", cls: "sm" });
      prev.addEventListener("click", () => UI.showPhoto(list[(at - 1 + list.length) % list.length], list));
      next.addEventListener("click", () => UI.showPhoto(list[(at + 1) % list.length], list));
      body.append(el("div", { class: "dhead" }, prev, el("span", { class: "muted num", text: `${at + 1} / ${list.length}` }), next, el("span", { class: "grow" })));
    }

    const px = p.width ? `${p.width} × ${p.height} px` : "";
    const mp = p.width ? ((p.width * p.height) / 1e6).toFixed(1) + " megapixels" : "";
    const meta = p.meta || {};
    const device = [meta.Make, meta.Model].filter(Boolean).join(" ") || p.camera || "";
    const gps = parseGPS(p.gps);
    body.append(UI.section("About this picture", facts([
      ["Real size", px ? px + (mp ? " · " + mp : "") : "not read"],
      ["File", [UI.fmtBytes(p.bytes), (p.content_type || "").replace("image/", "").toUpperCase()].filter(Boolean).join(" · ")],
      ["Taken with", device || "no camera or phone is recorded in the file", !device],
      ["Taken on", p.taken || "no capture time in the file", !p.taken],
      ["Software", meta.Software],
      ["Lens", meta.LensModel || meta.Lens],
      ["Settings", [meta.ISO && "ISO " + meta.ISO, meta.FNumber && "f/" + meta.FNumber, meta.ExposureTime && meta.ExposureTime + " s", meta.FocalLength].filter(Boolean).join(" · ")],
      ["Author", meta.Artist || meta.Creator],
      ["Serial number", meta.SerialNumber || meta.BodySerialNumber],
      ["Found at", (p.sources || []).length ? el("span", {}, ...(p.sources || []).map((s, i) => el("span", { class: "block", text: s }))) : "", true],
    ])));
    if (!p.taken && !device && !gps) body.append(K.hint("Most sites strip the camera, time and place from a picture when it is uploaded, so an empty row usually means 'removed by the site', not 'none existed'."));

    if (gps) {
      body.append(UI.section("Where it was taken", facts([
        ["Coordinates", gps.lat + ", " + gps.lon],
        ["Open map", linkTo(OSM(gps.lat, gps.lon), "OpenStreetMap")],
      ]), UI.mapPreview(gps.lat, gps.lon, "where the picture was taken"),
      K.hint("Read from the picture's own EXIF data. It shows where the camera was, which is not always where the person lives.")));
    }
    if (meta.OCRText) body.append(UI.section("Text read inside the picture (OCR)", el("p", { class: "post-t", text: meta.OCRText })));
    if (p.brand) body.append(K.hint("This looks like site artwork or a shared default picture (" + p.brand + "), so it is never compared with other pictures."));

    const extra = {};
    for (const [k, v] of Object.entries(meta)) if (!camKeys.includes(k)) extra[k] = v;
    if (p.group) extra["same picture"] = "group " + p.group + ": identical or near-identical picture used by several sources";
    if (p.sha256) extra.sha256 = p.sha256;
    if (p.dhash) extra["perceptual hash"] = p.dhash;
    if (Object.keys(extra).length) body.append(UI.section("Other details", UI.kvTable(extra)));

    const u = encodeURIComponent(p.url);
    const row = el("div", { class: "chips" });
    for (const [label, href] of [
      ["Google Lens", "https://lens.google.com/uploadbyurl?url=" + u],
      ["Yandex Images", "https://yandex.com/images/search?rpt=imageview&url=" + u],
      ["TinEye", "https://tineye.com/search?url=" + u],
      ["SauceNAO", "https://saucenao.com/search.php?url=" + u],
      ["Bing Visual Search", "https://www.bing.com/images/search?view=detailv2&iss=sbi&q=imgurl:" + u],
    ]) row.append(el("a", { class: "btn sm", href, target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: label })));
    body.append(UI.section("Reverse image search (opens an external site)", row,
      el("p", { class: "hint", text: "Sends this picture's address to that service. Reverse search finds other places the same photo appears: the strongest way to tie accounts together or spot a stolen photo." })));

    const href = UI.safeHref(p.url);
    const act = el("div", { class: "chips" }, UI.copyBtn(p.url, "picture link"));
    if (href) act.prepend(el("a", { class: "btn sm", href, target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: "Open the original" })));
    body.append(UI.section("Link", el("a", { href: href || null, target: "_blank", rel: "noopener noreferrer", class: "wrap", text: p.url }), act));
    body.append(UI.section("Your notes", UI.notes.box("photo:" + (p.sha256 || p.url), "Where you saw it, what it shows, what you verified…")));
    $drawerFocus();
  };
  const $drawerFocus = () => { const b = document.getElementById("drawerClose"); if (b) b.focus(); };

  // ------------------------------------------------------------------- post
  UI.showPost = function showPost(p, siblings) {
    const body = UI.openDrawer(p.platform + " · " + p.kind, "@" + p.handle);
    const href = p.url ? UI.safeHref(p.url) : null;
    const when = p.time ? new Date(p.time) : null;
    const whenText = when && !isNaN(when) ? when.toISOString().replace("T", " ").slice(0, 16) + " UTC" : (p.time || "");

    const acct = UI.findAccountFor && UI.findAccountFor(p);
    const who = el("div", { class: "dhead" });
    const nameBtn = UI.btn("@" + p.handle, { icon: "at", cls: "sm" });
    if (acct) nameBtn.addEventListener("click", () => UI.showAccount(acct)); else nameBtn.disabled = true;
    who.append(nameBtn, el("span", { class: "muted", text: whenText }), el("span", { class: "grow" }));
    if (href) who.append(el("a", { class: "btn sm", href, target: "_blank", rel: "noopener noreferrer" }, UI.icon("external"), el("span", { text: "Open the post" })));
    if (p.url) who.append(UI.copyBtn(p.url, "post link"));
    body.append(who);

    if (p.kind === "boost" && p.author) body.append(el("div", { class: "muted", text: "Shared a post by " + p.author }));
    if (p.reply_to) body.append(el("div", { class: "muted", text: "Replying to " + p.reply_to }));
    if (p.text) body.append(el("p", { class: "post-t big", text: p.text }));

    const pics = (p.media || []).filter((u) => UI.safeHref(u));
    if (pics.length) {
      const row = el("div", { class: "post-pics" });
      const items = pics.map((u) => ({ url: u, sources: ["post by @" + p.handle + (p.url ? " · " + p.url : "")] }));
      items.forEach((it) => {
        const im = UI.queueImg(el("img", { class: "post-img clickable", alt: "picture in the post", tabindex: "0", role: "button" }), it.url);
        im.addEventListener("error", () => im.remove());
        const open = () => UI.viewPhoto(it, items);
        im.addEventListener("click", open);
        im.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } });
        row.append(im);
      });
      body.append(UI.section("Pictures in this post (click one to view it full screen)", row));
    }

    const react = [["Likes", p.likes], ["Shares", p.reposts], ["Replies", p.replies], ["Views", p.views]].filter((x) => x[1]);
    if (react.length) body.append(UI.section("Reaction", el("div", { class: "statrow" }, ...react.map(([k, v]) => el("div", { class: "stat-tile" }, el("b", { class: "num", text: UI.n(v) }), el("span", { text: k }))))));
    else body.append(UI.section("Reaction", K.hint("This place does not show likes, shares or views to visitors who are not signed in.")));

    const kv = {};
    if (p.lang) kv.language = p.lang;
    if (p.tags && p.tags.length) kv.tags = p.tags.map((t) => "#" + t.replace(/^#/, "")).join("  ");
    if (p.mentions && p.mentions.length) kv.mentions = p.mentions.join(", ");
    if (p.id) kv.id = p.id;
    if (Object.keys(kv).length) body.append(UI.section("Details", UI.kvTable(kv)));
    if ((p.links || []).length) body.append(UI.section("Links in the post", el("ul", { class: "plain" }, ...p.links.map((l) => el("li", {}, linkTo(l, UI.clip(l, 80)))))));

    if (p.place || (p.lat && p.lon)) {
      const rows = [["Place", p.place]];
      if (p.lat && p.lon) { rows.push(["Coordinates", p.lat + ", " + p.lon], ["Open map", linkTo(OSM(p.lat, p.lon), "OpenStreetMap")]); }
      body.append(UI.section("Where it was posted", facts(rows), p.lat && p.lon ? UI.mapPreview(p.lat, p.lon, p.place || "post location") : null));
    }
    if (href) body.append(UI.section("Link", el("a", { href, target: "_blank", rel: "noopener noreferrer", class: "wrap", text: p.url })));
    body.append(UI.section("Your notes", UI.notes.box("post:" + (p.url || p.platform + ":" + p.handle + ":" + (p.id || p.time)), "Why this post matters…")));
    $drawerFocus();
  };
})();
