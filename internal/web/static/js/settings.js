"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// API settings: keys for the model providers and for tools that need one. The server keeps keys in an
// encrypted file and never sends one back: this page only ever sees whether a key exists and its last four characters.
(function () {
  const { el } = UI;

  // What a key (or provider) switches on, in plain words. The key is always optional and off until saved and enabled.
  const UNLOCKS = {
    anthropic: "Unlocks model-assisted features, only when one is turned on.", openai: "Unlocks model-assisted features, only when one is turned on.", gemini: "Unlocks model-assisted features, only when one is turned on.",
    local: "Runs model-assisted features on a server on your own machine; nothing leaves it.",
    shodan: "Unlocks open ports and services for the IP address you typed (Exposure).", censys: "Unlocks hosts and certificates seen for the IP address you typed (Exposure).",
    securitytrails: "Unlocks DNS history and sub-domains for the domain you typed.", virustotal: "Unlocks the reputation of the domain or IP you typed.",
    hunter: "Unlocks e-mail addresses published for the domain you typed.", hibp: "Unlocks which known breaches list the e-mail address you typed.",
    greynoise: "Unlocks whether the IP you typed is internet background noise or a targeted scanner.", companieshouse: "Unlocks UK company records and officers for the name you typed.",
    opencorporates: "Unlocks company registrations for the name you typed.", google: "Unlocks Google-backed look-ups used by The 3rd Eye.",
  };
  const dirty = new Set();
  const settingsOpen = () => !!document.querySelector("#drawerBody [data-settings]");
  const confirmLeave = () => !dirty.size || window.confirm("You have unsaved changes in Settings. Leave without saving?");
  window.addEventListener("beforeunload", (e) => { if (dirty.size && settingsOpen()) { e.preventDefault(); e.returnValue = ""; } });
  document.addEventListener("DOMContentLoaded", () => {
    const x = document.getElementById("drawerClose");
    if (x) x.addEventListener("click", (e) => { if (settingsOpen() && !confirmLeave()) e.stopImmediatePropagation(); else if (settingsOpen()) dirty.clear(); }, true);
  });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && settingsOpen() && dirty.size) { if (!confirmLeave()) e.stopImmediatePropagation(); else dirty.clear(); } }, true);

  const LLM_LABELS = { anthropic: "Claude (Anthropic)", openai: "OpenAI", gemini: "Google Gemini", local: "Local model" };

  UI.showSettings = async function showSettings() {
    if (settingsOpen() && !confirmLeave()) return;
    dirty.clear();
    const body = UI.openDrawer("Settings", "language, keys for model providers and for tools that need one");
    let data;
    try { data = await UI.api("/api/settings"); } catch (e) { body.replaceChildren(UI.emptyState("alert", "Could not load the settings", e.message)); return; }
    draw(body, data);
  };

  function draw(body, data) {
    const rerender = (d) => draw(body, d);
    body.replaceChildren(el("p", { class: "hint", text: "Keys are stored in an encrypted file in your config directory and are never shown again after saving; environment variables are read too. A tool that needs a key is skipped when its provider is off or has no key." }));

    // ---- preferences: language (reloads the page), theme and density (applied at once; kept in this browser)
    const root = document.documentElement;
    const langSel = el("select", { id: "pf_lang", "aria-label": "Interface language", translate: "no" },
      el("option", { value: "en", text: "English", selected: UI.lang === "en" ? "" : null }), el("option", { value: "ar", text: "العربية", selected: UI.lang === "ar" ? "" : null }));
    langSel.addEventListener("change", () => UI.setLang(langSel.value));
    const themeSel = el("select", { id: "pf_theme", "aria-label": "Theme" },
      el("option", { value: "dark", text: "Dark", selected: root.getAttribute("data-theme") === "dark" ? "" : null }), el("option", { value: "light", text: "Light", selected: root.getAttribute("data-theme") === "light" ? "" : null }));
    themeSel.addEventListener("change", () => { if (root.getAttribute("data-theme") !== themeSel.value) UI.toggleTheme(); });
    const denSel = el("select", { id: "pf_density", "aria-label": "Density" },
      el("option", { value: "compact", text: "Compact", selected: root.getAttribute("data-density") === "compact" ? "" : null }), el("option", { value: "comfortable", text: "Comfortable", selected: root.getAttribute("data-density") === "comfortable" ? "" : null }));
    denSel.addEventListener("change", () => { if (root.getAttribute("data-density") !== denSel.value) UI.toggleDensity(); });
    const pf = (id, label, sel) => el("div", { class: "pf-item" }, el("label", { for: id, text: label }), sel);
    body.append(el("section", { class: "panel", "data-settings": "1" }, el("h3", { class: "ph" }, UI.icon("sliders"), "Preferences"),
      el("div", { class: "sel-row pf-row" }, pf("pf_lang", "Language", langSel), pf("pf_theme", "Theme", themeSel), pf("pf_density", "Density", denSel)),
      el("p", { class: "hint", text: "Theme and density apply at once. Changing the language reloads the page; Arabic switches the layout to right-to-left. Reports and exported files stay in English. These choices are stored in this browser only." })));

    // ---- model selector
    const llm = data.providers.filter((p) => p.kind === "llm");
    const prov = el("select", { "aria-label": "Model provider" }, ...llm.map((p) => el("option", { value: p.id, text: LLM_LABELS[p.id] || p.label, selected: p.id === (data.llm.provider || "anthropic") ? "" : null })));
    const model = el("input", { type: "text", class: "input", placeholder: "exact model name", value: data.llm.model || "", "aria-label": "Exact model name", autocomplete: "off", spellcheck: "false" });
    const defaultFor = () => (llm.find((p) => p.id === prov.value) || {}).default_model || "";
    prov.addEventListener("change", () => { model.placeholder = defaultFor() || "exact model name"; });
    model.placeholder = defaultFor() || "exact model name";
    const saveSel = UI.btn("Use this model", { cls: "sm", icon: "check" });
    saveSel.addEventListener("click", async () => {
      try { rerender(await UI.api("/api/settings/llm", { method: "PUT", body: JSON.stringify({ provider: prov.value, model: model.value.trim() || defaultFor() }) })); UI.toast("Model saved"); } catch (e) { UI.toast(e.message); }
    });
    body.append(el("section", { class: "panel" }, el("h3", { class: "ph" }, UI.icon("tool"), "Model"),
      el("div", { class: "sel-row" }, prov, model, saveSel),
      el("p", { class: "hint", text: "Pick the provider, then type the exact model name (for example the one shown in the provider's console). ARGUS stores your choice and tests it below; it sends nothing to a model unless a feature that uses one is turned on." })));

    for (const p of data.providers) body.append(card(p, rerender));
  }

  function card(p, rerender) {
    const key = el("input", { type: "password", class: "input", placeholder: p.has_key ? p.key_hint + (p.key_source === "env" ? "  (from environment)" : "  (saved)") : p.needs_key ? "paste the API key" : "no key needed", autocomplete: "new-password", spellcheck: "false", "aria-label": p.label + " API key", disabled: p.needs_key ? null : "" });
    const eye = UI.btn("Show", { cls: "sm", icon: "eye", title: "Show or hide the key you are typing" });
    eye.setAttribute("aria-pressed", "false");
    if (!p.needs_key) eye.hidden = true;
    eye.addEventListener("click", () => {
      const show = key.type === "password";
      key.type = show ? "text" : "password";
      eye.lastChild.textContent = show ? "Hide" : "Show";
      eye.setAttribute("aria-pressed", String(show));
    });
    const on = el("input", { type: "checkbox", checked: p.enabled ? "" : null, id: "en_" + p.id });
    const model = p.kind === "llm" ? el("input", { type: "text", class: "input", value: p.model || "", placeholder: p.default_model || "model name", "aria-label": p.label + " model" }) : null;
    const base = p.id === "local" ? el("input", { type: "text", class: "input", value: p.base_url || "", placeholder: p.default_base, "aria-label": "Local server address" }) : null;
    const status = el("span", { class: "hint", role: "status" });
    const dirtyTag = el("span", { class: "tag warn-tag", hidden: "", text: "Unsaved changes" });
    let section = null;
    const markDirty = () => {
      const d = key.value.trim() !== "" || on.checked !== !!p.enabled || (model && model.value.trim() !== (p.model || "")) || (base && base.value.trim() !== (p.base_url || ""));
      d ? dirty.add(p.id) : dirty.delete(p.id);
      dirtyTag.hidden = !d;
    };
    for (const i of [key, on, model, base]) if (i) { i.addEventListener("input", markDirty); i.addEventListener("change", markDirty); }
    const after = (d) => { dirty.delete(p.id); const np = d.providers.find((x) => x.id === p.id); if (!np || !section) return rerender(d); const ns = card(np, rerender); section.replaceWith(ns); };

    const payload = (withKey) => {
      const o = { enabled: on.checked };
      if (withKey && key.value.trim()) o.key = key.value.trim();
      if (model) o.model = model.value.trim();
      if (base) o.base_url = base.value.trim();
      return o;
    };
    const save = UI.btn("Save", { cls: "sm", icon: "check" });
    save.addEventListener("click", async () => {
      try { after(await UI.api("/api/settings/" + p.id, { method: "PUT", body: JSON.stringify(payload(true)) })); UI.toast(p.label + " saved"); } catch (e) { status.className = "hint bad"; status.textContent = "Not saved: " + e.message; }
    });
    const test = UI.btn("Test connection", { cls: "sm", icon: "pulse" });
    const result = (ok, msg) => { status.className = ok ? "hint ok" : "hint bad"; status.replaceChildren(UI.icon(ok ? "check" : "alert"), el("span", { text: msg })); };
    test.addEventListener("click", async () => {
      if (p.needs_key && !p.has_key && !key.value.trim()) { result(false, "Paste a key first: there is none saved to test."); key.focus(); return; }
      test.disabled = true; status.className = "hint"; status.replaceChildren(el("span", { text: "Testing…" }));
      try {
        const r = await UI.api("/api/settings/" + p.id + "/test", { method: "POST", body: JSON.stringify(payload(true)) });
        result(!!r.ok, (key.value.trim() ? "With the key you typed: " : "With the saved key: ") + r.message);
      } catch (e) { result(false, "Could not run the test: " + e.message); }
      test.disabled = false;
    });
    const clear = p.has_key && p.key_source === "stored" ? UI.btn("Remove key", { cls: "sm", icon: "trash" }) : null;
    if (clear) clear.addEventListener("click", async () => { if (!window.confirm("Remove the saved " + p.label + " key?")) return; try { after(await UI.api("/api/settings/" + p.id, { method: "PUT", body: JSON.stringify({ key: "", enabled: false }) })); UI.toast("Key removed"); } catch (e) { result(false, e.message); } });

    section = el("section", { class: "panel" },
      el("h3", { class: "ph" }, UI.icon("key"), p.label, p.has_key ? el("span", { class: "tag" }, UI.icon("check"), "key set") : el("span", { class: "tag" }, "no key"), p.kind === "tool" ? el("span", { class: "tag" }, "for tools") : null, dirtyTag),
      UNLOCKS[p.id] ? el("p", { class: "hint unlocks" }, el("b", { text: "What it unlocks: " }), UNLOCKS[p.id]) : null,
      el("div", { class: "sel-row" }, key, eye, el("label", { class: "check sm", for: "en_" + p.id }, on, el("span", { text: "Enabled" }))),
      model || base ? el("div", { class: "sel-row" }, base, model) : null,
      el("div", { class: "rep-actions" }, save, test, clear, status),
      p.help ? el("p", { class: "hint", text: p.help + (p.env_var ? " · environment variable: " + p.env_var : "") }) : null);
    return section;
  }

  document.addEventListener("DOMContentLoaded", () => { const b = document.getElementById("settingsBtn"); if (b) b.addEventListener("click", () => UI.showSettings()); });
})();
