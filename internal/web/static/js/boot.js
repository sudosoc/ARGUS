"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Start-up: load server info, build the form, restore the last case.
(async function boot() {
  const { $ } = UI;
  // On narrow screens the case panel is an overlay: start closed unless the analyst opened it.
  if (window.innerWidth < 1100) UI.showPanel(false);
  UI.panelTab("new");
  try {
    const info = await UI.api("/api/info");
    UI.info = info;
    $("ver").textContent = "v" + info.version;
    $("siteCount").textContent = UI.n(info.social_sites) + " social sites · " + info.modules.length + " collectors";
    UI.buildForm(info);
    UI.setConn(true);
  } catch (e) {
    UI.setConn(false);
    UI.showFormError("Could not reach the server: " + e.message);
  }
  UI.bindForm();
  UI.refreshHistory();
  setInterval(UI.refreshHistory, 4000);
  const tab = UI.session.get("tab");
  if (tab && UI.TABS.some((t) => t.id === tab)) UI.tab = tab;
  // What opens on start (Settings > General): the case open last time, the new-investigation form, or the saved cases.
  const start = UI.prefs ? UI.prefs.get("start") : "last";
  const settingsLink = /^#settings(\/|$)/.test(location.hash || "");
  const last = UI.session.get("last") || (start === "last" && !settingsLink ? UI.store.get("last_case", "") : "");
  let opened = false;
  if (last) {
    try { await UI.api("/api/scans/" + last); UI.openScan(last); opened = true; } catch (e) { /* the server was restarted: that scan no longer exists */ }
  }
  // After a restart the scan is gone, but a finished one was saved as a case: open that instead.
  const file = !opened && start === "last" && !settingsLink && !UI.session.get("started") ? UI.store.get("last_case_file", "") : "";
  if (file && /^[0-9_a-f]+$/.test(file)) {
    try { const r = await UI.api("/api/cases/" + file + "/open", { method: "POST" }); UI.openScan(r.id); opened = true; } catch (e) { /* the case was deleted */ }
  }
  if (!opened && !settingsLink && !UI.session.get("started")) {
    if (start === "new") { UI.showPanel(true); UI.panelTab("new"); const f = $("f_full_name"); if (f) f.focus(); }
    else if (start === "cases" && UI.showCases) UI.showCases();
  }
  UI.session.set("started", "1"); // a reload of this tab keeps where the person was instead of starting over
})();
