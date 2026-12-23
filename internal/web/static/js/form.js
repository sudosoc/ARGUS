"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Case panel: the "new investigation" form, the list of investigations in this
// session and the most recent saved cases.
(function () {
  const { $, el } = UI;

  UI.FIELDS = [
    { group: "Person", items: [
      { name: "full_name", label: "Full name", ph: "John Doe" },
      { name: "username", label: "Username / handle", ph: "johndoe", mono: 1 },
      { name: "alias", label: "Nickname / alias", ph: "Dark Knight" },
      { name: "email", label: "E-mail", ph: "john@example.com", mono: 1 },
      { name: "phone", label: "Phone", ph: "+15551234567", mono: 1 },
    ] },
    { group: "Infrastructure", items: [
      { name: "domain", label: "Domain, website or profile link", ph: "example.com · https://x.com/handle", mono: 1 },
      { name: "ip", label: "IP address", ph: "203.0.113.10", mono: 1 },
      { name: "asn", label: "ASN", ph: "AS13335", mono: 1 },
      { name: "wallet", label: "Crypto wallet", ph: "bc1q… or 0x…", mono: 1 },
    ] },
    { group: "Organisation & place", items: [
      { name: "company", label: "Company / organisation", ph: "Example Inc" },
      { name: "location", label: "Location", ph: "Cairo, Egypt" },
      { name: "coords", label: "Coordinates (lat, lon)", ph: "30.0444, 31.2357", mono: 1 },
    ] },
  ];

  // Rough running time for a request range (about 6 to 20 requests a second across many hosts).
  UI.estimate = function estimate(lo, hi) {
    const T = (x) => (UI.tr ? UI.tr(x) : x);
    const fmt = (sec) => (sec < 60 ? T("under a minute") : sec < 5400 ? T(Math.round(sec / 60) + " min") : T((sec / 3600).toFixed(1) + " h"));
    const a = fmt(lo / 20), b = fmt(hi / 6);
    return a === b ? T("about " + a) : T("roughly " + (sec0(lo / 20) ? T("1 min") : a) + " to " + b);
  };
  const sec0 = (sec) => sec < 60;

  // ------------------------------------------------------------- panel state
  UI.showPanel = function showPanel(open) {
    const root = document.documentElement;
    if (open) root.removeAttribute("data-panel"); else root.setAttribute("data-panel", "closed");
    $("panelToggle").setAttribute("aria-expanded", String(open));
    UI.store.set("panel", open ? "open" : "closed");
    // On a phone the panel is a slide-over with a scrim: it behaves as a modal (focus moves in, Tab stays in, Esc closes).
    const narrow = !!(window.matchMedia && window.matchMedia("(max-width: 1100px)").matches);
    const ws = $("workspace");
    if (ws) { if (open && narrow) ws.setAttribute("inert", ""); else if (!document.body.classList.contains("has-drawer") || !narrow) ws.removeAttribute("inert"); }
    const cp = $("casepanel");
    if (cp) cp.setAttribute("aria-modal", open && narrow ? "true" : "false");
    if (open && narrow) setTimeout(() => { const f = $("f_full_name") || cp.querySelector("input, button, select"); if (f && !cp.contains(document.activeElement)) f.focus({ preventScroll: true }); }, 0);
  };
  document.addEventListener("keydown", (e) => {
    const narrow = !!(window.matchMedia && window.matchMedia("(max-width: 1100px)").matches);
    if (!narrow || !UI.panelOpen()) return;
    const cp = $("casepanel");
    if (e.key === "Escape" && !e.defaultPrevented && cp && cp.contains(document.activeElement) && $("drawer").hidden && !document.querySelector(".overlay, .popover")) {
      e.preventDefault(); UI.showPanel(false); $("panelToggle").focus();
    } else if (e.key === "Tab" && cp && cp.contains(document.activeElement) && $("drawer").hidden) UI.trapTab(e, cp);
  });
  UI.panelOpen = () => document.documentElement.getAttribute("data-panel") !== "closed";

  UI.panelTab = function panelTab(name) {
    document.querySelectorAll(".ptab").forEach((b) => {
      const on = b.dataset.ptab === name;
      b.classList.toggle("active", on);
      b.setAttribute("aria-selected", String(on));
    });
    document.querySelectorAll(".cp-pane").forEach((p) => (p.hidden = p.dataset.pane !== name));
    if (name === "cases") UI.refreshSaved();
  };

  // --------------------------------------------------------------- form build
  UI.buildForm = function buildForm(info) {
    const root = $("fields");
    root.replaceChildren();

    // Collapsible groups remember whether they are open and how many fields are filled.
    const group = (title, host) => {
      const det = el("details", { class: "fgroup" });
      det.open = UI.store.get("grp_" + title, "1") === "1";
      const filled = el("span", { class: "filled" });
      det.append(el("summary", {}, UI.icon("chevron"), el("span", { class: "g-title", text: title }), filled));
      det.addEventListener("toggle", () => UI.store.set("grp_" + title, det.open ? "1" : "0"));
      det.addEventListener("input", () => {
        const n = [...det.querySelectorAll("input:not([type=checkbox]), textarea")].filter((i) => i.value.trim()).length;
        filled.textContent = n ? n + " filled" : "";
      });
      (host || root).append(det);
      return det;
    };

    for (const g of UI.FIELDS) {
      const det = group(g.group);
      for (const f of g.items) {
        const input = el("input", { name: f.name, id: "f_" + f.name, maxlength: "200", placeholder: f.ph, spellcheck: "false", autocomplete: "off", class: f.mono ? "mono-in" : "" });
        det.append(el("div", { class: "field" }, el("label", { for: "f_" + f.name }, el("span", { text: f.label }), UI.infoBtn(f.name)), input));
      }
    }

    // Period of interest
    const per = group("Period");
    for (const [name, label] of [["date_from", "From"], ["date_to", "To (optional)"]]) {
      per.append(el("div", { class: "field" }, el("label", { for: "f_" + name }, el("span", { text: label }), name === "date_from" ? UI.infoBtn("period") : null),
        el("input", { type: "date", name, id: "f_" + name, class: "mono-in" })));
    }

    // Files: pictures, documents and videos are analysed on this machine
    UI.uploads = [];
    const fl = group("Files");
    fl.append(UI.buildUploader());

    const ev = group("Evidence you already have");
    ev.append(el("div", { class: "field" },
      el("label", { for: "f_notes" }, el("span", { text: "Paste text (CV, LinkedIn page, bio…)" }), UI.infoBtn("notes")),
      el("textarea", { name: "notes", id: "f_notes", rows: "3", maxlength: "30000", class: "notes", placeholder: "Optional. Text you copied from a source SUDOSOC ARGUS cannot open." })));
    // Clipper: the operator logs in and looks at the page themself; this bookmarklet
    // only copies what is on screen so it can be pasted above. SUDOSOC ARGUS never logs in.
    const clip = el("a", { class: "btn sm", title: "Drag this to your bookmarks bar. On a page you are logged in to (e.g. a LinkedIn profile) click it, then paste into the box above." }, UI.icon("copy"), el("span", { text: "Copy page for SUDOSOC ARGUS" }));
    clip.setAttribute("href", "javascript:(()=>{const t=location.href+'\\n\\n'+document.body.innerText;navigator.clipboard.writeText(t).then(()=>alert('Copied '+t.length+' characters for SUDOSOC ARGUS. Paste them into the Paste text box.'),()=>prompt('Copy this text:',t.slice(0,3000)))})()");
    clip.addEventListener("click", (e) => { e.preventDefault(); UI.toast("Drag this button to your bookmarks bar, then click it on a profile you have open"); });
    ev.append(el("div", { class: "hint" }, clip, el("span", { text: "Logged-in pages: you open it, this only copies what you see." })));

    const check = (name, title, sub, checked) => {
      const cb = el("input", { type: "checkbox", name, id: "o_" + name });
      if (checked) cb.checked = true;
      return el("label", { class: "check", for: "o_" + name }, cb, el("span", { class: "t" }, el("b", { text: title }), el("small", { text: sub })), UI.infoBtn(name));
    };
    const tc = info.site_tiers || {};
    const nTier = (k, d) => UI.n(tc[k] || d);
    const tier = el("select", { name: "site_tier", id: "o_site_tier", "aria-label": "Username sites to probe" },
      el("option", { value: "quick", text: `1 · Quick · ${nTier("quick", 480)} sites · the most popular` }),
      el("option", { value: "core", text: `2 · Core · ${nTier("core", 1100)} sites · quick` }),
      el("option", { value: "extended", text: `3 · Extended · ${nTier("extended", 3200)} sites · faster pass` }),
      el("option", { value: "wide", text: `4 · Wide · ${nTier("wide", 5400)} sites · adds non-forum sites` }),
      el("option", { value: "all", text: `5 · All · ${nTier("all", 10600)} sites · nothing left out (default)`, selected: "" }));
    const tierNote = el("small", { class: "tier-note" });
    const TIER_NOTES = {
      quick: "Only the most visited platforms. Seconds to a minute; the fewest false leads, and the least coverage.",
      core: "Popular, well-maintained platforms. Minutes at most; the fewest false leads.",
      extended: "Adds the long tail of ordinary platforms. A faster pass when you are in a hurry.",
      wide: "Adds thousands of template-based sites that are not forums (link pages, portfolios, small services). Slower; more leads to verify.",
      all: "Everything: adds thousands of template-based forums and small communities. Slowest (one request per site per username) and the most leads to verify.",
    };
    const showTier = () => { tierNote.textContent = TIER_NOTES[tier.value] || ""; };
    tier.addEventListener("change", showTier); showTier();
    $("tier").replaceChildren(el("label", { class: "field-tier", for: "o_site_tier" }, el("span", { text: "Username sites" }), UI.infoBtn("site_tier")), tier, tierNote);
    const goalSel = el("select", { name: "goal", id: "goalSel", "aria-label": "What do you want to find out?" }, ...(info.goals || []).map((g) => el("option", { value: g.id, text: g.label })));
    const goalNote = el("small", { class: "tier-note" });
    const showGoal = () => { const g = (info.goals || []).find((x) => x.id === goalSel.value); goalNote.textContent = g ? g.question : ""; };
    goalSel.addEventListener("change", showGoal);
    try { const gv = UI.store.get("goal", ""); if (gv && (info.goals || []).some((x) => x.id === gv)) goalSel.value = gv; } catch (e) { /* ignore */ }
    goalSel.addEventListener("change", () => UI.store.set("goal", goalSel.value));
    showGoal();
    $("goal").replaceChildren(el("label", { class: "field-tier", for: "goalSel" }, el("span", { text: "What do you want to find out?" })), goalSel, goalNote);
    $("intensity").replaceChildren(check("aggressive", "Aggressive", "maximum coverage, slower, many more requests", true));
    $("options").replaceChildren(
      check("verify", "Verify social hits", "canary test removes false positives", false),
      check("derive", "Derive usernames from the name", "jdoe, john.doe, johnd…", false),
      check("discover", "Automatic discovery", "follows confirmed leads as long as they keep producing evidence; unconfirmed ones wait for your approval; every step is logged", false),
      check("no_pivot", "Don't follow discovered leads", "first pass only", false),
      check("browser", "Use local browser for LinkedIn", "headless Chrome/Edge, logged-out view", false),
      check("follow_posts", "Copy the posts of found accounts", "public posts of the best match's accounts on every place that shows them without a sign-in", true),
    );
    $("proxiesInfo").replaceChildren(UI.infoBtn("proxies"));

    const OPT_NAMES = ["aggressive", "verify", "derive", "discover", "no_pivot", "browser", "follow_posts"];
    const form = $("form");
    // Collectors: grouped by purpose with human names. The server describes them (/api/capabilities); until it answers, or if it cannot,
    // the plain list is shown, so the form always works.
    const box = $("modules");
    box.replaceChildren();
    const mods = [...info.modules].sort((a, b) => UI.modRank(a.name) - UI.modRank(b.name) || a.name.localeCompare(b.name));
    const count = $("modCount");
    let caps = {}, order = [];
    const form0 = $("form");
    const FIELD_OF = { name: ["full_name"], username: ["username", "alias"], email: ["email"], phone: ["phone"], domain: ["domain"], ip: ["ip"], asn: ["asn"], company: ["company"], wallet: ["wallet"], location: ["location"], coords: ["coords"], period: ["date_from"], notes: ["notes"], files: [] };
    const has = (field) => { const e = form0.elements[field]; return !!(e && String(e.value || "").trim()); };
    // A profile link typed in the Domain field and an e-mail address both give the server a username to search (the e-mail's local part), so they unlock username collectors too.
    const profileLink = () => { const e = form0.elements["domain"]; const v = e ? String(e.value || "").trim() : ""; if (!v) return false; try { const u = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(v) ? v : "http://" + v); return u.pathname.replace(/\/+$/, "").length > 1; } catch (x) { return false; } };
    const usernameCount = () => (has("username") ? 1 : 0) + (has("alias") ? 1 : 0) + (has("email") ? 1 : 0) + (profileLink() ? 1 : 0);
    const unlocked = (name) => { const c = caps[name]; if (!c || !(c.needs || []).length) return true; return c.needs.some((n) => n === "files" ? (UI.uploads || []).length > 0 : n === "username" ? usernameCount() > 0 : (FIELD_OF[n] || []).some(has)); };
    const REQ = { light: [1, 10], medium: [10, 100], heavy: [100, 1000] };
    const sync = () => {
      const all = [...box.querySelectorAll('input[name="mod"]')];
      const on = all.filter((c) => c.checked);
      count.textContent = on.length + "/" + all.length + " selected";
      // what the run would do with what is filled in now: collectors that have something to read, and a rough request range
      const use = on.filter((c) => unlocked(c.value));
      let lo = 0, hi = 0;
      for (const c of use) { const r = REQ[(caps[c.value] || {}).weight] || REQ.medium; lo += r[0]; hi += r[1]; }
      const pv = $("modPreview");
      if (use.some((c) => c.value === "social")) { // the username scan sends one request per site of the chosen level
        const sites = Number(tc[(form0.elements["site_tier"] || {}).value]) || 0;
        const names = Math.max(1, usernameCount()); // one request per site for every username the server will search
        if (sites) { const r = REQ[(caps.social || {}).weight] || REQ.heavy; lo += Math.round(sites * 0.7) * names - r[0]; hi += sites * names - r[1]; }
      }
      if (pv) pv.textContent = use.length ? `With what you entered: ${use.length} collectors have something to read, roughly ${UI.n(lo)} to ${UI.n(hi)}+ requests, ${UI.estimate(lo, hi)}. A rough guess; you see the exact plan before anything is sent.` : "Nothing selected has an input to read yet.";
      box.querySelectorAll("label.mod").forEach((l) => l.classList.toggle("idle", !unlocked(l.querySelector("input").value)));
      box.querySelectorAll("details.mgroup").forEach((d) => {
        const ins = [...d.querySelectorAll('input[name="mod"]')];
        const k = ins.filter((i) => unlocked(i.value)).length;
        d.querySelector(".mg-n").textContent = `${k}/${ins.length} can run`;
      });
    };
    const modLabel = (m) => {
      const c = caps[m.name];
      const label = c ? c.label : m.name;
      const need = m.optional ? "opt-in · " + (UI.MODULE_NEEDS[m.name] || "username") : UI.MODULE_NEEDS[m.name] || "any input";
      const cb = el("input", { type: "checkbox", name: "mod", value: m.name, id: "m_" + m.name, checked: m.optional ? null : "" });
      return el("label", { class: "check mod", for: "m_" + m.name, title: (c ? c.question + " — " : "") + m.description }, cb,
        el("span", { class: "t" }, el("b", { text: label }), el("span", { class: "need", text: need })),
        UI.infoBtn("mod:" + m.name));
    };
    const draw = () => {
      box.replaceChildren();
      const groups = order.length ? order : [""];
      for (const g of groups) {
        const list = g ? mods.filter((m) => (caps[m.name] || {}).group === g) : mods;
        if (!list.length) continue;
        if (!g) { list.forEach((m) => box.append(modLabel(m))); continue; }
        const det = el("details", { class: "mgroup", open: "" }, el("summary", {}, UI.icon("chevron"), el("span", { class: "g-title", text: g }), el("span", { class: "mg-n muted" })));
        list.forEach((m) => det.append(modLabel(m)));
        box.append(det);
      }
      for (const m of mods) if (order.length && !(caps[m.name] || {}).group) box.append(modLabel(m));
      restore();
      sync();
    };
    draw();
    UI.api("/api/capabilities").then((c) => {
      for (const x of c.collectors) caps[x.name] = x;
      order = c.groups;
      const saved = [...box.querySelectorAll('input[name="mod"]')].map((i) => [i.value, i.checked]);
      draw();
      for (const [v, on] of saved) { const i = box.querySelector(`input[name="mod"][value="${v}"]`); if (i) i.checked = on; }
      sync();
      markPreset(matchPreset());
    }).catch(() => { /* the plain list stays */ });
    $("modAll").onclick = () => { box.querySelectorAll('input[name="mod"]').forEach((c) => (c.checked = true)); saveOpts(); };
    $("modNone").onclick = () => { box.querySelectorAll('input[name="mod"]').forEach((c) => (c.checked = false)); saveOpts(); };

    // Presets: how much to read. They set the strength level and which collectors are ticked; opt-in collectors (they copy content) are never ticked by a preset.
    const presetDef = (name) => {
      const optional = new Set(mods.filter((m) => m.optional).map((m) => m.name));
      const quick = (n) => !optional.has(n) && ((caps[n] || {}).weight !== "heavy" || n === "social");
      return { quick: { tier: "quick", mod: quick, aggressive: false, verify: false }, standard: { tier: "extended", mod: (n) => !optional.has(n), aggressive: false, verify: false }, deep: { tier: "all", mod: (n) => !optional.has(n), aggressive: true, verify: true } }[name];
    };
    const markPreset = (name) => {
      document.querySelectorAll("#presets .seg").forEach((b) => { const on = b.dataset.preset === name; b.classList.toggle("on", on); b.setAttribute("aria-pressed", String(on)); });
      presetNote.textContent = PRESET_TEXT[name] || "";
    };
    // After a reload the saved options may or may not equal a preset: highlight one only when they do.
    const matchPreset = () => {
      const inputs = [...box.querySelectorAll('input[name="mod"]')];
      if (!inputs.length) return "";
      for (const name of ["quick", "standard", "deep"]) {
        const set = presetDef(name);
        if (form0.elements["site_tier"].value === set.tier && form0.elements["aggressive"].checked === set.aggressive && form0.elements["verify"].checked === set.verify && inputs.every((c) => c.checked === !!set.mod(c.value))) return name;
      }
      return "";
    };
    const preset = (name) => {
      const set = presetDef(name);
      box.querySelectorAll('input[name="mod"]').forEach((c) => { c.checked = set.mod(c.value); });
      form0.elements["site_tier"].value = set.tier;
      form0.elements["site_tier"].dispatchEvent(new Event("change"));
      form0.elements["aggressive"].checked = set.aggressive;
      form0.elements["verify"].checked = set.verify;
      UI.store.set("preset", name);
      saveOpts();
      markPreset(name);
    };
    const PRESET_TEXT = {
      quick: "Quick: the most popular sites and the light collectors only. Fewest false leads, least coverage.",
      standard: "Standard: every collector that applies, with a faster pass over the username sites.",
      deep: "Deep: all sites, canary checks and aggressive mode. Maximum coverage; slowest, with the most leads to verify.",
    };
    const presetNote = el("p", { id: "presetNote", class: "hint", role: "status" });
    $("presets").after(presetNote);
    $("presets").replaceChildren(...[["quick", "Quick", "popular sites and light collectors, a minute or two"], ["standard", "Standard", "everything that applies, a faster site pass"], ["deep", "Deep", "all sites, canary checks, maximum coverage; slowest"]].map(([id, label, tip]) => {
      const b = el("button", { type: "button", class: "seg", "data-preset": id, title: tip, text: label });
      b.addEventListener("click", () => preset(id));
      return b;
    }));
    form0.addEventListener("input", () => sync());
    markPreset(matchPreset());

    // Remember options and collector selection (never the subject's details).
    function saveOpts() {
      const o = { mods: [...box.querySelectorAll('input[name="mod"]')].filter((c) => c.checked).map((c) => c.value) };
      for (const n of OPT_NAMES) o[n] = form.elements[n].checked;
      o.site_tier = form.elements["site_tier"].value;
      UI.store.set("opts", JSON.stringify(o));
      sync();
      markPreset(matchPreset()); // a hand edit that no longer equals a preset clears the highlight
    }
    function restore() {
      try {
        const o = JSON.parse(UI.store.get("opts", "null"));
        if (o) {
          for (const n of OPT_NAMES) if (typeof o[n] === "boolean") form.elements[n].checked = o[n];
          if (["quick", "core", "extended", "wide", "all"].includes(o.site_tier)) form.elements["site_tier"].value = o.site_tier;
          if (Array.isArray(o.mods) && o.mods.length) box.querySelectorAll('input[name="mod"]').forEach((c) => { c.checked = o.mods.includes(c.value); });
        }
      } catch (e) { /* ignore a corrupt saved value */ }
    }
    for (const id of ["intensity", "tier", "options", "modules"]) $(id).addEventListener("change", saveOpts);
    restore();
    sync();
  };

  // Turns a raw network or auth failure into a sentence that says what to do.
  UI.friendlyError = function friendlyError(e) {
    const m = String((e && e.message) || e || "");
    if (/failed to fetch|networkerror|load failed|network request failed/i.test(m)) return "Cannot reach the ARGUS server. Check that it is still running on this machine and that your connection is up, then try again.";
    if (/HTTP 40[13]|unauthori[sz]ed|forbidden|csrf|bad host|origin/i.test(m)) return "The server did not accept this session. Reload the page or open the address with the access token again, then retry.";
    if (/HTTP 429|too many/i.test(m)) return "The server is busy with another request. Wait a moment, then retry.";
    if (/HTTP 5\d\d/.test(m)) return "The server hit an error while handling this. Retry once; if it repeats, check the terminal where ARGUS runs. (" + m + ")";
    return m;
  };

  UI.showFormError = function showFormError(msg, retry) {
    const b = $("formError");
    b.hidden = !msg;
    const kids = msg ? [UI.icon("alert"), el("span", { text: msg })] : [];
    if (msg && retry) { const r = UI.btn("Retry", { cls: "xs", icon: "pulse" }); r.addEventListener("click", retry); kids.push(r); }
    b.replaceChildren(...kids);
  };

  UI.bindForm = function bindForm() {
    const submit = async (ev) => {
      ev && ev.preventDefault();
      UI.showFormError("");
      const f = $("form");
      const mods = [...f.querySelectorAll('input[name="mod"]')];
      const chosen = mods.filter((m) => m.checked).map((m) => m.value);
      if (chosen.length === 0) return UI.showFormError("Select at least one collector.");
      if (UI.validateForm && !UI.validateForm()) return UI.showFormError("Check the highlighted fields first: one or more entries do not look right.");
      const v = (n) => f.elements[n].value;
      const body = {
        full_name: v("full_name"), username: v("username"), alias: v("alias"), email: v("email"), phone: v("phone"),
        domain: v("domain"), ip: v("ip"), asn: v("asn"), wallet: v("wallet"), company: v("company"), location: v("location"), notes: v("notes"),
        coords: v("coords"), date_from: v("date_from"), date_to: v("date_to"), files: (UI.uploads || []).map((u) => u.id),
        modules: chosen.length === mods.length ? [] : chosen,
        aggressive: f.elements["aggressive"].checked, verify: f.elements["verify"].checked,
        derive: f.elements["derive"].checked, browser: f.elements["browser"].checked, no_follow_posts: !(f.elements["follow_posts"] ? f.elements["follow_posts"].checked : true), no_pivot: f.elements["no_pivot"].checked, discover: f.elements["discover"].checked,
        site_tier: f.elements["site_tier"].value,
        proxies: f.elements["proxies"].value.split("\n").map((s) => s.trim()).filter(Boolean),
      };
      body.goal = f.elements["goal"].value;
      $("startBtn").disabled = true;
      try {
        // Show what would be collected first; nothing is sent until the operator agrees.
        const allowed = new Set(chosen); // opt-in collectors ticked here stay ticked in the plan drawer
        const ok = await UI.confirmPlan({ ...body, modules: [] }, allowed);
        if (!ok) return;
        if (UI.rememberSearch) UI.rememberSearch();
        body.modules = ok.modules; body.name_modules = ok.nameModules || []; // always explicit: following leads stays inside what was chosen, and opt-in collectors run only when ticked
        const s = await UI.api("/api/scans", { method: "POST", body: JSON.stringify(body) });
        if (UI.notifyMarkRunning) UI.notifyMarkRunning(s.id, true);
        UI.openScan(s.id);
        if (window.innerWidth < 1100) UI.showPanel(false);
      } catch (e) {
        UI.showFormError(UI.friendlyError(e), () => submit());
      } finally {
        $("startBtn").disabled = false;
      }
    };
    $("form").addEventListener("submit", submit);
    $("form").addEventListener("keydown", (e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) submit(e); });
    $("clearBtn").addEventListener("click", () => {
      document.querySelectorAll("#fields input, #fields textarea").forEach((i) => (i.value = ""));
      if (UI.clearUploads) UI.clearUploads();
      document.querySelectorAll("#fields .fgroup .filled").forEach((f) => (f.textContent = ""));
      UI.showFormError("");
      if (UI.resetValidation) UI.resetValidation();
    });
    document.querySelectorAll(".ptab").forEach((b) => b.addEventListener("click", () => UI.panelTab(b.dataset.ptab)));
    $("panelToggle").addEventListener("click", () => UI.showPanel(!UI.panelOpen()));
    $("scrim").addEventListener("click", () => UI.showPanel(false));
  };

  // ---------------------------------------------------------------- case lists
  const caseItem = (label, meta, state, active, onclick) => {
    const ico = state === "running" ? "pulse" : state === "done" ? "check" : state === "saved" ? "folder" : "alert";
    const b = el("button", { type: "button", class: "case-item" + (active ? " active" : ""), "aria-current": active ? "true" : null },
      UI.icon(ico), el("span", { class: "ci-main" }, el("span", { class: "ci-title", text: label }), el("span", { class: "ci-meta", text: meta })));
    b.addEventListener("click", onclick);
    return el("li", {}, b);
  };

  UI.refreshHistory = async function refreshHistory() {
    let list;
    try { list = await UI.api("/api/scans"); UI.setConn(true); } catch { UI.setConn(false); return; }
    const ul = $("history");
    ul.replaceChildren();
    if (list.length === 0) ul.append(el("li", { class: "empty-line", text: "Nothing run in this session yet." }));
    for (const s of list) {
      if (s.case && UI.S && UI.S.id === s.id) UI.store.set("last_case_file", s.case); // reopened on start after a restart
      const label = UI.targetLabel(s.target) || s.id;
      ul.append(caseItem(label, `${s.state} · ${UI.n(s.hits)} findings`, s.state, UI.S && UI.S.id === s.id, () => { UI.openScan(s.id); if (window.innerWidth < 1100) UI.showPanel(false); }));
    }
    const running = list.filter((s) => s.state === "running").length;
    $("cnt-cases").textContent = String(list.length);
    $("cnt-cases").hidden = list.length === 0;
    UI.runningCount = running;
    UI.updatePill();
    if (UI.notifyRuns) UI.notifyRuns(list); // runs that started, ended or were saved feed the notification centre
  };

  UI.refreshSaved = async function refreshSaved() {
    const ul = $("savedList");
    let list;
    try { list = await UI.api("/api/cases"); } catch (e) { ul.replaceChildren(el("li", { class: "empty-line", text: "Could not list saved cases: " + e.message })); return; }
    ul.replaceChildren();
    if (!list.length) ul.append(el("li", { class: "empty-line", text: "Finished investigations are saved here automatically." }));
    for (const c of list.slice(0, 15)) {
      ul.append(caseItem(c.title || "(no identifiers)", `${UI.when(c.at)} · ${UI.n(c.findings)} findings · ${c.identities} people`, "saved", false, async () => {
        try { const r = await UI.api("/api/cases/" + c.id + "/open", { method: "POST" }); UI.openScan(r.id); if (window.innerWidth < 1100) UI.showPanel(false); } catch (e) { UI.toast(e.message); }
      }));
    }
    $("savedMore").hidden = list.length === 0;
  };
})();
