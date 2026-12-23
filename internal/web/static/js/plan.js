"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// "What will be collected": shown before every investigation. It proposes the smallest set of
// collectors that answers the chosen question, says which of the entered details each would read and
// where they would be sent, and lets the operator tick or untick collectors before anything runs.
(function () {
  const { el } = UI;

  const KIND = { name: "name", username: "username", email: "e-mail", phone: "phone", domain: "domain", ip: "IP", company: "company", wallet: "wallet", asn: "ASN",
    location: "location", files: "files", notes: "pasted text", coords: "coordinates", period: "period" };
  const WEIGHT = { light: "few requests", medium: "some requests", heavy: "many requests" };

  // Resolves with { modules, goal } when the operator confirms, or null when they cancel.
  UI.confirmPlan = function confirmPlan(body, allowed) {
    return new Promise(async (resolve) => {
      let done = false;
      const finish = (v) => { if (done) return; done = true; resolve(v); };
      // closing the drawer with X or Esc is a cancel: the Start button must not stay waiting
      const onClosed = () => finish(null);
      document.addEventListener("argus:drawer-closed", onClosed, { once: true });
      const drawer = UI.openDrawer("What will be collected", "the smallest set that answers the question, before anything is sent");
      drawer.append(el("div", { class: "skel skel-line" }), el("div", { class: "skel skel-line" }));
      let plan;
      try { plan = await UI.api("/api/plan", { method: "POST", body: JSON.stringify(body) }); } catch (e) {
        // a 400 means the details themselves are refused: sending them again cannot help, so no Retry, and the title says what to do
        const refused = e && e.status === 400;
        const retry = UI.btn("Retry", { cls: "sm", icon: "pulse" });
        retry.addEventListener("click", () => { UI.closeDrawer(); finish(null); setTimeout(() => document.getElementById("startBtn").click(), 80); });
        drawer.replaceChildren(...[UI.emptyState("alert", refused ? "Check the details" : "Could not prepare the plan", UI.friendlyError(e)), refused ? null : el("div", { class: "detail-actions" }, retry)].filter(Boolean));
        return finish(null);
      }
      const picked = new Set(plan.collectors.filter((c) => c.selected && (!allowed || allowed.has(c.name))).map((c) => c.name));
      const boxes = new Map();
      const total = el("b", { class: "num" });
      const startBtn = el("button", { type: "button", class: "btn primary" });
      const refresh = () => {
        const n = [...boxes.values()].filter((b) => b.checked).length;
        startBtn.textContent = n ? "Start with " + n + (n === 1 ? " collector" : " collectors") : "Nothing selected";
        startBtn.disabled = !n;
        let req = 0;
        for (const c of plan.collectors) if (boxes.get(c.name) && boxes.get(c.name).checked) req += c.requests || ({ light: 6, medium: 25, heavy: 60 }[c.weight] || 10);
        total.textContent = "about " + UI.n(req) + " requests";
      };
      const rows = []; // { c, node } for the search box
      const why = (c) => {
        if (c.optional) return "Why: only runs if you tick it. It copies what the typed username publicly shows.";
        if (!need.includes(c)) return "Why not by default: it does not help answer this question.";
        return c.uses.length ? "Why: you entered " + c.uses.map((u) => KIND[u] || u).join(", ") + ", which this collector reads." : "Why: it reads nothing you typed, only public data about the question.";
      };
      const row = (c) => {
        const cb = el("input", { type: "checkbox", id: "pl_" + c.name });
        cb.checked = picked.has(c.name) || !!(c.optional && allowed && allowed.has(c.name)); // an opt-in ticked in the form stays ticked
        cb.addEventListener("change", refresh);
        boxes.set(c.name, cb);
        const uses = c.uses.length ? c.uses.map((u) => KIND[u] || u).join(", ") : "nothing you entered";
        const node = el("label", { class: "plan-row", for: "pl_" + c.name },
          cb,
          el("span", { class: "plan-main" },
            el("b", { text: c.name }), el("span", { class: "plan-q", text: c.question }),
            el("span", { class: "plan-meta" },
              el("span", { class: "tag" }, "reads: " + uses),
              el("span", { class: "tag" }, c.sends_to ? "sends to: " + c.sends_to : "stays on this machine"),
              el("span", { class: "tag w-" + c.weight }, WEIGHT[c.weight] || c.weight + (c.requests ? " · " + UI.n(c.requests) : ""))),
            el("span", { class: "plan-why", text: why(c) })));
        rows.push({ c, node });
        return node;
      };
      // "All / None" for one group of collectors
      const bulk = (list) => {
        const set = (on) => { list.forEach((c) => { const b = boxes.get(c.name); if (b) b.checked = on; }); refresh(); };
        const a = el("button", { type: "button", class: "btn xs", text: "All" }), n = el("button", { type: "button", class: "btn xs", text: "None" });
        a.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); set(true); });
        n.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); set(false); });
        return el("span", { class: "plan-bulk" }, a, n);
      };
      const find = el("input", { type: "search", class: "input", "aria-label": "Search collectors", placeholder: "Search collectors by name, question or input…" });
      const noHit = el("p", { class: "hint", hidden: "", text: "No collector matches this search." });
      find.addEventListener("input", () => {
        const q = find.value.trim().toLowerCase();
        let n = 0;
        for (const r of rows) {
          const hit = !q || (r.c.name + " " + r.c.question + " " + r.c.uses.join(" ") + " " + (r.c.sends_to || "")).toLowerCase().includes(q);
          r.node.hidden = !hit;
          if (hit) { n++; if (q) { const d = r.node.closest("details"); if (d) d.open = true; } }
        }
        noHit.hidden = n > 0;
      });
      const goalSel = el("select", { id: "planGoal", "aria-label": "Question" }, ...plan.goals.map((g) => el("option", { value: g.id, text: g.label, selected: g.id === plan.goal ? "" : null })));
      goalSel.addEventListener("change", () => {
        // choosing another question re-plans from the form
        const f = document.getElementById("goalSel");
        if (f) { f.value = goalSel.value; f.dispatchEvent(new Event("change", { bubbles: true })); }
        finish(null);
        UI.closeDrawer();
        setTimeout(() => document.getElementById("startBtn").click(), 120);
      });
      const goalNow = plan.goals.find((g) => g.id === plan.goal) || plan.goals[0];
      const need = plan.collectors.filter((c) => c.selected && (!allowed || allowed.has(c.name)));
      const optional = plan.collectors.filter((c) => c.optional);
      const spare = plan.collectors.filter((c) => !need.includes(c) && !c.optional);
      const sup = plan.supplied.map((k) => KIND[k] || k).join(", ");

      // Collectors that may search a name the run finds. Nothing runs unless a name is found; sanctions is never pre-ticked.
      const nameBoxes = new Map();
      const nameGroup = (plan.name_pivot || []).length ? el("details", { class: "plan-spare" },
        el("summary", { text: "If a name is found (" + plan.name_pivot.length + ")" }),
        el("p", { class: "hint", text: "These collectors send a name the run discovers to public sources. They run only if you tick them here and a likely name is found." }),
        el("div", { class: "plan-list" }, ...plan.name_pivot.map((c) => {
          const b = el("input", { type: "checkbox" });
          b.checked = !!c.selected;
          nameBoxes.set(c.name, b);
          return el("label", { class: "plan-row" }, b, el("span", { text: c.name }));
        }))) : null;

      const startRow = el("div", { class: "plan-foot" },
        el("span", { class: "plan-total" }, "Estimated: ", total),
        el("span", { class: "grow" }),
        el("button", { type: "button", class: "btn", text: "Cancel" }),
        startBtn);
      startRow.querySelector("button.btn:not(.primary)").addEventListener("click", () => { UI.closeDrawer(); finish(null); });
      startBtn.addEventListener("click", () => {
        const names = [...boxes.entries()].filter(([, b]) => b.checked).map(([n]) => n);
        UI.closeDrawer();
        const nameModules = [...nameBoxes.entries()].filter(([, b]) => b.checked).map(([n]) => n);
        finish({ modules: names, goal: plan.goal, all: names.length === plan.collectors.length, nameModules });
      });

      drawer.replaceChildren(...[
        el("div", { class: "plan-q0" }, el("label", { for: "planGoal", class: "muted", text: "Question" }), goalSel, el("p", { class: "hint", text: goalNow.question })),
        el("p", { class: "hint", text: "Using what you entered (" + (sup || "nothing") + "). Collectors that need something you did not enter are not listed." }),
        body.aggressive ? el("div", { class: "callout warn" }, UI.icon("alert"), el("span", { text: "Aggressive mode is on (it is set under Advanced): it follows up to 80 leads, derives usernames from the name and verifies social hits, so far more requests are sent than the list below suggests." })) : null,
        ...(plan.warnings || []).map((w) => el("div", { class: "callout warn" }, UI.icon("alert"), el("span", { text: w }))),
        ...(plan.notes || []).map((w) => el("div", { class: "callout" }, UI.icon("help"), el("span", { text: w }))),
        el("div", { class: "plan-find" }, find),
        noHit,
        el("h3", { class: "fsec-h" }, "Will run (" + need.length + ")", el("span", { class: "grow" }), need.length ? bulk(need) : null),
        need.length ? el("div", { class: "plan-list" }, ...need.map(row)) : el("p", { class: "hint", text: "Nothing in this question applies to what you entered. Add a detail, or choose another question." }),
        optional.length ? el("div", { class: "plan-opt" }, el("h3", { class: "fsec-h" }, "Optional: copy public posts (off unless you tick)", el("span", { class: "grow" }), bulk(optional)),
          el("p", { class: "hint", text: "Copies what the account publicly shows to anyone without an account: no sign-in, no keys. Only the username you typed is used, never a guess. Accounts that asked not to be shown to visitors are skipped, and each place is asked a handful of times, one request a second." }),
          el("div", { class: "plan-list" }, ...optional.map(row))) : null,
        spare.length ? el("details", { class: "plan-spare" }, el("summary", { text: "Also available, not needed for this question (" + spare.length + ")" }), bulk(spare), el("div", { class: "plan-list" }, ...spare.map(row))) : null,
        nameGroup,
        plan.skipped.length ? el("details", { class: "plan-spare" }, el("summary", { text: "Skipped: they need details you did not enter (" + plan.skipped.length + ")" }), el("p", { class: "hint", text: plan.skipped.map((s) => s.name).join(", ") })) : null,
        el("div", { class: "plan-never" }, UI.icon("shield"), el("span", { text: "Never analysed, even if it appears in the evidence: " + plan.never.join("; ") + "." })),
        startRow].filter(Boolean));
      refresh();
    });
  };
})();
