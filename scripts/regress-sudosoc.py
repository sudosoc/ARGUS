# Copyright (C) 2026 Seif, SUDOSOC
# SPDX-License-Identifier: AGPL-3.0-only
"""Regression check: runs a real username investigation through the web API of a running ARGUS and prints what matters.

    argus -web 127.0.0.1:8080 -web-token <16+ chars>      # in one terminal
    python3 -I scripts/regress-sudosoc.py http://127.0.0.1:8080 <token> [username] [--tier extended] [--out report.json]

It prints: findings, resolved people (candidates), the best-match name and where it came from, pictures shown versus hidden as
brand/default, and the collection gaps by class. Run it on a real machine and compare the numbers between versions; the sandbox the
tool is developed in has no access to most public sites, so nothing here has been run live from there. Uses only the standard library.
"""
import json
import sys
import time
import urllib.error
import urllib.request
from collections import Counter
from http.cookiejar import CookieJar


def main():
    args = [a for a in sys.argv[1:]]
    out = tier = None
    for flag in ("--out", "--tier"):
        if flag in args:
            i = args.index(flag)
            val = args[i + 1]
            del args[i:i + 2]
            if flag == "--out":
                out = val
            else:
                tier = val
    if len(args) < 2:
        print(__doc__)
        return 2
    base, token = args[0].rstrip("/"), args[1]
    user = args[2] if len(args) > 2 else "sudosoc"

    jar = CookieJar()
    op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    op.addheaders = [("X-Requested-With", "argus")]
    op.open(base + "/?token=" + token, timeout=20).read()  # the token is exchanged for a cookie

    def call(path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(base + path, data=data, headers={"Content-Type": "application/json"} if data else {})
        with op.open(req, timeout=60) as r:
            return json.loads(r.read())

    info = call("/api/info")
    mods = [m["name"] for m in info.get("modules", [])
            if not m.get("opt_in") and not m["name"].startswith("posts") and m["name"] not in ("secretscan", "syswrapopt", "keyed")]
    req = {"username": user, "goal": "identify", "modules": mods}
    if tier:
        req["site_tier"] = tier
    sc = call("/api/scans", req)
    sid = sc.get("id") or sc.get("ID")
    print("started scan", sid, "for", user, "with", len(mods), "collectors")
    t0 = time.time()
    while True:
        s = call("/api/scans/" + sid)
        if s.get("state") != "running":
            break
        if time.time() - t0 > 3600:
            print("gave up after an hour")
            return 1
        time.sleep(5)
    print("state:", s.get("state"), "in", int(time.time() - t0), "s")
    rep = call("/api/scans/%s/export?format=json" % sid)
    if out:
        with open(out, "w", encoding="utf-8") as fh:
            json.dump(rep, fh, indent=1, ensure_ascii=False)

    finds = [f for f in rep.get("findings", []) if f.get("status") == "found" and f.get("category") != "toolrun"]
    ids = [i for i in rep.get("identities", []) if not i.get("weak")]
    print("findings (found):", len(finds))
    print("candidates (resolved people, not weak):", len(ids), "| weak:", len(rep.get("identities", [])) - len(ids))
    best = (rep.get("identities") or [None])[0]
    if best:
        names = best.get("names") or []
        print("best match:", best.get("label"), "score", best.get("score"))
        print("name found:", names[0]["value"] if names else "NONE", "| from:", ", ".join(names[0].get("sources", [])) if names else "-")
    photos = rep.get("photos", [])
    brand = [p for p in photos if p.get("brand")]
    print("pictures: %d, shown by default: %d, hidden as logo/default: %d" % (len(photos), len(photos) - len(brand), len(brand)))
    cov = rep.get("coverage") or {}
    print("checks:", cov.get("checks"), "failed:", cov.get("failed"), "(by design %s, dead %s, real %s)" % (cov.get("by_design"), cov.get("dead"), cov.get("real")))
    for cause, n in sorted(Counter((f.get("cause") or "other") for f in rep.get("failures", [])).items(), key=lambda kv: -kv[1]):
        print("  gap %-16s %d" % (cause, n))
    print("TLS hosts named:", len(rep.get("tls_hosts") or []))
    print("dossiers:", len(rep.get("dossiers") or []), "facts:", sum(len(d.get("facts", [])) for d in rep.get("dossiers") or []))
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except urllib.error.URLError as e:
        print("cannot reach ARGUS:", e)
        sys.exit(1)
