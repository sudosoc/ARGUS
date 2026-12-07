"use strict";
// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Person dossier: everything the report holds about one resolved person on one page, one line per fact, each with where it was read,
// when, and two separate confidences: that the thing exists (was read) and that it belongs to this person. It is a view over the
// report and adds no information. A weak writing-style similarity appears only as a labelled lead.
(function () {
  const { el } = UI;
  const K = UI.kit;
  const KINDS = {
    name: "Name", handle: "Handle", email: "E-mail", website: "Website", bio: "Bio", location: "Stated location", language: "Language", created: "Account created",
    last_seen: "Last seen", followers: "Audience", topic: "Topic", linked: "Linked account", change: "Profile change", package: "Package or repository",
    publication: "Publication", event: "Public event", style: "Writing style (weak lead)",
  };
  let picked = 0, kind = "";
  // Placeholder people ("Unnamed profile": one account with no name, found by a handle only) are not offered in the selector while a named
  // person exists; they stay in the report and in the identity views.
  const PLACEHOLDER = "Unnamed profile";
  const dossiers = (M) => {
    const all = (M.rep && M.rep.dossiers) || [];
    const named = all.filter((d) => d.label !== PLACEHOLDER);
    return named.length ? named : all;
  };

  const section = {
    id: "dossier", label: "Person dossier", icon: "id", count: (M) => dossiers(M).filter((d) => (d.facts || []).length).length,
    render(page, M) {
      const ds = dossiers(M);
      if (!ds.length) { page.append(K.empty("id", "No person was resolved yet", "A dossier is written for each resolved person when the investigation finishes.", "wait for the run to finish, or open a saved case.")); return; }
      if (picked >= ds.length) picked = 0;
      const box = el("div");
      const draw = () => {
        const d = ds[picked];
        box.replaceChildren();
        const facts = (d.facts || []).filter((f) => !kind || f.kind === kind);
        const kinds = [...new Set((d.facts || []).map((f) => f.kind))];
        const pick = el("select", { "aria-label": "Person" }, ...ds.map((x, i) => el("option", { value: String(i), text: x.label || ("Person " + x.identity), selected: i === picked })));
        pick.addEventListener("change", () => { picked = Number(pick.value); kind = ""; draw(); });
        const kf = el("select", { "aria-label": "Kind of fact" }, el("option", { value: "", text: "All kinds" }), ...kinds.map((k) => el("option", { value: k, text: KINDS[k] || k, selected: k === kind })));
        kf.addEventListener("change", () => { kind = kf.value; draw(); });
        box.append(el("div", { class: "row" }, pick, kf));
        box.append(K.stats([[(d.facts || []).length, "facts", { lead: true }], [kinds.length, "kinds of fact"], [Math.round((d.score || 0) * 100) + "%", "match to what you typed"]]));
        for (const c of d.caveats || []) box.append(K.hint(c));
        box.append(K.hint("Two confidences per line: “Exists” says the thing itself was read; “Belongs” says how sure ARGUS is that it is this person's. A real account page can still be someone else's. Similar writing is a weak lead and never proof."));
        box.append(K.table([
          { label: "Kind", get: (f) => KINDS[f.kind] || f.kind },
          { label: "Fact", get: (f) => f.value },
          { label: "Source", get: (f) => { const h = UI.safeHref(f.url); return h ? el("a", { href: h, target: "_blank", rel: "noopener noreferrer", text: f.source }) : f.source; } },
          { label: "Read on", get: (f) => f.observed || "" },
          { label: "Exists", cls: "r", get: (f) => Math.round((f.existence || 0) * 100) + "%" },
          { label: "Belongs", cls: "r", get: (f) => Math.round((f.attribution || 0) * 100) + "%" },
          { label: "Note", get: (f) => (f.evidence && f.evidence.length ? "evidence " + f.evidence.join(", ") + (f.note ? " · " : "") : "") + (f.note || "") },
        ], facts, { empty: "No facts of this kind." }));
        if ((d.avatar_clusters || []).length) {
          box.append(K.panel("Pictures that look the same", "image", K.opts({ count: d.avatar_clusters.length }),
            K.hint("Same or near-same perceptual hash among this person's own account pictures. Logos and default pictures are left out."),
            ...d.avatar_clusters.map((g) => el("p", {}, g.map((u) => { const h = UI.safeHref(u); return h ? el("a", { href: h, target: "_blank", rel: "noopener noreferrer", text: UI.clip(u, 60) + " " }) : document.createTextNode(u + " "); })))));
        }
      };
      draw();
      page.append(box);
    },
  };
  UI.extendTab("identity", [section]);
})();
