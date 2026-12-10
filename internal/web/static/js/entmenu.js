"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// The menu of a value: an e-mail, handle, account, link, domain, IP, phone, name, hash or wallet. The shared renderers mark the
// element that shows a value with UI.tagEntity (data-ent-type + data-ent); right-click, a long press on a touch screen, or
// Shift+F10 / the Menu key on a focused one opens this menu, adapted to the kind of value. Shift+right-click keeps the browser's
// own menu. Every action is one the interface already has (copy, the case search, the findings filter, the saved-case search,
// the hypothesis board, the new-investigation form, links to sites ARGUS already names); nothing new is sent anywhere.
(function () {
  const { el } = UI;
  const rtl = () => document.documentElement.dir === "rtl";

  // ------------------------------------------------------------- tagging
  /** Mark node as showing a value. extra: { handle (accounts: the bare handle), key (accounts: the account key) }. */
  UI.tagEntity = function tagEntity(node, type, value, extra) {
    if (!node || value == null || value === "") return node;
    node.setAttribute("data-ent-type", type || UI.guessType(value));
    node.setAttribute("data-ent", String(value));
    if (extra && extra.handle) node.setAttribute("data-ent-handle", extra.handle);
    if (extra && extra.key) node.setAttribute("data-ent-key", extra.key);
    node.setAttribute("aria-keyshortcuts", "Shift+F10");
    return node;
  };

  /** The kind of a bare value, for places that only have the text. */
  UI.guessType = function guessType(v) {
    const s = String(v || "").trim();
    if (/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s)) return "email";
    if (/^https?:\/\//i.test(s)) return "url";
    if (/^(\d{1,3}\.){3}\d{1,3}$/.test(s) || (/^[0-9a-f:]+$/i.test(s) && (s.match(/:/g) || []).length >= 2)) return "ip";
    if (/^AS\d{1,10}$/i.test(s)) return "asn";
    if (/^(0x[0-9a-fA-F]{40}|bc1[0-9a-z]{20,80}|[13][1-9A-HJ-NP-Za-km-z]{25,34})$/.test(s)) return "wallet";
    if (/^([0-9a-f]{32}|[0-9a-f]{40}|[0-9a-f]{64}|[0-9a-f]{128})$/i.test(s)) return "hash";
    if (/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$/i.test(s)) return "domain";
    if (/^\+?[0-9][0-9 ()-]{5,18}$/.test(s)) return "phone";
    return /\s/.test(s) ? "name" : "username";
  };

  /** Defanged form for reports and chats: hxxps://example[.]com/a, user[@]example[.]com, 192[.]0[.]2[.]1. */
  UI.defang = function defang(type, v) {
    const s = String(v);
    const m = /^(https?)(:\/\/)([^/?#]*)(.*)$/i.exec(s);
    if (m) return m[1].replace(/^h(tt)/i, (x) => (x[0] === "H" ? "HXX" : "hxx")) + m[2] + m[3].replace(/\./g, "[.]") + m[4];
    if (type === "email") return s.replace("@", "[@]").replace(/\./g, (d, i) => (i > s.indexOf("@") ? "[.]" : d));
    if (type === "ip" && s.includes(":")) return s.replace(/:/g, "[:]");
    return s.replace(/\./g, "[.]");
  };
  const DEFANG = new Set(["url", "account", "domain", "ip", "email"]);

  const WORD = { email: "E-mail", username: "Username", account: "Account", url: "Link", domain: "Domain", ip: "IP address", phone: "Phone number", name: "Name", organisation: "Organisation", location: "Place", wallet: "Crypto address", hash: "Hash", asn: "ASN", image: "Picture" };
  const ICON = { hash: "hash", account: "at", url: "link" };
  const iconOf = (t) => ICON[t] || UI.type(t).icon;

  // ------------------------------------------------- new investigation from a value
  const FIELD = { email: "email", username: "username", phone: "phone", domain: "domain", url: "domain", ip: "ip", asn: "asn", wallet: "wallet", name: "full_name", organisation: "company", location: "location" };
  const fieldFor = (ent) => (ent.type === "account" ? (ent.handle ? ["username", ent.handle] : ["domain", ent.value]) : FIELD[ent.type] ? [FIELD[ent.type], ent.value] : null);
  /** Empty the form, put the value in the field that fits it, open the form. The old values come back with Undo. */
  UI.scanWith = function scanWith(ent) {
    const fv = fieldFor(ent);
    const input = fv && document.getElementById("f_" + fv[0]);
    if (!input) return false;
    const fields = [...document.querySelectorAll("#fields input:not([type=checkbox]):not([type=file]), #fields textarea")];
    const before = fields.map((i) => [i, i.value]);
    const changed = (i) => i.dispatchEvent(new Event("input", { bubbles: true }));
    for (const i of fields) if (i.value) { i.value = ""; changed(i); }
    if (UI.resetValidation) UI.resetValidation();
    input.value = fv[1];
    changed(input);
    UI.showPanel(true);
    UI.panelTab("new");
    input.focus();
    UI.toast("Form filled with this value: review it, then start", { undo: () => { for (const [i, v] of before) if (i.value !== v) { i.value = v; changed(i); } } });
    return true;
  };

  // ------------------------------------------------------------- actions
  const lookups = (ent) => {
    const v = encodeURIComponent(ent.value);
    if (ent.type === "domain") return [["Registration (RDAP)", "https://rdap.org/domain/" + v], ["Certificates (crt.sh)", "https://crt.sh/?q=" + v], ["Internet Archive", "https://web.archive.org/web/*/" + v]];
    if (ent.type === "ip") return [["Registration (RDAP)", "https://rdap.org/ip/" + v], ["RIPEstat", "https://stat.ripe.net/" + v], ["BGP.he.net", "https://bgp.he.net/ip/" + v]];
    if (ent.type === "asn") return [["Registration (RDAP)", "https://rdap.org/autnum/" + encodeURIComponent(ent.value.replace(/^AS/i, ""))], ["BGP.he.net", "https://bgp.he.net/" + encodeURIComponent(ent.value.toUpperCase())]];
    return [];
  };

  function hypothesisItems(ent) {
    const H = UI.hypotheses;
    const text = (WORD[ent.type] || "Value") + ": " + (ent.handle ? "@" + ent.handle + " · " : "") + ent.value;
    const ref = /^https?:\/\//i.test(ent.value) ? ent.value : "";
    const out = [];
    for (const h of H.list()) {
      out.push({ head: h.title || "Untitled hypothesis" });
      out.push({ label: "Supports it", icon: "plus", run: () => H.add(h, "for", text, ref) && UI.toast("Added to the hypothesis") });
      out.push({ label: "Speaks against it", icon: "minus", run: () => H.add(h, "against", text, ref) && UI.toast("Added to the hypothesis") });
    }
    out.push("-", { label: "New hypothesis about this value", icon: "layers", run: () => { const h = H.create("About " + (ent.handle ? "@" + ent.handle : ent.value)); if (h && H.add(h, "for", text, ref)) UI.toast("Hypothesis added to the board"); } });
    return out;
  }

  function items(ent) {
    const S = UI.S;
    const out = [];
    const known = S && S.entities && S.entities.get(ent.type + ":" + ent.value.toLowerCase());
    if (ent.type === "account" && ent.key && UI.showAccountByKey) out.push({ label: "Open the details", icon: "panel", run: () => UI.showAccountByKey(ent.key) });
    else if (known) out.push({ label: "Open the details", icon: "panel", run: () => UI.showEntity(known) });
    out.push({ label: "Copy", icon: "copy", run: () => UI.copy(ent.value, "value") });
    if (ent.handle) out.push({ label: "Copy the handle", icon: "at", run: () => UI.copy(ent.handle, "handle") });
    if (DEFANG.has(ent.type) || /^https?:\/\//i.test(ent.value)) {
      const d = UI.defang(ent.type, ent.value);
      if (d !== ent.value) out.push({ label: "Copy defanged", icon: "shield", sub: UI.clip(d, 28), run: () => UI.copy(d, "defanged value") });
    }
    const href = ent.type === "domain" ? UI.safeHref("https://" + ent.value) : /^https?:\/\//i.test(ent.value) ? UI.safeHref(ent.value) : null;
    if (href) out.push({ label: "Open in a new tab", icon: "external", href });
    const needle = ent.handle || ent.value;
    if (S) {
      out.push("-");
      out.push({ label: "Search this case for it", icon: "search", sub: "Ctrl+K", run: () => UI.openPalette(needle) });
      out.push({ label: "Show everywhere it appears", icon: "filter", run: () => UI.gotoFindings({ q: needle }) });
    } else out.push("-");
    out.push({ label: "Search the saved cases", icon: "folder", disabled: needle.length < 3, title: needle.length < 3 ? "Needs at least 3 characters" : null, run: () => UI.showCases(needle) });
    if (S && UI.hypotheses && UI.notes && UI.notes.ready()) out.push({ label: "Add to a hypothesis", icon: "layers", submenu: () => hypothesisItems(ent) });
    if (fieldFor(ent)) out.push("-", { label: "New investigation from this value", icon: "plus", run: () => UI.scanWith(ent) });
    const ext = lookups(ent);
    if (ext.length) {
      out.push("-", { head: "Look it up (opens an external site)" });
      for (const [label, url] of ext) out.push({ label, icon: "external", href: url });
    }
    return out;
  }

  // ---------------------------------------------------------------- menu
  let cur = null; // { box, ent, opener, node, at }

  function close(refocus) {
    if (!cur) return;
    const { box, opener } = cur;
    cur = null;
    box.remove();
    if (refocus && opener && document.contains(opener)) opener.focus({ preventScroll: true });
  }
  UI.closeEntityMenu = () => close(false);

  const enabled = (box) => [...box.querySelectorAll('[role="menuitem"]')].filter((x) => x.getAttribute("aria-disabled") !== "true");
  const focusItem = (box, i) => { const list = enabled(box); if (!list.length) return; const n = (i + list.length) % list.length; list[n].focus(); };

  function fill(box, ent, list, back) {
    box.replaceChildren(el("div", { class: "em-head", role: "presentation" }, UI.icon(iconOf(ent.type)), el("span", { class: "em-kind", text: WORD[ent.type] || "Value" }),
      el("span", { class: "em-val", translate: "no", text: UI.clip(ent.handle ? "@" + ent.handle : ent.value, 60) })));
    if (back) {
      const b = el("button", { type: "button", role: "menuitem", class: "menu-item em-back flip-rtl", tabindex: "-1" }, UI.icon("chevron-l"), el("span", { text: "Back" }));
      b.addEventListener("click", () => { fill(box, ent, items(ent)); focusItem(box, 0); });
      box.append(b);
    }
    for (const it of list) {
      if (it === "-") { if (box.lastChild && !box.lastChild.classList.contains("em-sep") && !box.lastChild.classList.contains("em-head")) box.append(el("div", { class: "em-sep", role: "separator" })); continue; }
      if (it.head) { box.append(el("div", { class: "em-group", role: "presentation", text: it.head })); continue; }
      const kids = [UI.icon(it.icon || "circle"), el("span", { class: "em-l", text: it.label }), it.sub ? el("span", { class: "menu-sub", translate: "no", text: it.sub }) : null, it.submenu ? UI.icon("chevron", "em-more") : null];
      let node;
      if (it.href) node = el("a", { role: "menuitem", class: "menu-item", tabindex: "-1", href: it.href, target: "_blank", rel: "noopener noreferrer" }, ...kids);
      else node = el("button", { type: "button", role: "menuitem", class: "menu-item", tabindex: "-1", title: it.title, "aria-disabled": it.disabled ? "true" : null, "aria-haspopup": it.submenu ? "menu" : null }, ...kids);
      node.addEventListener("click", (e) => {
        if (it.disabled) { e.preventDefault(); return; }
        if (it.submenu) { fill(box, ent, it.submenu(), true); focusItem(box, 1); return; }
        close(true);
        if (it.run) it.run();
      });
      if (it.submenu) node._sub = true;
      box.append(node);
    }
    if (box.lastChild && box.lastChild.classList.contains("em-sep")) box.lastChild.remove();
  }

  function place(box, x, y) {
    const w = box.offsetWidth, h = box.offsetHeight, W = window.innerWidth, Hh = window.innerHeight;
    let left = rtl() ? x - w : x;
    if (left + w > W - 8) left = x - w;
    if (left < 8) left = Math.min(Math.max(8, x), W - w - 8);
    let top = y;
    if (top + h > Hh - 8) top = Math.max(8, y - h);
    box.style.left = Math.max(8, left) + "px";
    box.style.top = Math.max(8, Math.min(top, Hh - h - 8)) + "px";
  }

  /** Open the menu of ent ({type, value, handle?, key?}) at a screen point. opener gets the focus back when it closes. */
  UI.entityMenu = function entityMenu(ent, at, opener, viaKeys) {
    close(false);
    if (UI.closePopover) UI.closePopover();
    const box = el("div", { class: "popover menu emenu", role: "menu", tabindex: "-1", "aria-label": "Actions for " + (WORD[ent.type] || "value") + " " + UI.clip(ent.value, 60) });
    fill(box, ent, items(ent));
    document.body.append(box);
    place(box, at.x, at.y);
    cur = { box, ent, opener: opener || document.activeElement, node: opener, at: Date.now() };
    box.addEventListener("keydown", (e) => onKey(e, box, ent));
    if (viaKeys) focusItem(box, 0); else box.focus({ preventScroll: true });
  };

  function onKey(e, box, ent) {
    const list = enabled(box);
    const i = list.indexOf(document.activeElement);
    const fwd = rtl() ? "ArrowLeft" : "ArrowRight", backKey = rtl() ? "ArrowRight" : "ArrowLeft";
    e.stopPropagation(); // the page's single-key shortcuts must not fire behind the menu
    if (e.key === "ArrowDown") { e.preventDefault(); focusItem(box, i + 1); }
    else if (e.key === "ArrowUp") { e.preventDefault(); focusItem(box, i < 0 ? -1 : i - 1); }
    else if (e.key === "Home") { e.preventDefault(); focusItem(box, 0); }
    else if (e.key === "End") { e.preventDefault(); focusItem(box, -1); }
    else if (e.key === "Escape") { e.preventDefault(); close(true); }
    else if (e.key === "Tab") { e.preventDefault(); close(true); }
    else if ((e.key === "Enter" || e.key === " ") && i >= 0) { e.preventDefault(); list[i].click(); }
    else if (e.key === fwd && i >= 0 && list[i]._sub) { e.preventDefault(); list[i].click(); }
    else if (e.key === backKey && box.querySelector(".em-back")) { e.preventDefault(); fill(box, ent, items(ent)); focusItem(box, 0); }
    else if (e.key.length === 1 && /\S/.test(e.key) && !e.ctrlKey && !e.metaKey && !e.altKey) {
      const k = e.key.toLowerCase();
      const order = list.slice(i + 1).concat(list.slice(0, i + 1));
      const hit = order.find((x) => (x.textContent || "").trim().toLowerCase().startsWith(k));
      if (hit) { e.preventDefault(); hit.focus(); }
    }
  }

  // ------------------------------------------------------------- triggers
  const entOf = (node) => ({ type: node.getAttribute("data-ent-type") || "username", value: node.getAttribute("data-ent"), handle: node.getAttribute("data-ent-handle") || "", key: node.getAttribute("data-ent-key") || "" });
  const focusable = (n) => n && (n.tabIndex >= 0 || /^(A|BUTTON|INPUT|SELECT|TEXTAREA)$/.test(n.tagName));
  function openFor(node, at, viaKeys) {
    if (cur && cur.node === node && Date.now() - cur.at < 900) return; // the same press reported twice (long press + contextmenu)
    UI.entityMenu(entOf(node), at, focusable(node) ? node : document.activeElement, viaKeys);
  }
  const pointAt = (node) => { const r = node.getBoundingClientRect(); return { x: rtl() ? r.right - 6 : r.left + 6, y: r.bottom + 2 }; };

  let press = null;
  const cancelPress = () => { if (press) { clearTimeout(press.timer); press = null; } };
  document.addEventListener("contextmenu", (e) => {
    if (e.shiftKey) return; // Shift+right-click: the browser's own menu
    const node = e.target.closest && e.target.closest("[data-ent]");
    if (!node) return;
    const sel = window.getSelection ? window.getSelection() : null;
    if (sel && String(sel).trim() && node.contains(sel.anchorNode)) return; // selected text: let the browser copy it
    e.preventDefault();
    cancelPress();
    const fromKeys = e.button !== 2 && !e.clientX && !e.clientY;
    openFor(node, fromKeys ? pointAt(node) : { x: e.clientX, y: e.clientY }, fromKeys);
  });
  document.addEventListener("keydown", (e) => {
    if (!(e.key === "ContextMenu" || (e.shiftKey && e.key === "F10"))) return;
    const a = document.activeElement;
    const node = a && a.closest && a.closest("[data-ent]");
    if (!node) return;
    e.preventDefault();
    openFor(node, pointAt(node), true);
  });
  // long press on a touch screen; the click that ends it does not also open the item
  document.addEventListener("pointerdown", (e) => {
    if (cur && !cur.box.contains(e.target)) close(false);
    if (e.pointerType !== "touch") return;
    const node = e.target.closest && e.target.closest("[data-ent]");
    if (!node) return;
    cancelPress();
    const x = e.clientX, y = e.clientY;
    press = { x, y, timer: setTimeout(() => {
      press = null;
      const eat = (ev) => { ev.preventDefault(); ev.stopPropagation(); };
      document.addEventListener("click", eat, { capture: true, once: true });
      setTimeout(() => document.removeEventListener("click", eat, { capture: true }), 800);
      openFor(node, { x, y }, false);
    }, 550) };
  }, { passive: true });
  document.addEventListener("pointermove", (e) => { if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 10) cancelPress(); }, { passive: true });
  document.addEventListener("pointerup", cancelPress, { passive: true });
  document.addEventListener("pointercancel", cancelPress, { passive: true });
  window.addEventListener("scroll", (e) => { cancelPress(); if (cur && !cur.box.contains(e.target)) close(false); }, { capture: true, passive: true });
  window.addEventListener("resize", () => close(false));
  window.addEventListener("blur", () => close(false));
})();
