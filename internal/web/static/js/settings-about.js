"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Settings > About and updates: the version and build of this copy, and updating it from the page.
// "Check for updates" asks the server to run `update.sh --check` (a git fetch in the source checkout);
// "Update now" runs `update.sh --fast` on the server, the same path as `argus -update` without OS packages,
// and its output is followed live (/api/update/events). The server refuses while an investigation runs,
// and investigations cannot start while it updates. When a new build was installed the server restarts into it by
// itself (same address and access token) and this page reloads when the server answers again; where it cannot
// (ARGUS_NO_AUTO_RESTART=1, a build without a version stamp) the page shows the commands that start the new version. A copy installed for the whole system needs administrator rights:
// when sudo asks for a password, a password field appears, but only on the computer that runs ARGUS (the
// server says so in password_here). The field is emptied as soon as its value is sent; the server checks
// the password with sudo before anything runs and never stores or shows it.
(function () {
  const { el } = UI;
  const T = (s) => (UI.tr ? UI.tr(s) : s);
  let es = null; // the open event stream of a running update
  let bootedAt = ""; // when the server this page talks to started: a new value means it was restarted

  UI.settingsSection({ id: "about", label: "About and updates", icon: "help", order: 80, keywords: "version build commit update upgrade check git new release about sudo password administrator root",
    build(host) {
      const info = el("div", { class: "set-block ab-info", "data-search": "version build commit go operating system address" }, el("p", { class: "hint", text: "Loading…" }));
      const upd = el("div", { class: "set-block ab-upd", "data-search": "check for updates update now new commits restart" });
      host.append(info, upd);
      UI.api("/api/about").then((a) => { bootedAt = a.started || bootedAt; drawInfo(info, a); drawUpdate(upd, a); })
        .catch((e) => info.replaceChildren(el("p", { class: "hint bad", text: "Could not ask the server: " + e.message })));
    } });

  function drawInfo(box, a) {
    const rows = [
      ["Version", a.version], ["Commit", a.commit || T("not recorded (built without version stamp)")], ["Built", a.build_date || "—"],
      ["Go", a.go], ["System", a.os + " / " + a.arch], ["Server address", a.addr],
    ];
    const text = (a.name || "SUDOSOC ARGUS") + " " + a.version + (a.commit ? " (" + a.commit + (a.build_date ? ", built " + a.build_date : "") + ")" : "") + " · " + a.go + " · " + a.os + "/" + a.arch;
    box.replaceChildren(
      el("h3", { class: "set-h3" }, el("img", { class: "ab-emblem", src: "/img/argus-emblem.webp", alt: "" }), el("span", { translate: "no", text: a.name || "SUDOSOC ARGUS" })),
      el("dl", { class: "kv ab-kv" }, ...rows.flatMap(([k, v]) => [el("dt", { text: k }), el("dd", { translate: "no", text: String(v) })])),
      el("div", { class: "rep-actions" }, UI.btn("Copy version details", { cls: "sm", icon: "copy", on: () => UI.copy(text, "version details") })));
  }

  function drawUpdate(box, a) {
    const st = a.update || {};
    const result = el("div", { class: "ab-result", role: "status" });
    const log = el("pre", { class: "raw ab-log", role: "log", "aria-live": "off", "aria-label": "Update output", tabindex: "0", hidden: "" });
    const progress = el("p", { class: "hint ab-progress", role: "status", hidden: "" });
    const check = UI.btn("Check for updates", { cls: "sm", icon: "search" });
    const go = UI.btn("Update now", { cls: "sm primary", icon: "download" });
    check.disabled = !st.can_check;
    go.disabled = !st.can_update;

    const cmdLine = (c) => el("p", { class: "hint" }, el("span", { text: "In a terminal:" }), " ", el("code", { translate: "no", text: c }), UI.copyBtn(c, "command"));
    const why = st.reason ? el("div", { class: "callout" }, UI.icon("alert"), el("div", {},
      el("span", { text: st.reason }),
      st.can_update ? null : cmdLine(st.command || "argus -update"),
      st.retry_after ? el("p", { class: "hint", text: T("You can try the password again in {} min.").replace("{}", Math.max(1, Math.ceil(st.retry_after / 60))) }) : null)) : null;
    const note = st.note && !st.reason ? el("p", { class: "hint ab-note" }, UI.icon(st.needs_password ? "key" : "check"), el("span", { text: st.note })) : null;

    // the computer's own password for sudo: only when the server needs it and the page runs on that computer
    let pass = null, passWrap = null, passMsg = null;
    if (st.needs_password && st.password_here && st.can_update) {
      pass = el("input", { type: "password", class: "input ab-pass", id: "abSudoPass", name: "password", autocomplete: "current-password", spellcheck: "false", autocapitalize: "off", maxlength: "1024", "aria-describedby": "abSudoHint" });
      passMsg = el("p", { class: "hint bad ab-passmsg", role: "alert", hidden: "" });
      passWrap = el("div", { class: "field ab-passfield" },
        el("label", { for: "abSudoPass" }, UI.icon("key"), el("span", { text: "Password of your account on this computer (for sudo)" })),
        pass,
        el("p", { class: "hint", id: "abSudoHint", text: "The password of the account that runs ARGUS here. It is checked with sudo first, used for this update only and never stored, logged or shown. A wrong password starts nothing; after 3 wrong passwords in 10 minutes the page stops asking for a while." }),
        passMsg);
      pass.addEventListener("input", () => { passMsg.hidden = true; });
      pass.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); go.click(); } });
    }

    box.replaceChildren(
      el("h3", { class: "set-h3", text: "Updates" }),
      el("p", { class: "hint", text: "ARGUS updates itself from the git checkout it was installed from, the same way as argus -update in a terminal. Checking only downloads the list of new commits; nothing is installed until you choose Update now." }),
      st.source ? el("p", { class: "hint" }, el("span", { text: "Source checkout:" }), " ", el("code", { translate: "no", text: st.source }), st.mode ? el("span", { text: " · " + T(st.mode === "system" ? "installed for the whole system" : "installed for this user") }) : null) : null,
      why, note, passWrap,
      el("div", { class: "rep-actions" }, check, go),
      result, progress, log);

    /** Why a refused password was refused, with what is left of the tries. */
    const refused = (e) => {
      const d = e.data || {};
      let text = T(e.message);
      if (d.tries_left === 1) text += " " + T("1 try left in the next 10 minutes.");
      else if (d.tries_left > 1) text += " " + T("{} tries left in the next 10 minutes.").replace("{}", d.tries_left);
      else if (d.tries_left === 0) text += " " + T("No more tries for now: try again in {} min, or run argus -update in a terminal.").replace("{}", Math.max(1, Math.ceil((d.retry_after || 600) / 60)));
      return text;
    };

    check.addEventListener("click", async () => {
      check.disabled = true;
      result.replaceChildren(el("p", { class: "hint", text: "Checking… (this asks the git server for new commits)" }));
      try {
        const r = await UI.api("/api/update/check", { method: "POST" });
        if (r.up_to_date) {
          result.replaceChildren(el("div", { class: "callout ok-box" }, UI.icon("check"), el("span", { text: T("Up to date") + (r.current ? " (" + r.current + ")" : "") })));
        } else {
          const n = r.behind;
          // one notification per newest commit: checking again does not list the same update twice
          const head = (r.commits && r.commits[0] && r.commits[0].hash) || String(n);
          if (UI.notify) UI.notify({ kind: "updates", key: "update:available:" + head, ifNew: true, read: true, title: n === 1 ? "An update is available: 1 new commit" : "An update is available: " + n + " new commits",
            body: (r.commits || []).slice(0, 3).map((c) => c.title).join(" · "), action: { go: "settings", sec: "about" } });
          result.replaceChildren(el("div", { class: "callout warn" }, UI.icon("download"), el("div", {},
            el("b", { text: n === 1 ? T("1 new commit") : T("{} new commits").replace("{}", n) }),
            r.current ? el("span", { class: "hint", text: " · " + T("installed:") + " " + r.current }) : null,
            el("ul", { class: "ab-commits" }, ...(r.commits || []).map((c) => el("li", {}, el("code", { translate: "no", text: c.hash }), " ", el("span", { translate: "no", text: c.title })))),
            n > (r.commits || []).length ? el("p", { class: "hint", text: "Only the latest 20 are listed." }) : null)));
        }
      } catch (e) {
        result.replaceChildren(el("p", { class: "hint bad", text: T("The check failed:") + " " + T(e.message) }));
        if (UI.notify) UI.notify({ kind: "updates", severity: "warn", quiet: true, read: true, title: "The update check failed", body: e.message, action: { go: "settings", sec: "about" } });
      }
      check.disabled = !st.can_check;
    });

    go.addEventListener("click", async () => {
      if (pass && !pass.value) {
        passMsg.textContent = T("Type the password first: sudo needs it to install the update for the whole system.");
        passMsg.hidden = false;
        pass.focus();
        return;
      }
      go.disabled = true; check.disabled = true;
      const opts = { method: "POST" };
      if (pass) {
        // the value leaves the field at once: nothing keeps it on the page after this request
        opts.body = JSON.stringify({ password: pass.value });
        pass.value = "";
        pass.disabled = true;
        result.replaceChildren(el("p", { class: "hint", text: "Checking the password with sudo…" }));
      }
      try {
        await UI.api("/api/update", opts);
      } catch (e) {
        opts.body = null;
        const text = pass && e.data && "tries_left" in e.data ? refused(e) : T("The update did not start:") + " " + T(e.message);
        if (pass) { passMsg.textContent = text; passMsg.hidden = false; result.replaceChildren(); } else result.replaceChildren(el("p", { class: "hint bad", text }));
        const locked = pass && e.data && e.data.tries_left === 0;
        go.disabled = !st.can_update || locked; check.disabled = !st.can_check;
        if (pass) { pass.disabled = !!locked; if (!locked) pass.focus(); }
        return;
      }
      opts.body = null;
      if (passWrap) passWrap.hidden = true;
      follow();
    });

    function follow(replay) {
      if (es) es.close();
      log.hidden = false; progress.hidden = false;
      log.replaceChildren();
      result.replaceChildren();
      go.disabled = true; check.disabled = true;
      const started = Date.now();
      let n = 0;
      const tick = () => { progress.textContent = T("Updating…") + " " + Math.round((Date.now() - started) / 1000) + " s · " + T("{} lines of output").replace("{}", n); };
      tick();
      const timer = setInterval(tick, 1000);
      es = new EventSource("/api/update/events");
      es.addEventListener("line", (e) => {
        let line = "";
        try { line = JSON.parse(e.data); } catch (x) { return; }
        n++;
        const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 40;
        log.append(document.createTextNode(line + "\n"));
        while (log.childNodes.length > 4000) log.firstChild.remove();
        if (atEnd) log.scrollTop = log.scrollHeight;
      });
      es.addEventListener("done", (e) => {
        es.close(); es = null; clearInterval(timer);
        let d = {};
        try { d = JSON.parse(e.data); } catch (x) { /* keep {} */ }
        progress.hidden = true;
        finished(d, replay);
      });
      es.onerror = () => {
        // The browser reconnects by itself and resumes after the last line; when the server is gone it stops.
        // A server that went away mid-update has usually restarted into the new version: wait for it and reload.
        if (es && es.readyState === EventSource.CLOSED) { clearInterval(timer); es = null; awaitRestart(); }
      };
    }

    /** The end of an update; replay: the last update's output shown again on request (already reported, nothing new). */
    function finished(d, replay) {
      check.disabled = !st.can_check;
      // the notification centre lists the end of the update (its pop-up replaces the toast this page showed before)
      const note = (o) => {
        if (UI.notify) UI.notify(Object.assign({ kind: "updates", key: "update:end:" + (d.finished || d.started || Date.now()), ifNew: true, quiet: !!replay, action: { go: "settings", sec: "about" } }, o));
        else if (!replay && d.ok) UI.toast(T("ARGUS was updated. Restart it to use the new version."));
      };
      if (d.ok && d.restart === "starting") {
        note({ severity: "ok", title: "ARGUS was updated and is restarting into the new version." });
        go.disabled = true; check.disabled = true;
        awaitRestart();
      } else if (d.ok) {
        note({ severity: "ok", title: "ARGUS was updated. Restart it to use the new version.", body: "This page still runs the old version until the ARGUS server is started again." });
        const cmds = (st.restart || ["argus-ui"]).map((c) => el("li", {}, el("code", { translate: "no", text: c }), UI.copyBtn(c, "command")));
        result.replaceChildren(el("div", { class: "callout ok-box" }, UI.icon("check"), el("div", {},
          el("b", { text: "Updated." }), " ",
          el("span", { text: "This page still runs the old version. Stop the ARGUS server (Ctrl+C in its terminal, or close the argus-ui window) and start it again with one of these:" }),
          el("ul", { class: "ab-cmds" }, ...cmds))));
        go.disabled = true;
      } else {
        result.replaceChildren(el("div", { class: "callout warn" }, UI.icon("alert"), el("div", {},
          el("b", { text: T("The update failed") + (d.code != null && d.code !== 0 ? " (" + T("exit code") + " " + d.code + ")" : "") + "." }), " ",
          el("span", { text: d.failure ? T(d.failure) : T("update.sh restores the previous version when a build fails; the installed program is unchanged. The output above says what went wrong.") }))));
        note({ severity: "error", title: "The update failed", body: d.failure || "The installed program is unchanged. Settings > About shows what went wrong." });
        go.disabled = !st.can_update;
      }
    }

    /** Waits for the server to answer again after it restarted into the new version, then reloads the page. */
    function awaitRestart() {
      progress.hidden = false;
      const since = Date.now();
      const show = () => { progress.textContent = T("Restarting ARGUS into the new version…") + " " + Math.round((Date.now() - since) / 1000) + " s"; };
      show();
      const poll = setInterval(async () => {
        show();
        let a = null;
        try { a = await UI.api("/api/about"); } catch (e) { a = null; } // down while it restarts
        if (a && a.started && a.started !== bootedAt) { clearInterval(poll); progress.textContent = T("ARGUS is back. Reloading…"); setTimeout(() => location.reload(), 400); return; }
        const r = a && a.update && a.update.last && a.update.last.restart;
        if (r && r !== "starting") {
          clearInterval(poll); progress.hidden = true;
          const cmds = (st.restart || ["argus-ui"]).map((c) => el("li", {}, el("code", { translate: "no", text: c }), UI.copyBtn(c, "command")));
          result.replaceChildren(el("div", { class: "callout warn" }, UI.icon("alert"), el("div", {},
            el("b", { text: "Updated, but ARGUS could not restart by itself." }), " ", el("span", { text: T(r) }),
            el("ul", { class: "ab-cmds" }, ...cmds))));
          return;
        }
        if (Date.now() - since > 120000) {
          clearInterval(poll);
          progress.textContent = T("ARGUS did not come back within 2 minutes. Start it again (argus-ui) and reload this page.");
        }
      }, 1500);
    }

    // An update already running (started from another tab) is followed at once; the last one is shown on request.
    if (st.running) follow();
    else if (st.last && st.last.finished) {
      const show = UI.btn("Show the last update's output", { cls: "xs ghost", icon: "list" });
      show.addEventListener("click", () => { show.remove(); follow(true); });
      box.querySelector(".rep-actions").append(show);
    }
  }

  // Leaving the page closes the stream (the update itself goes on on the server).
  document.addEventListener("argus:settings-closed", () => { if (es) { es.close(); es = null; } });
})();
