"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Helpers around the "new investigation" form: inline checks of what was typed, "paste anything" detection,
// and a short memory of recent searches. The memory lives in this tab's session storage only (it is gone when
// the tab closes), because the typed details belong to the person being investigated.
(function () {
  const { $, el } = UI;

  const LABEL = { full_name: "Full name", username: "Username / handle", alias: "Nickname / alias", email: "E-mail", phone: "Phone", domain: "Domain, website or profile link", ip: "IP address", asn: "ASN", wallet: "Crypto wallet", company: "Company / organisation", location: "Location", coords: "Coordinates (lat, lon)" };
  const FIELD_NAMES = Object.keys(LABEL);

  // ------------------------------------------------------------------ checks
  const V4 = /^(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}$/;
  const isV4 = (s) => V4.test(s);
  const isV6 = (s) => s.includes(":") && /^[0-9a-f:.]+$/i.test(s) && (s.match(/:/g) || []).length >= 2 && (s.match(/::/g) || []).length <= 1 && s.split(":").every((p) => p.length <= 4 || isV4(p));
  const hostOf = (v) => {
    const s = v.trim();
    try { return new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(s) ? s : "http://" + s).hostname; } catch (e) { return ""; }
  };
  const isHost = (h) => /^([\p{L}\p{N}]([\p{L}\p{N}-]{0,61}[\p{L}\p{N}])?\.)+(xn--[a-z0-9-]+|\p{L}{2,})$/iu.test(h) || isV4(h) || h === "localhost";
  const WALLET = /^(0x[0-9a-fA-F]{40}|(bc1|tb1)[a-z0-9]{20,80}|[13][a-km-zA-HJ-NP-Z1-9]{25,34}|[LM][a-km-zA-HJ-NP-Z1-9]{26,33}|T[1-9A-HJ-NP-Za-km-z]{33}|r[1-9A-HJ-NP-Za-km-z]{24,34}|[48][0-9AB][1-9A-HJ-NP-Za-km-z]{93}|[1-9A-HJ-NP-Za-km-z]{32,44}|(bitcoincash:)?[qp][a-z0-9]{41})$/;

  // field -> function(value) returning "" (fine), or a message. block: false = a warning that does not stop the run.
  const RULES = {
    email: { fn: (v) => (/^[^\s@]+@[^\s@]+\.[^\s@]{2,}$/.test(v) ? "" : "This does not look like an e-mail address. Expected name@example.com.") },
    phone: { fn: (v) => {
      // international (+ or 00), or a national number: the server reads the country from the place, the e-mail or the number itself
      const d = v.replace(/[\u0660-\u0669]/g, (c) => String(c.charCodeAt(0) - 0x660)).replace(/[\u06F0-\u06F9]/g, (c) => String(c.charCodeAt(0) - 0x6F0)).replace(/[\s().-]/g, "");
      return /^(\+|00)?[0-9]{7,15}$/.test(d) ? "" : "Use digits only, with the country code if you know it, for example +15551234567.";
    } },
    ip: { fn: (v) => (isV4(v) || isV6(v) ? "" : "This is not an IPv4 or IPv6 address. Example: 203.0.113.10.") },
    asn: { fn: (v) => (/^(AS)?\d{1,10}$/i.test(v) ? "" : "An ASN is a number, optionally written AS13335.") },
    domain: { fn: (v) => (/\s/.test(v) ? "Remove the spaces: give one domain or one link." : isHost(hostOf(v)) ? "" : "This does not look like a domain or a link. Example: example.com or https://x.com/handle.") },
    wallet: { block: false, fn: (v) => (WALLET.test(v) ? "" : "This is not a known wallet address format. It will still be tried as typed.") },
    coords: { fn: (v) => { const m = /^\s*(-?\d{1,3}(?:\.\d+)?)\s*[,;\s]\s*(-?\d{1,3}(?:\.\d+)?)\s*$/.exec(v); return m && Math.abs(+m[1]) <= 90 && Math.abs(+m[2]) <= 180 ? "" : "Use latitude then longitude, for example 30.0444, 31.2357."; } },
  };
  const touched = new Set();

  function show(name, msg, block) {
    const input = $("f_" + name);
    if (!input) return;
    let m = input.parentElement.querySelector(".fmsg");
    if (!msg) { if (m) m.remove(); input.removeAttribute("aria-invalid"); input.removeAttribute("aria-describedby"); input.classList.remove("warn-in"); return; }
    if (!m) { m = el("div", { class: "fmsg", id: "fm_" + name, role: "alert" }); input.after(m); }
    m.className = "fmsg" + (block === false ? " soft" : "");
    m.replaceChildren(UI.icon("alert"), el("span", { text: msg }));
    input.setAttribute("aria-describedby", m.id);
    if (block === false) { input.removeAttribute("aria-invalid"); input.classList.add("warn-in"); } else { input.setAttribute("aria-invalid", "true"); input.classList.remove("warn-in"); }
  }
  function check(name) {
    const r = RULES[name], input = $("f_" + name);
    if (!r || !input) return true;
    const v = input.value.trim();
    const msg = v ? r.fn(v) : "";
    show(name, msg, r.block);
    return !msg || r.block === false;
  }
  UI.validateForm = function validateForm() {
    let ok = true, first = null;
    for (const n of Object.keys(RULES)) {
      touched.add(n);
      if (!check(n)) { ok = false; if (!first) first = $("f_" + n); }
    }
    if (first) { const d = first.closest("details"); if (d) d.open = true; first.focus(); }
    return ok;
  };
  UI.resetValidation = function resetValidation() { touched.clear(); for (const n of Object.keys(RULES)) show(n, ""); const r = $("pasteRes"); if (r) r.replaceChildren(); };

  // ----------------------------------------------------------- fill / remember
  const values = () => { const o = {}; for (const n of [...FIELD_NAMES, "date_from", "date_to"]) { const i = $("f_" + n); if (i && i.value.trim()) o[n] = i.value.trim(); } return o; };
  function fill(vals, overwrite) {
    const done = [], skipped = [];
    for (const [n, v] of Object.entries(vals)) {
      const i = $("f_" + n);
      if (!i) continue;
      if (i.value.trim() && !overwrite && i.value.trim() !== v) { skipped.push([n, v]); continue; }
      i.value = v;
      i.dispatchEvent(new Event("input", { bubbles: true }));
      const d = i.closest("details"); if (d) d.open = true;
      done.push([n, v]);
      if (RULES[n]) { touched.add(n); check(n); }
    }
    return { done, skipped };
  }
  const recents = () => { try { const a = JSON.parse(UI.session.get("recent") || "[]"); return Array.isArray(a) ? a : []; } catch (e) { return []; } };
  const labelOf = (v) => UI.clip(Object.values(v).slice(0, 3).join(" · "), 46);
  UI.rememberSearch = function rememberSearch() {
    const v = values();
    if (!Object.keys(v).length) return;
    const key = JSON.stringify(v);
    const list = recents().filter((r) => JSON.stringify(r.v) !== key);
    list.unshift({ at: Date.now(), v });
    UI.session.set("recent", JSON.stringify(list.slice(0, 8)));
    drawRecents();
  };

  // ------------------------------------------------------------ paste anything
  function detect(text) {
    const out = [];
    let rest = " " + text + " ";
    const take = (re, field, map) => { rest = rest.replace(re, (m) => { out.push([field, map ? map(m) : m.trim()]); return " "; }); };
    take(/https?:\/\/[^\s,;<>"']+/gi, "domain");
    take(/[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}/g, "email");
    take(/\b(\d{1,3}(\.\d{1,3}){3})\b/g, "ip");
    take(/\+\d[\d\s().-]{5,18}\d/g, "phone", (m) => m.trim().replace(/[\s().-]/g, ""));
    take(/(?:^|[\s,;])((?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4})(?=[\s,;]|$)/gi, "ip", (m) => m.replace(/^[\s,;]/, ""));
    take(/\bAS\d{1,10}\b/gi, "asn", (m) => m.toUpperCase());
    take(/\b(0x[0-9a-fA-F]{40}|bc1[a-z0-9]{20,80}|[13][a-km-zA-HJ-NP-Z1-9]{25,34})\b/g, "wallet");
    take(/\b(?:[\p{L}\p{N}][\p{L}\p{N}-]*\.)+[a-z]{2,}\b/giu, "domain");
    take(/(^|\s)@([\w.-]{2,40})/g, "username", (m) => m.trim().replace(/^@/, ""));
    const left = rest.split(/[\s,;]+/).filter(Boolean);
    if (left.length === 1) out.push(["username", left[0]]);
    else if (left.length >= 2 && left.length <= 5) out.push(["full_name", left.join(" ")]);
    else if (left.length > 5) out.push(["_unused", left.join(" ")]);
    return out;
  }
  UI.detectPasted = detect;

  function buildPaste(host) {
    const box = el("input", { type: "text", class: "input", id: "pasteAny", placeholder: "e-mail, phone with +, link, IP, @handle or a name", autocomplete: "off", spellcheck: "false", "aria-label": "Paste anything", maxlength: "600" });
    const go = UI.btn("Fill", { cls: "sm", icon: "check", title: "Detect the type and fill the matching fields" });
    const res = el("div", { id: "pasteRes", class: "paste-res", role: "status" });
    const run = () => {
      const t = box.value.trim();
      if (!t) return;
      const found = detect(t);
      const first = {}, extra = [];
      for (const [f, v] of found) { if (f === "_unused") { extra.push(["", v]); continue; } if (first[f]) extra.push([f, v]); else first[f] = v; }
      const { done, skipped } = fill(first, false);
      const chips = [];
      for (const [n, v] of done) chips.push(el("span", { class: "tag ok-tag" }, UI.icon("check"), el("span", { text: LABEL[n] }), el("span", { class: "mono", text: UI.clip(v, 40) })));
      for (const [n, v] of skipped.concat(extra)) chips.push(el("span", { class: "tag" }, el("span", { text: n ? "Not used, already filled or repeated:" : "Not recognised:" }), n ? el("span", { text: LABEL[n] }) : null, el("span", { class: "mono", text: UI.clip(v, 40) })));
      res.replaceChildren(...(chips.length ? chips : [el("span", { class: "hint", text: "Nothing recognised. Try an e-mail, a phone number with +, a link or an IP." })]));
      if (done.length) box.value = "";
    };
    go.addEventListener("click", run);
    box.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); run(); } });
    box.addEventListener("paste", () => setTimeout(() => { if (/\n|[@/.+:]/.test(box.value) && box.value.trim().length > 3) run(); }, 0));
    host.append(el("label", { class: "paste-l", for: "pasteAny" }, el("span", { text: "Paste anything" })), el("div", { class: "paste-row" }, box, go), res);
  }

  // ---------------------------------------------------------- recents / restore
  let restoreBtn, recentSel;
  function drawRecents() {
    if (!recentSel) return;
    const list = recents();
    restoreBtn.hidden = list.length === 0;
    recentSel.hidden = list.length === 0;
    recentSel.replaceChildren(el("option", { value: "", text: "Recent searches…" }), ...list.map((r, i) => el("option", { value: String(i), text: labelOf(r.v) })), list.length ? el("option", { value: "clear", text: "Forget recent searches" }) : null);
  }
  function applyRecent(r) {
    UI.resetValidation();
    document.querySelectorAll("#fields input:not([type=checkbox])").forEach((i) => { if (i.id !== "pasteAny") { i.value = ""; } });
    fill(r.v, true);
    document.querySelectorAll("#fields .fgroup").forEach((d) => d.dispatchEvent(new Event("input", { bubbles: true })));
    UI.toast("Search restored");
  }

  const orig = UI.buildForm;
  UI.buildForm = function (info) {
    orig(info);
    const fields = $("fields");
    const wrap = el("div", { class: "qa" });
    buildPaste(wrap);
    restoreBtn = UI.btn("Restore last search", { cls: "sm", icon: "clock", title: "Fill the form with the last search you ran in this tab" });
    recentSel = el("select", { class: "recent-sel", "aria-label": "Recent searches" });
    restoreBtn.addEventListener("click", () => { const l = recents(); if (l.length) applyRecent(l[0]); });
    recentSel.addEventListener("change", () => {
      const v = recentSel.value; recentSel.value = "";
      if (v === "clear") { UI.session.set("recent", "[]"); drawRecents(); UI.toast("Recent searches forgotten"); return; }
      const r = recents()[Number(v)]; if (r) applyRecent(r);
    });
    wrap.append(el("div", { class: "qa-row" }, restoreBtn, recentSel));
    fields.before(wrap);
    drawRecents();
    // inline checks: on leaving a field, then live while it is wrong
    for (const n of Object.keys(RULES)) {
      const i = $("f_" + n);
      if (!i) continue;
      i.addEventListener("blur", () => { touched.add(n); check(n); });
      i.addEventListener("input", () => { if (touched.has(n)) check(n); });
    }
  };
})();
