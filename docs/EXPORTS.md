# Exports

`argus -o DIR -formats a,b,c` and the web export menu write the same report in many shapes. Files are mode 0600. Formats: `json, csv, txt, html, pdf, graphml, stix, entities, misp, spiderfoot, maltego, md, sql, evidence, accounts, timeline, brief, case, casehtml, casepdf, privacy, privacymd`. Add `-redact` to any run for share-safe copies (see EVIDENCE-KEEPING.md).

## Case report (`case`, `casehtml`, `casepdf`)

The reader-friendly export. Cover (subject as typed, goal, dates, tool version, run digest, method statement), executive summary (from the rule-based brief), then **claims**: every row is a statement, its kind (what a page says / same person? / inference), **Exists** %, **Belongs / likelihood** %, its evidence ids and a caveat. A claim with no recorded page says "no page record". Then "What was not checked" (coverage by cause, leads not followed, protected topics withheld, what is never analysed), the cited evidence (address, time, status, access, SHA-256 prefix) and a glossary that keeps three questions apart: does it exist, does it belong to the subject, is it the same person. The text is English like the other Go-generated output. `casepdf` prints the HTML with your local Chrome/Edge, like `pdf` and `brief`.

## STIX 2.1 (`stix`)

A bundle with: SCOs (`email-addr`, `domain-name`, `ipv4-addr`, `ipv6-addr`, `url`, `user-account` with `account_type`/`user_id`/`account_login`); one `identity` (individual) per resolved person with the caveat in its description; `relationship` objects (`related-to`, never an identity claim) from person to e-mail and accounts and between accounts the correlations relate (with `confidence`); a `note` per correlation carrying the signals; and one `report` holding every object with the evidence as `external_references` (address, `hashes: {"SHA-256": …}`). Ids are deterministic: SCOs are UUIDv5 over the id-contributing properties in the STIX namespace, SDO/SRO ids are UUIDv5 under an ARGUS namespace, and times are the run's finish time, so exporting twice gives identical bytes. Protected topics are scrubbed first.

Checks: `stix_test.go` has a self-validator (id format, `spec_version`, timestamps, required properties per type, referential integrity, SCO id equal to the recomputed UUIDv5, confidence 0-100, determinism). The official `stix2-validator` from PyPI (installed in a scratch virtual environment, not a dependency) reported the sample bundle **Valid** with warnings only: SDO ids are not UUIDv4 (the spec recommends v4; v5 is used on purpose so re-runs and other ARGUS machines agree), and account types such as `github` are not in the `account-type-ov` open vocabulary (open vocabularies allow other values). **The spec rules were written from memory and the validator's behaviour; the OASIS text could not be fetched when this was written.**

## MISP, SpiderFoot, Maltego: what is kept

| | confidence | evidence ids | when found | source collector | relations |
|---|---|---|---|---|---|
| MISP | attribute comment + `argus:confidence="NN"` tag; `argus:unverified` under 50% | attribute comment | `first_seen` | comment | no (flat attributes) |
| SpiderFoot CSV | no column for it | no | `Updated` = the finding's time (the end of the run when unknown); never the export time | `Module` = `argus_<collector>`, `argus_input` for what you typed | no |
| Maltego CSV | `Confidence` column | `Evidence` column | no | `Notes` | no |

The MISP event has a deterministic `uuid`, every attribute has a `uuid`, and the event is tagged `tlp:amber` and `argus:public-sources-only`. **Unverified:** the MISP category/type pairs (e.g. an e-mail under "Social network"), `first_seen` on attributes, SpiderFoot's CSV column layout, and Maltego's Import-from-Table behaviour with an "Entity Type" column were written from memory; none was imported into the real tool. MISP *objects* (person, account objects) and a Maltego `.mtgx` graph are not written.
