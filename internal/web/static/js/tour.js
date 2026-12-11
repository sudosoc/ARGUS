"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// First-run tour: a few short steps that point at the real parts of the screen
// (the form, search, the result pages, saved cases, settings, help). It runs once,
// after the first-use notice, and can be replayed from the command palette or the
// keyboard-shortcuts help. A step whose part is not on screen right now is skipped.
(function () {
  const { el } = UI;
  const KEY = "tour_v1";

  // Each step: where to point (the first selector that is visible wins) and what to say there.
  const STEPS = [
    { at: ["#fields"], title: "New investigation", text: "Start here. One clue is enough: fill in what you have (a username, an e-mail, a phone number, a domain…), then press Start investigation." },
    { at: ["#panelToggle"], only: () => !visible(document.querySelector("#fields")), title: "New investigation", text: "This button opens the case panel with the New investigation form. One clue is enough to start." },
    { at: ["#paletteBtn"], title: "Search and commands", text: "Search everything in the open case, or run any command, from here. Shortcut: Ctrl+K or /." },
    { at: ["#tabs"], title: "Result pages", text: "Results are grouped into pages, and each page lists its sections beside them. Keys 1 to 6 jump between the pages." },
    { at: ["#subhost", "#workspace"], title: "Results", text: "Click a row, a chip or a picture to see all of its evidence. Right-click a value (or press Shift+F10) for quick actions: copy it, search for it, or start a new investigation from it." },
    { at: ["#casesBtn"], title: "Saved cases", text: "Finished investigations are kept on this machine. Re-open one, search across all of them, or compare two." },
    { at: ["#settingsBtn"], title: "Settings", text: "Language, start-up and date choices, themes and colours for dark and light mode, API keys, the model used for written summaries, and updates." },
    { at: ["#helpBtn"], title: "Help", text: "Every keyboard shortcut is listed here, and you can replay this tour from there or from the command palette." },
  ];

  function visible(n) {
    if (!n || !n.getClientRects().length) return false;
    const r = n.getBoundingClientRect();
    return r.width > 4 && r.height > 4 && getComputedStyle(n).visibility !== "hidden";
  }
  const target = (s) => s.at.map((q) => document.querySelector(q)).find(visible) || null;

  let T = null;
  function end(done) {
    if (!T) return;
    const { layer, opener, off } = T;
    off();
    layer.remove();
    T = null;
    if (done) UI.store.set(KEY, "done");
    if (opener && document.contains(opener)) opener.focus({ preventScroll: true });
  }

  /** Start the tour (from the first step). */
  UI.startTour = function startTour() {
    end(false);
    if (UI.closeOverlay) UI.closeOverlay();
    if (UI.closePopover) UI.closePopover();
    const steps = STEPS.filter((s) => (!s.only || s.only()) && target(s));
    if (!steps.length) return;
    let i = 0;

    const spot = el("div", { class: "tour-spot", "aria-hidden": "true" });
    const title = el("h2", { class: "tour-title", id: "tourTitle" });
    const text = el("p", { class: "tour-text", id: "tourText" });
    const count = el("span", { class: "tour-count num" });
    const skip = UI.btn("Skip the tour", { cls: "sm ghost" });
    const back = UI.btn("Back", { cls: "sm" });
    const next = UI.btn("Next", { cls: "sm primary" });
    const bubble = el("div", { class: "tour-bubble", role: "dialog", "aria-modal": "true", "aria-labelledby": "tourTitle", "aria-describedby": "tourText" },
      count, title, text, el("div", { class: "tour-foot" }, skip, el("span", { class: "grow" }), back, next));
    const layer = el("div", { class: "tour" }, spot, bubble);

    function place() {
      if (!T) return;
      const n = target(steps[i]);
      if (!n) { spot.hidden = true; bubble.style.left = "50%"; bubble.style.top = "50%"; bubble.style.transform = "translate(-50%, -50%)"; return; }
      const vw = document.documentElement.clientWidth, vh = document.documentElement.clientHeight, M = 8, pad = 6;
      const r = n.getBoundingClientRect();
      // the highlighted part, clipped to the window (a tall area such as the results only shows its visible part)
      const box = { l: Math.max(M, r.left - pad), t: Math.max(M, r.top - pad), r: Math.min(vw - M, r.right + pad), b: Math.min(vh - M, r.bottom + pad) };
      spot.hidden = false;
      Object.assign(spot.style, { left: box.l + "px", top: box.t + "px", width: Math.max(0, box.r - box.l) + "px", height: Math.max(0, box.b - box.t) + "px" });
      bubble.style.transform = "";
      const bw = bubble.offsetWidth, bh = bubble.offsetHeight;
      const gap = 12;
      let x, y;
      if (box.b + gap + bh <= vh - M) { y = box.b + gap; x = (box.l + box.r) / 2 - bw / 2; }
      else if (box.t - gap - bh >= M) { y = box.t - gap - bh; x = (box.l + box.r) / 2 - bw / 2; }
      else {
        // no room above or below (a big area): beside it, or over it near the bottom
        y = Math.min(vh - M - bh, Math.max(M, box.t));
        const after = box.r + gap, before = box.l - gap - bw;
        x = after + bw <= vw - M ? after : before >= M ? before : (box.l + box.r) / 2 - bw / 2;
        if (x === (box.l + box.r) / 2 - bw / 2) y = Math.max(M, box.b - bh - gap);
      }
      bubble.style.left = Math.round(Math.max(M, Math.min(vw - M - bw, x))) + "px";
      bubble.style.top = Math.round(Math.max(M, Math.min(vh - M - bh, y))) + "px";
    }
    function go(n) {
      i = Math.max(0, Math.min(steps.length - 1, n));
      const s = steps[i];
      const t = target(s);
      if (t) t.scrollIntoView({ block: "nearest", inline: "nearest" });
      title.textContent = s.title;
      text.textContent = s.text;
      count.textContent = `Step ${i + 1} of ${steps.length}`;
      back.disabled = i === 0;
      const last = i === steps.length - 1;
      next.querySelector("span").textContent = last ? "Done" : "Next";
      place();
      next.focus();
    }
    back.addEventListener("click", () => go(i - 1));
    next.addEventListener("click", () => (i === steps.length - 1 ? end(true) : go(i + 1)));
    skip.addEventListener("click", () => end(true));
    layer.addEventListener("keydown", (e) => {
      e.stopPropagation(); // the app's own shortcuts stay quiet while the tour is open
      if (e.key === "Tab") { UI.trapTab(e, bubble); return; }
      const rtl = document.documentElement.dir === "rtl";
      if (e.key === "Escape") { e.preventDefault(); end(true); }
      else if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
        e.preventDefault();
        const fwd = (e.key === "ArrowRight") !== rtl;
        if (fwd) next.click(); else if (i > 0) go(i - 1);
      }
    });
    let raf = 0;
    const later = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; place(); }); };
    window.addEventListener("resize", later);
    window.addEventListener("scroll", later, true);
    const off = () => { window.removeEventListener("resize", later); window.removeEventListener("scroll", later, true); cancelAnimationFrame(raf); };

    T = { layer, opener: document.activeElement, off };
    document.body.append(layer);
    go(0);
  };

  // Run once on the first visit: after the first-use notice is accepted and the form is built.
  if (UI.store.get(KEY, "") === "done") return;
  let tries = 0;
  const auto = () => {
    if (T || UI.store.get(KEY, "") === "done") return;
    const ready = document.querySelector("#fields > *") || tries > 25;
    if (document.querySelector(".modal-bg") || !ready || document.querySelector(".overlay, .lb")) { if (tries++ < 60) setTimeout(auto, 250); return; }
    UI.startTour();
  };
  if (document.querySelector(".modal-bg")) document.addEventListener("argus:consent", () => setTimeout(auto, 300), { once: true });
  else setTimeout(auto, 700);
})();
