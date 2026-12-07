# Copyright (C) 2026 Seif, SUDOSOC
# SPDX-License-Identifier: AGPL-3.0-only
"""Reads JSON on stdin and writes it to argv[1] with personal data replaced by placeholders (see record-fixture.sh)."""
import json
import os
import re
import sys

keep = set(os.environ.get("KEEP", "").split())
mail = re.compile(r"[\w.+-]+@[\w-]+(\.[\w-]+)+")
phone = re.compile(r"\+?\d[\d\s().-]{8,}\d")
token = re.compile(r"\b[A-Fa-f0-9]{32,}\b|\b[A-Za-z0-9_-]{40,}\b")
secret_keys = re.compile(r"(?i)(e-?mail|token|secret|password|api_?key|auth|phone|address|ip_?addr)")


personal_keys = re.compile(r"(?i)^(name|full_?name|real_?name|display_?name|given_?name|family_?name|bio|about|description)$")


def clean(v, k=""):
    if isinstance(v, dict):
        return {a: clean(b, a) for a, b in v.items()}
    if isinstance(v, list):
        return [clean(x, k) for x in v]
    if isinstance(v, str):
        if v in keep:
            return v
        if v and secret_keys.search(k):
            return "REDACTED"
        if v and personal_keys.search(k):
            return "Redacted Person"
        v = token.sub("REDACTEDTOKEN", v)
        v = mail.sub("user@example.org", v)
        return phone.sub("+000000000000", v)
    return v


if __name__ == "__main__":
    with open(sys.argv[1], "w", encoding="utf-8") as fh:
        json.dump(clean(json.load(sys.stdin)), fh, indent=1, ensure_ascii=False)
