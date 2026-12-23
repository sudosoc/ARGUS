"use strict";

// Copyright (C) 2026 Seif, SUDOSOC. SPDX-License-Identifier: AGPL-3.0-only

// Infrastructure: everything learned about domains, hosts and networks.
(function () {
  const K = UI.kit;
  const hostOf = (v) => String(v || "").toLowerCase();

  // ------------------------------------------------------------------------------------------------------------------
  // Shared detail panels for the Infrastructure, Media & place and Evidence pages (opened in the right-hand drawer).
  const { el } = UI;
  const flat = (o) => {
    const out = {};
    for (const [k, v] of Object.entries(o || {})) {
      if (v == null || v === "" || (Array.isArray(v) && !v.length)) continue;
      out[k] = Array.isArray(v) ? v.map((x) => (typeof x === "object" ? JSON.stringify(x) : String(x))).join(" · ") : typeof v === "object" ? JSON.stringify(v) : String(v);
    }
    return out;
  };
  UI.flatRows = flat;
  /** Chips that open findings in the drawer. */
  UI.findingChips = (list, max = 40) => {
    const box = el("div", { class: "chips" });
    for (const f of list.slice(0, max)) {
      const b = el("button", { type: "button", class: "chip", title: f.source }, el("span", { class: "k", text: f.module }), el("span", { class: "chip-v", text: UI.clip(f.source, 56) }));
      b.addEventListener("click", () => UI.showFinding(f));
      box.append(b);
    }
    if (list.length > max) box.append(el("span", { class: "hint", text: "+" + UI.n(list.length - max) + " more" }));
    return box;
  };
  /** Findings whose source is one of the given names (a source may be written "module: name"). */
  UI.findingsBySource = (names) => {
    const want = new Set((names || []).flatMap((n) => [String(n).toLowerCase(), String(n).replace(/^[a-z]+: /, "").toLowerCase()]));
    return (UI.S ? UI.S.findings : []).filter((f) => want.has(String(f.source).toLowerCase()) || want.has((f.module + ": " + f.source).toLowerCase()));
  };
  /** The generic detail panel: head badge, key numbers, every field, extra sections, links, notes and the raw record. */
  UI.showRecord = function showRecord(o) {
    const K = UI.kit;
    const body = UI.openDrawer(o.title, o.kicker || "");
    body.append(el("div", { class: "dhead" }, o.badge || null, el("span", { class: "grow" }),
      o.copy ? UI.copyBtn(o.copy, "value") : null, o.raw != null ? UI.copyBtn(() => JSON.stringify(o.raw, null, 2), "JSON") : null));
    if (o.nums && o.nums.length) body.append(K.stats(o.nums));
    if (o.rows && Object.keys(flat(o.rows)).length) body.append(UI.section("Details", UI.kvTable(flat(o.rows))));
    for (const [t, n] of o.sections || []) if (n) body.append(UI.section(t, n));
    const links = (o.links || []).filter((l) => l && l.url && UI.safeHref(l.url));
    if (links.length) body.append(UI.section("Where to read it", K.links(links)));
    if (o.noteKey) body.append(UI.section("Your notes", UI.notes.box(o.noteKey, "Why this matters, what you verified…")));
    if (o.raw != null) body.append(UI.section("Raw record", el("details", { class: "raw" }, el("summary", { text: "Show JSON" }), el("pre", { class: "mono", text: JSON.stringify(o.raw, null, 2) }))));
    const c = document.getElementById("drawerClose");
    if (c) c.focus();
  };

  /** A page that was read: when, how it answered, the fingerprint of what came back, and the findings that rest on it. */
  const ACCESS_TAG = { ok: "found", not_found: "not_found", sign_in: "error", challenge: "error", rate_limited: "error", blocked: "error", timeout: "error", network: "error", unsafe: "error" };
  UI.showEvidence = function showEvidence(ev) {
    if (typeof ev === "string") ev = ((UI.S && UI.S.report && UI.S.report.evidence) || []).find((x) => x.id === ev);
    if (!ev) return;
    const used = (UI.S ? UI.S.findings : []).filter((f) => (f.evidence_ids || []).includes(ev.id));
    UI.showRecord({
      title: ev.id + " · " + (UI.host(ev.url) || ev.url), kicker: "evidence · " + (ev.kind || "page"),
      badge: el("span", { class: "tag " + (ev.access === "ok" ? "same" : "bad"), text: (ev.access || "unknown").replace(/_/g, " ") }),
      copy: ev.sha256 || ev.url,
      nums: [[ev.status || "—", "HTTP status", { lead: true, warn: ev.status >= 400 }], [ev.bytes ? UI.n(ev.bytes) : "—", "bytes read"], [used.length, "findings rest on it"], [ev.cached ? "yes" : "no", "from cache"]],
      rows: { id: ev.id, kind: ev.kind, "access result": ev.access, collector: ev.module, asked: ev.url, "ended at": ev.final && ev.final !== ev.url ? ev.final : "", "read at (UTC)": ev.fetched_at, "SHA-256 of the body": ev.sha256, note: ev.note },
      sections: [["Findings that rest on it", used.length ? UI.findingChips(used) : null], ["Cited in your notes", UI.citedBySection ? UI.citedBySection(ev.id) : null]],
      links: [{ label: "Open the page", url: ev.final || ev.url, why: "opens the live address, which may have changed since" }],
      noteKey: "evidence:" + ev.id, raw: ev,
    });
  };

  /** A dated fact of the timeline, with what else the same source and the same month say. */
  UI.showEvent = function showEvent(e) {
    const K = UI.kit, all = (UI.S && UI.S.report && UI.S.report.timeline) || [];
    const same = all.filter((x) => x !== e && x.date === e.date);
    const month = all.filter((x) => x !== e && x.date !== e.date && String(x.date).slice(0, 7) === String(e.date).slice(0, 7));
    const from = UI.findingsBySource([e.source]);
    const list = (xs) => (xs.length ? K.table([{ label: "Date", get: (x) => x.date }, { label: "Event", get: (x) => x.event }, { label: "Source", get: (x) => x.source }], xs, { onRow: UI.showEvent, tools: false }) : null);
    UI.showRecord({
      title: e.event, kicker: "timeline · " + e.date, copy: e.date + " " + e.event,
      nums: [[e.date, "date", { lead: true }], [same.length + month.length, "events nearby"], [from.length, "findings from this source"]],
      rows: { date: e.date, event: e.event, source: e.source, url: e.url },
      sections: [["Reported by", from.length ? UI.findingChips(from) : null], ["Same day", list(same)], ["Same month", list(month.slice(0, 30))]],
      links: [{ label: "Open the source", url: e.url }], noteKey: "event:" + e.date + "|" + e.source, raw: e,
    });
  };

  /** One piece of location evidence (a point), with the cluster it belongs to and the findings that stated it. */
  const OSM = (p) => `https://www.openstreetmap.org/?mlat=${p.lat}&mlon=${p.lon}#map=${p.precision === "country" ? 5 : p.precision === "region" ? 7 : 12}/${p.lat}/${p.lon}`;
  UI.showGeoPoint = function showGeoPoint(p) {
    const geo = (UI.S && UI.S.report && UI.S.report.geo) || {};
    const idx = (geo.points || []).indexOf(p);
    const cl = (geo.clusters || []).filter((c) => (c.points || []).includes(idx));
    const from = UI.findingsBySource(p.sources || []);
    const hasXY = typeof p.lat === "number" && typeof p.lon === "number";
    UI.showRecord({
      title: p.label || p.place || "Location point", kicker: "location evidence · " + (p.kind || ""), copy: hasXY ? p.lat + "," + p.lon : p.label,
      nums: [[Math.round((p.weight || 0) * 100) + "%", "trust in this kind of evidence", { lead: true }], [p.precision || "—", "precision"], [cl.length, "clusters"], [from.length, "findings"]],
      rows: { "as found": p.label, "resolved to": p.place, city: p.city, region: p.region, country: p.country, "country code": p.country_code, kind: p.kind, precision: p.precision, latitude: hasXY ? p.lat.toFixed(5) : "", longitude: hasXY ? p.lon.toFixed(5) : "", weight: p.weight, sources: (p.sources || []).join(" · ") },
      sections: [["Part of", cl.length ? el("div", { class: "chips" }, ...cl.map((c) => { const b = el("button", { type: "button", class: "chip" }, el("span", { class: "k", text: Math.round(c.score * 100) + "%" }), el("span", { class: "chip-v", text: c.label })); b.addEventListener("click", () => UI.showCluster(c)); return b; })) : null], ["Stated by", from.length ? UI.findingChips(from) : null]],
      links: hasXY ? [{ label: "OpenStreetMap", url: OSM(p) }] : [], noteKey: "geo:" + (p.kind || "") + "|" + (p.label || ""), raw: p,
    });
  };
  UI.showCluster = function showCluster(c) {
    const K = UI.kit, geo = (UI.S && UI.S.report && UI.S.report.geo) || {};
    const pts = (c.points || []).map((i) => (geo.points || [])[i]).filter(Boolean);
    UI.showRecord({
      title: c.label, kicker: "candidate place", copy: c.lat + "," + c.lon,
      nums: [[Math.round((c.score || 0) * 100) + "%", "support", { lead: true }], [pts.length, "evidence points"], [(c.kinds || []).length, "kinds of evidence"]],
      rows: { place: c.label, country: c.country, "country code": c.country_code, latitude: c.lat, longitude: c.lon, "evidence kinds": (c.kinds || []).join(" · "), "best supported": geo.consensus === c.label ? "yes (the most likely place)" : "" },
      sections: [["Evidence points", pts.length ? K.table([{ label: "As found", get: (p) => p.label }, { label: "Kind", get: (p) => p.kind }, { label: "Precision", get: (p) => p.precision }, { label: "Weight", cls: "r", get: (p) => (p.weight == null ? "" : Number(p.weight).toFixed(2)) }], pts, { onRow: UI.showGeoPoint, tools: false }) : null]],
      links: [{ label: "OpenStreetMap", url: OSM(c) }], noteKey: "cluster:" + c.label, raw: c,
    });
  };

  /** A domain, address or network: everything learned about it, merged, with the findings it appears in. */
  UI.showHost = function showHost(e) {
    const key = e.type + ":" + String(e.value).toLowerCase();
    const full = (UI.S && UI.S.entities.get(key)) || e;
    const fs = full.findings || [];
    const learned = {};
    for (const f of fs) for (const [k, v] of Object.entries(f.details || {})) { if (["note", "http_status", "md5"].includes(k)) continue; const kk = k; if (!(kk in learned)) learned[kk] = UI.clip(String(v), 400); if (Object.keys(learned).length >= 60) break; }
    const byCat = new Map();
    for (const f of fs) { const c = UI.cat(f.category).label; (byCat.get(c) || byCat.set(c, []).get(c)).push(f); }
    const ev = new Set(fs.flatMap((f) => f.evidence_ids || []));
    const evs = ((UI.S && UI.S.report && UI.S.report.evidence) || []).filter((x) => ev.has(x.id));
    const links = e.type === "domain" ? [{ label: "Open the site", url: "https://" + e.value }, { label: "Certificate transparency (crt.sh)", url: "https://crt.sh/?q=" + encodeURIComponent(e.value) }, { label: "Internet Archive", url: "https://web.archive.org/web/*/" + e.value }]
      : e.type === "ip" ? [{ label: "RIPEstat", url: "https://stat.ripe.net/" + e.value }, { label: "BGP.he.net", url: "https://bgp.he.net/ip/" + e.value }]
        : [{ label: "bgp.he.net", url: "https://bgp.he.net/" + String(e.value).toLowerCase() }];
    UI.showRecord({
      title: e.value, kicker: "infrastructure · " + e.type, copy: e.value,
      badge: el("span", { class: "tag " + (full.strong ? "same" : "") }, UI.icon(full.strong ? "check" : "uncertain"), full.strong ? "Strong lead" : "Weak lead"),
      nums: [[fs.length, "findings", { lead: true }], [byCat.size, "kinds of finding"], [evs.length, "pages read"]],
      rows: { type: e.type, value: e.value, attribution: full.strong ? "strong lead (followed automatically)" : "weak lead (listed, not followed)", "first seen in": full.source, basis: full.basis },
      sections: [["What was learned", Object.keys(learned).length ? UI.kvTable(learned) : null], ...[...byCat.entries()].map(([c, l]) => [c + " (" + l.length + ")", UI.findingChips(l, 20)]),
        ["Pages read", evs.length ? UI.kit.table([{ label: "ID", get: (x) => x.id }, { label: "Access", get: (x) => x.access }, { label: "URL", get: (x) => x.url }], evs, { onRow: UI.showEvidence, tools: false }) : null]],
      links, noteKey: key, raw: { entity: { type: e.type, value: e.value, strong: !!full.strong, source: full.source, basis: full.basis }, findings: fs.length },
    });
  };

  // A finding's own panel lists its evidence ids only inside the raw JSON; add the pages themselves.
  if (UI.showFinding && !UI.showFinding.__ev) {
    const base = UI.showFinding;
    UI.showFinding = function showFinding(f) {
      base(f);
      const ids = f.evidence_ids || [];
      const body = document.getElementById("drawerBody");
      if (!ids.length || !body) return;
      const evs = ids.map((id) => ((UI.S && UI.S.report && UI.S.report.evidence) || []).find((x) => x.id === id)).filter(Boolean);
      if (!evs.length) return;
      const sec = UI.section("Pages it was read from", UI.kit.table([{ label: "ID", get: (x) => x.id }, { label: "Access", get: (x) => x.access }, { label: "Status", get: (x) => x.status || "" }, { label: "Page", get: (x) => x.url }], evs, { onRow: UI.showEvidence, tools: false }));
      const notes = [...body.querySelectorAll(".dsec")].find((s) => /notes/i.test((s.querySelector("h4") || {}).textContent || ""));
      body.insertBefore(sec, notes || null);
    };
    UI.showFinding.__ev = true;
  }

  /** A section that is a stats strip plus a finding list selected by a predicate. */
  UI.listSection = (id, label, icon, pick, { empty, unlock, stats, group, intro, showModule = true } = {}) => ({
    id, label, icon, group,
    count: (M) => pick(M).length,
    render(page, M) {
      const list = pick(M);
      if (!list.length) { page.append(K.empty(icon, "Nothing here yet", empty || "No findings in this group.", unlock)); return; }
      if (intro) page.append(K.hint(intro));
      const st = stats ? stats(M, list) : [[list.length, "findings", { lead: true }], [new Set(list.map((f) => f.source)).size, "sources"], [list.filter((f) => f.confidence >= 0.8).length, "high confidence"]];
      page.append(K.stats(st));
      page.append(K.findings(label, icon, list, { showModule }));
    },
  });
  const picks = [];
  const L = (id, label, icon, pick, o) => { picks.push(pick); return UI.listSection(id, label, icon, pick, o); };

  const whois = L("whois", "WHOIS / RDAP", "file", (M) => M.hits.filter((f) => f.category === "whois" || f.category === "registry" && f.module !== "bizreg" || (f.module === "syswrap" && /^whois/i.test(f.source))), {
    empty: "No registration data.", unlock: "give a domain, an IP or an ASN: RDAP is read for the registrar, dates, name servers and contacts.", intro: "Registration records: who registered the name or network, when, and through whom. Privacy services hide the person; the dates and name servers still help.",
  });
  const dns = L("dns", "DNS records", "server", (M) => M.hits.filter((f) => ["dns", "email-security", "email-domain"].includes(f.category) || (f.module === "syswrap" && /^dig/i.test(f.source))), {
    empty: "No DNS records.", unlock: "give a domain (or an e-mail on your own domain).", intro: "A, MX, TXT and NS records, mail security (SPF, DMARC, DKIM) and the services a domain's TXT records reveal.",
  });
  const subdomains = L("subdomains", "Subdomains", "globe", (M) => M.hits.filter((f) => f.category === "subdomain" || f.category === "takeover" || (f.module === "syswrap" && /subfinder|theharvester/i.test(f.source))), {
    empty: "No subdomains.", unlock: "give a domain: certificate-transparency logs and passive DNS list its hosts.", stats: (M, list) => [[M.entsOf("domain").length, "domains and hosts", { lead: true }], [list.length, "findings"], [list.filter((f) => f.category === "takeover").length, "takeover candidates", { warn: list.some((f) => f.category === "takeover") }]],
  });
  const ip = L("ip", "IP intelligence", "server", (M) => M.hits.filter((f) => f.module === "ip" || f.category === "ip" || f.category === "reputation" || f.category === "network" && f.module !== "asn"), {
    empty: "No IP data.", unlock: "give an IP address (or a domain: its addresses are followed).", stats: (M, list) => [[M.entsOf("ip").length, "addresses", { lead: true }], [list.length, "findings"]],
  });
  const asn = L("asn", "ASN & hosting", "network", (M) => M.hits.filter((f) => f.module === "asn" || /asn|hosting|autonomous|bgp/i.test(f.source) || (f.details && (f.details.asn || f.details.ASN))), {
    empty: "No network data.", unlock: "give an AS number or an IP: the holder, announced prefixes and neighbours are read from RIPEstat and RDAP.",
  });
  const tls = L("tls", "SSL / TLS", "shield", (M) => M.hits.filter((f) => f.category === "tls" || f.category === "security"), {
    empty: "No TLS data.", unlock: "give a domain or an IP with a web server: the certificate and security headers are read.", intro: "The certificate a server presents, its validity and names, and the hardening headers of the website.",
  });
  const tech = L("tech", "Technology fingerprinting", "layers", (M) => M.hits.filter((f) => f.category === "tech" || f.category === "tracking" || (f.module === "syswrap" && /whatweb/i.test(f.source))), {
    empty: "No technology detected.", unlock: "give a domain: headers, cookies, page source and analytics IDs reveal the stack (and sibling sites sharing an ID).",
  });
  const hist = L("historical", "Historical records", "clock", (M) => M.hits.filter((f) => f.category === "archive" || f.category === "history" || f.module === "webhistory" || (f.category === "tls" && /history|previous|first/i.test(JSON.stringify(f.details || {})))), {
    empty: "No historical records.", unlock: "give a domain: archived copies, analytics-ID history and certificate history are read.", intro: "Public history of a domain: archived pages, analytics IDs over the years and certificates. Passive-DNS history needs paid sources and is not collected.",
  });
  const lookalike = L("lookalike", "Look-alike domains", "globe", (M) => M.hits.filter((f) => f.category === "lookalike"), {
    empty: "No registered look-alike domains.", unlock: "give a domain: typo, homograph and keyword variants are resolved to see which are registered.",
  });

  // Every domain, address and network the run learned about, one row each; a click opens everything known about it.
  const assets = { id: "assets", label: "Assets overview", icon: "layers", always: true, count: (M) => M.entsOf("domain", "ip", "asn").length,
    render(page, M) {
      const ents = M.entsOf("domain", "ip", "asn");
      if (!ents.length) { page.append(K.empty("server", "No infrastructure yet", "Domains, addresses and networks appear here as they are learned.", "give a domain, an IP address or an AS number.")); return; }
      const cats = (e) => [...new Set((e.findings || []).map((f) => UI.cat(f.category).label))].slice(0, 5).join(" · ");
      page.append(K.stats([[ents.filter((e) => e.type === "domain").length, "domains", { lead: true }], [ents.filter((e) => e.type === "ip").length, "addresses"], [ents.filter((e) => e.type === "asn").length, "networks"], [ents.filter((e) => e.strong).length, "strong leads"]]));
      page.append(K.hint("One row per asset. Open one to read everything learned about it: registration, DNS, certificate, ports, history and the pages it was read from."));
      page.append(K.panel("Domains, addresses and networks", "server", K.opts({ count: ents.length }), K.table([
        { label: "Type", get: (e) => e.type }, { label: "Value", get: (e) => e.value }, { label: "Lead", get: (e) => (e.strong ? "strong" : "weak") },
        { label: "Findings", cls: "r", get: (e) => (e.findings || []).length }, { label: "What was read", get: cats }, { label: "First seen in", get: (e) => e.source || "" }], ents, { onRow: UI.showHost, name: "assets", entity: (e) => e })));
    } };
  // findings of the infrastructure collectors that no other section above picked up
  const INFRA_MODS = new Set(["domain", "ip", "asn", "webhistory", "lookalike", "sitefiles"]);
  const EXPOSURE = new Set(["exposure", "takeover", "code", "breach"]);
  const other = L("other", "Other infrastructure findings", "list", (M) => { const seen = new Set(picks.slice(0, -1).flatMap((p) => p(M))); return M.hits.filter((f) => INFRA_MODS.has(f.module) && !EXPOSURE.has(f.category) && !seen.has(f)); }, {
    empty: "Every infrastructure finding is listed in a section above.", intro: "Results of the infrastructure collectors that do not fit one of the groups above, so that nothing collected stays out of sight." });

  UI.defineTab({ id: "infrastructure", label: "Infrastructure", icon: "server", count: (M) => M.entsOf("domain", "ip", "asn").length, sections: [assets, whois, dns, subdomains, ip, asn, tls, tech, hist, lookalike, other] });
})();
