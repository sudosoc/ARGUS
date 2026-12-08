# UI audit (before restructuring)

How this was made: the web UI was served on a test cases directory and driven with headless Chromium (Playwright) at **1280 px** and **800 px**,
English. The script opened a saved fixture case (`Layla Hassan`, 385 findings, 21 collectors; synthetic data, not a real person), visited every
page and every section in the left rail (106 views per width) and recorded text length, horizontal overflow and section counts.
Screenshots (JPEG, a selection of 16 at 1280 and 11 at 800) are in `docs/ui-audit/`; `before.json` holds the metrics for all 212 views.
Nothing here was checked against a live scan; the observations about real-run numbers (57 vs 28 findings, 615 vs 1,745 gaps, "Unnamed profile")
come from the operator's own report and are listed under "Reported, not reproducible on the fixture".

## Measured

| Measure | Result |
| --- | --- |
| Page errors (console exceptions) | none, at both widths |
| Page-level horizontal overflow | none in any of the 212 views |
| Navigation depth | 3 levels: 6 groups, 15 pages, 106 sections |
| Sections per page | Evidence 14, Insights 10, Accounts 10, Infrastructure 9, Footprint 8, Findings 8, Identity 7, Graph 7, Exposure 6, Media 6, Timeline 6, Reports 6, Posts 4, Location 4, Overview 1 |
| Sections whose body is under 500 characters | none on the fixture (empty sections are hidden behind "Not available yet (N)" instead; on a case with only a username most of Infrastructure and Exposure are in that fold) |
| Left "New investigation" panel | stays open beside a finished case at 1280 px and takes about 340 px (27 % of the width) |

## Confusing

1. **Three levels of navigation.** Group (top) → page (second row) → section (left rail). "Case file > Evidence" alone shows 14 entries, in two
   headed lists ("Evidence", "Coverage & integrity") that overlap in meaning: Source registry, Evidence library, Source reliability, Source coverage,
   Collection coverage, Confidence assessment, Confidence score, Data provenance.
2. **Group names do not say where things are.** "Subject", "Digital presence", "Analysis" and "Case file" each hold pages whose names could belong to
   another group (Posts under Subject, Graph and Findings under Analysis, Timeline under Media & place, Location under Media & place).
3. **Overview is a counter wall.** Ten tiles (385 findings, 125 entities, 144 accounts, …) lead the page; the answer to "who is this and how sure are we" is
   below the fold. There is no single best-match line with its score and reason.
4. **Header numbers disagree with each other.** The header says "22 coverage gaps", Case file says 22, Digital presence says 159, Footprint 75,
   Infrastructure 82; "385 findings" in the header is not the number shown in Findings or in the exported report once unverified hits are hidden.
   A badge does not say what it counts.
5. **Collectors list in the form** uses internal names (`bskygraph`, `syswrap`, `profilecard`, `codesearch`) in the plan step and the collectors drawer.
6. **Advanced controls are mixed with basic ones** (strength tier, pivots, proxy, modules) in the same form.

## Duplicated

| Same thing | Seen in |
| --- | --- |
| Accounts | Subject (Accounts), Digital presence (Footprint > Accounts), Findings, Evidence (Source registry), Graph > Accounts |
| Timeline | Overview (life timeline), Insights, Media & place > Timeline (6 sections), Accounts > Changes |
| Coverage gaps | header pill, Case file badge, Evidence > Collection coverage, Evidence > Source coverage, Evidence > Missing data |
| Confidence | Evidence > Confidence assessment, Confidence score, Source reliability, plus per-finding bars |
| EXIF | Media > EXIF, Location > EXIF |
| Historical records | Footprint > Historical, Infrastructure > Historical, Accounts > Changes |
| Correlation | Accounts > Correlations, Location > Correlation, Timeline > Correlation, Findings > Correlated |

## Empty or near-empty

* "Not available yet (N)" folds in every page for a case without the matching input; each fold hides the one-line reason ("To fill this page: give a
  domain …") until a section is opened. It is useful, but it is per section, so the operator cannot see which *collector* to run.
* Posts has four sections that are only meaningful after an opt-in posts collector ran; without it all four show the same empty state.
* Insights: most of its 10 sections hold two or three lines each on a small case.

## Overflowing / cramped

* At 800 px the case-subject chips (NAME, USER, EMAIL, PHONE, DOMAIN, COMPANY, PLACE) run past the right edge and are cut off (the strip scrolls
  sideways, with no indication that it does). Seen in every view at 800 px.
* The page sub-row (second level) scrolls sideways at 800 px for pages with badges.
* The left form panel is not collapsed automatically when a case is open, so at 800 px the work area is narrow.
* The Evidence rail is long enough to need scrolling at 900 px height; the active item can be off-screen.

## Reported, not reproducible on the fixture

* Best match shown as "Unnamed profile" (name gate too strict for short single-word names).
* Existence confidence (95 %) shown where a person is implied, next to attribution (16 %).
* Brand avatar (Twitch placeholder) shown as a photo.
* Finding counts that differ between header and report; failures counted differently in the collector row and the causes list.

## Priorities for the restructure

1. One first screen answering "who, how sure, why, what next".
2. At most five top-level sections, two levels deep; Evidence as one scrollable page with a table of contents.
3. One definition per number, named on the badge.
4. Hide empty sections; say what would fill them and offer the collector.
5. Form grouped by purpose with human names, presets and a preview.
6. Narrow-width fixes: wrapping subject chips, auto-collapsing the form panel.

## After this round

Five top-level pages (Summary, People and accounts, Infrastructure, Media and places, Evidence and report), two levels (page, then sections in the
left rail). Empty sections fold under "Not collected (N)" with the reason and an "Add it and search again" button; the form groups collectors by
purpose with Quick / Standard / Deep presets, an Advanced fold and a live preview; the Capabilities drawer is generated from the collector
registry (`GET /api/capabilities`). The numbers of coverage gaps share one definition (`UI.gapSummary`).
Screenshots of the same case after the change: `docs/ui-audit/after-*.jpg` (1280 and 800 px). Right-to-left and keyboard behaviour were checked
with Playwright on the test case; it was not tried on a touch device.

Not done: per-collector "collect" buttons inside every empty section (only the generic button), and one wording for "findings" counts everywhere.
