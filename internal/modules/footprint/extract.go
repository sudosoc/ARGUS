// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package footprint

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sudosoc/argus/internal/extract"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pagecheck"
	"github.com/sudosoc/argus/internal/siteid"
)

// The verified-mentions extractor. A page that really contains the typed e-mail address or phone number is read for what
// sits next to it: names, business names, addresses, profile links and other contact details. Two strengths only:
//
//   - the page's own structured data (schema.org JSON-LD) describes one entity and lists the identifier on it: everything on that
//     entity is tied to the identifier by the page itself, so it carries a Basis;
//   - plain proximity (text or links within a short window): "appears next to the identifier", a lead. No Basis, never Strong.
//
// Nothing here says the identifier belongs to the person named beside it; a directory, a forwarded mail or a classified ad can put
// two unrelated things side by side.

// idTest says whether a structured-data value is the typed identifier.
type idTest func(value string) bool

func emailTest(email string) idTest {
	want := strings.ToLower(strings.TrimSpace(email))
	return func(v string) bool { return cleanMail(v) == want }
}

func cleanMail(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 7 && strings.EqualFold(v[:7], "mailto:") {
		v = v[7:]
	}
	return strings.ToLower(strings.TrimSpace(v))
}

func phoneTest(pi phoneInfo) idTest {
	return func(v string) bool {
		d := digitsOf(v)
		if len(d) < 7 {
			return false
		}
		// structured data ties other facts to the number, so it must be the same number: in international form, with the
		// country code. A national-format number could be another country's (+44 207 vs a US 207 area code).
		if pi.cc == "" {
			return false
		}
		return d == pi.digits || d == "00"+pi.digits
	}
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// found is what one page yielded next to the identifier.
type found struct {
	ents    []models.Entity
	details map[string]string
	list    bool // the page is a long list of contacts: only structured data was used
}

func (f *found) add(e models.Entity) {
	for _, x := range f.ents {
		if x.Type == e.Type && strings.EqualFold(x.Value, e.Value) {
			return
		}
	}
	f.ents = append(f.ents, e)
}

func (f *found) note(k, v string) {
	if v = strings.TrimSpace(v); v == "" {
		return
	}
	if old := f.details[k]; old != "" {
		if strings.Contains(old, v) {
			return
		}
		v = old + "; " + v
	}
	f.details[k] = v
}

// maxListContacts is how many distinct e-mail addresses / numbers a page may show before it is treated as a directory or list.
const maxListContacts = 12

// extractNear reads a verified page. kind is "email" or "phone"; lo and hi delimit the match in pr.text.
func extractNear(pr pageRead, kind string, is idTest, m matcher, lo, hi int) found {
	f := found{details: map[string]string{}}
	pageURL := pr.page.Final
	host := hostOnly(pageURL)
	basis := "structured data on this page lists this " + map[string]string{"email": "address", "phone": "number"}[kind] + " on the same entity"

	// 1. structured data
	for _, n := range ldNodes(pr.raw) {
		if !n.has(is) {
			continue
		}
		f.note("structured data", strings.Join(n.types, "/")+" "+n.name)
		if n.name != "" {
			if contains(n.types, "Person") {
				if name := pagecheck.StructuredName(n.name, host); name != "" {
					f.add(models.Entity{Type: models.EntName, Value: name, Basis: basis})
				}
			} else {
				f.add(models.Entity{Type: models.EntOrg, Value: n.name, Basis: basis})
			}
		}
		if n.address != "" {
			f.add(models.Entity{Type: models.EntLocation, Value: n.address, Basis: basis})
		}
		for _, em := range n.emails {
			em = cleanMail(em)
			if !is(em) && validEmail(em) {
				f.add(models.Entity{Type: models.EntEmail, Value: em, Strong: true, Basis: basis})
			}
		}
		for _, ph := range n.phones {
			if !is(ph) && len(digitsOf(ph)) >= 8 {
				f.add(models.Entity{Type: models.EntPhone, Value: ph, Basis: basis})
			}
		}
		var links []string
		links = append(links, n.sameAs...)
		for _, p := range extract.Social(links) {
			if h := searchHandle(p); h != "" {
				f.add(models.Entity{Type: models.EntUsername, Value: h, Strong: true, Basis: "a social profile that structured data on this page lists for the same entity as the identifier (" + p.Platform + ")"})
			}
			f.add(models.Entity{Type: models.EntURL, Value: p.URL})
			f.note("profile (structured data)", p.Platform+": "+p.Handle)
		}
		if n.url != "" && siteid.RegistrableHost(n.url) != siteid.RegistrableHost(pageURL) {
			if u, err := url.Parse(n.url); err == nil && u.Hostname() != "" && len(extract.Social([]string{n.url})) == 0 {
				f.add(models.Entity{Type: models.EntDomain, Value: strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), Strong: true, Basis: "the website that structured data on this page lists for the same entity as the identifier"})
			}
		}
	}

	// 2. proximity, unless the page is a directory
	if len(extract.Emails(pr.text)) > maxListContacts || len(extract.Phones(pr.raw)) > maxListContacts {
		f.list = true
		f.details["page type"] = "a long list of contacts: only structured data was used, nothing was read from what sits beside the identifier"
		return f
	}
	before := pr.text[runeStart(pr.text, lo-160):lo]
	after := pr.text[hi:runeStart(pr.text, hi+160)]
	if name := nameBefore(before, host); name != "" {
		f.add(models.Entity{Type: models.EntName, Value: name})
		f.note("name next to it", name)
	} else if name := nameAfter(after, host); name != "" {
		f.add(models.Entity{Type: models.EntName, Value: name})
		f.note("name next to it", name)
	}
	window := pr.text[runeStart(pr.text, lo-200):runeStart(pr.text, hi+200)]
	body := stripChrome(scriptRe.ReplaceAllString(headBlock.ReplaceAllString(pr.raw, " "), " "))
	at := rawIndex(body, m)
	labelled := window
	if at >= 0 { // tags become boundaries, so a label's value stops where its element ends
		seg := body[max(0, at-400):min(len(body), at+400)]
		labelled = html.UnescapeString(spaceRe.ReplaceAllString(tagRe.ReplaceAllString(scriptRe.ReplaceAllString(seg, " "), " | "), " "))
	}
	if mm := orgLabel.FindStringSubmatch(labelled); mm != nil {
		if org := cleanValue(mm[1]); org != "" {
			f.add(models.Entity{Type: models.EntOrg, Value: org})
			f.note("business next to it", org)
		}
	}
	if mm := addrLabel.FindStringSubmatch(labelled); mm != nil {
		if a := cleanValue(mm[1]); len(a) >= 8 {
			f.add(models.Entity{Type: models.EntLocation, Value: a})
			f.note("address next to it", a)
		}
	}
	// other contact details in the same window; a value cut by the window edge is not on the page in that form
	onPage := map[string]bool{}
	for _, v := range append(extract.Emails(pr.text), extract.Phones(pr.text)...) {
		onPage[v] = true
	}
	n := 0
	switch kind {
	case "phone":
		for _, e := range extract.Emails(window) {
			if n < 3 && onPage[e] && validEmail(e) {
				f.add(models.Entity{Type: models.EntEmail, Value: e})
				f.note("e-mail next to it", e)
				n++
			}
		}
	case "email":
		for _, p := range extract.Phones(window) {
			if n < 3 && onPage[p] && !is(p) {
				f.add(models.Entity{Type: models.EntPhone, Value: p})
				f.note("phone next to it", p)
				n++
			}
		}
		for _, e := range extract.Emails(window) { // a second address beside the first (work and private)
			if n < 3 && onPage[e] && !is(e) && validEmail(e) {
				f.add(models.Entity{Type: models.EntEmail, Value: e})
				f.note("e-mail next to it", e)
				n++
			}
		}
	}
	// profile links beside the identifier in the HTML (not in a footer or navigation: those belong to the site)
	if at >= 0 && !inSiteChrome(body, at) {
		seg := body[max(0, at-600):min(len(body), at+600)]
		ps := extract.Social(extract.Links(seg, pageURL))
		if len(ps) <= 3 {
			for _, p := range ps {
				if siteBrand(host, p.Handle) {
					continue
				}
				if h := searchHandle(p); h != "" {
					f.add(models.Entity{Type: models.EntUsername, Value: h})
				}
				f.add(models.Entity{Type: models.EntURL, Value: p.URL})
				f.note("profile next to it", p.Platform+": "+p.Handle)
			}
		}
	}
	return f
}

var headBlock = regexp.MustCompile(`(?is)<head\b.*?</head>`)

// searchHandle is the part of a profile link that is a username, or "" when the link holds none (a WhatsApp number, an invite code,
// a channel id). A "in/" or "company/" prefix is dropped.
func searchHandle(p extract.Profile) string {
	if p.Platform == "whatsapp" || p.Platform == "discord" || strings.HasPrefix(strings.ToLower(p.Handle), "channel/") {
		return ""
	}
	return p.Handle[strings.LastIndexByte(p.Handle, '/')+1:]
}

// runeStart moves i into the text and back to the start of a character, so a slice never cuts an Arabic letter in half.
func runeStart(s string, i int) int {
	i = max(0, min(len(s), i))
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

func hostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func validEmail(e string) bool {
	return len(extract.Emails(e)) == 1
}

// siteBrand reports whether a handle is the site's own account (acme.com linking to its own twitter.com/acme).
func siteBrand(host, handle string) bool {
	h := strings.ToLower(strings.TrimPrefix(handle, "@"))
	label := strings.SplitN(strings.TrimPrefix(host, "www."), ".", 2)[0]
	return len(label) >= 3 && (h == label || strings.HasPrefix(h, label) || strings.HasPrefix(label, h) && len(h) >= 4)
}

// rawIndex finds the identifier in the HTML source (a mailto: or tel: link, or the text itself).
func rawIndex(raw string, m matcher) int {
	lo, _, _, ok := m.locate(raw)
	if !ok {
		return -1
	}
	return lo
}

var (
	footerBlock = regexp.MustCompile(`(?is)<footer\b.*?</footer>`)
	navBlock    = regexp.MustCompile(`(?is)<nav\b.*?</nav>`)
)

// stripChrome removes closed footer and navigation blocks: their links belong to the site, not to whoever is named beside the identifier.
func stripChrome(raw string) string {
	return navBlock.ReplaceAllString(footerBlock.ReplaceAllString(raw, " "), " ")
}

var (
	footerOpen = regexp.MustCompile(`(?i)<(footer|nav)\b`)
	footerEnd  = regexp.MustCompile(`(?i)</(footer|nav)>`)
)

// inSiteChrome reports whether the byte offset sits inside an open <footer> or <nav>.
func inSiteChrome(raw string, at int) bool {
	head := raw[:at]
	o := footerOpen.FindAllStringIndex(head, -1)
	if len(o) == 0 {
		return false
	}
	last := o[len(o)-1][0]
	return !footerEnd.MatchString(head[last:])
}

// ---- names beside the identifier --------------------------------------

const capWord = `\p{Lu}[\p{L}'’.\-]+`

var (
	trailSep    = regexp.MustCompile(`(?i)[\s:,،؛;\-–—|()\[\]/•·<>]*(?:(?:هاتف|تليفون|تلفون|موبايل|جوال|محمول|واتساب|واتس|رقم|بريد|البريد|إيميل|ايميل|الهاتف|الجوال|e-?mail|mail|tel(?:ephone)?|phone|mobile|mob|cell|call|whatsapp|contact|reach|write|fax|on|at|me|us|number|no\.?)[\s:,،؛;\-–—|()\[\]/•·<>]*)*$`)
	nameTail    = regexp.MustCompile(`(` + capWord + `(?:\s+` + capWord + `){1,3}|[\p{Arabic}]{2,}(?:\s+[\p{Arabic}]{2,}){1,3})$`)
	nameHead    = regexp.MustCompile(`^\s*(?:\(\s*|[–—-]\s+)(` + capWord + `(?:\s+` + capWord + `){1,3})\s*(?:\)|[,.;]|$)`)
	orgLabel    = regexp.MustCompile(`(?i)(?:company|business|organi[sz]ation|firm|employer|works at|owned by|shop|store|agency)\s*:\s*([^|;\n]{3,70})`)
	addrLabel   = regexp.MustCompile(`(?i)(?:address|located at|office|location)\s*:\s*([^|;\n]{8,110})`)
	stopWords   = map[string]bool{}
	stopWordSrc = "contact us email phone call visit office support sales customer service information info address home about please send our the for more click here now team department inquiries enquiries reach get touch mail number hotline help desk administration general booking reservations orders order online free toll fax tel telephone mobile whatsapp feedback careers jobs press media marketing billing accounts account manager director owner agent seller posted published author name welcome hello dear regards thanks thank"
)

func init() {
	for _, w := range strings.Fields(stopWordSrc) {
		stopWords[w] = true
	}
}

func plausibleName(n, host string) string {
	n = strings.TrimSpace(n)
	words := strings.Fields(n)
	if len(words) < 2 || len(words) > 4 {
		return ""
	}
	if len(words) == 4 && strings.EqualFold(words[0]+" "+words[1], words[2]+" "+words[3]) {
		return ""
	}
	for _, w := range words {
		lw := strings.ToLower(strings.Trim(w, ".,'’-"))
		if stopWords[lw] || orgWords[lw] {
			return ""
		}
	}
	return pagecheck.StructuredName(n, host)
}

// nameBefore reads "Jane Roe, e-mail jane@…" / "Contact: Jane Roe – +1 555…": a capitalised name just before the identifier, only
// when a separator or a contact word stands between them (so a title-case heading is not taken for a name).
func nameBefore(before, host string) string {
	trimmed := trailSep.ReplaceAllString(before, "")
	if trimmed == before || !strings.ContainsAny(before[len(trimmed):], ":,،؛;-–—|()[]") {
		return "" // a bare "Roe Plumbing Call +1…" is a heading, not "name, then number"
	}
	m := nameTail.FindStringSubmatch(trimmed)
	if m == nil {
		return ""
	}
	if arabicRun.MatchString(m[1]) {
		head := strings.TrimSpace(strings.TrimSuffix(trimmed, m[1]))
		if head != "" {
			last, _ := utf8.DecodeLastRuneInString(head)
			if !strings.ContainsRune(":,،؛-|()", last) {
				return "" // the end of a sentence ("to contact customer service"), not a name standing on its own
			}
		}
		for _, w := range strings.Fields(m[1]) {
			if arabicStop[w] {
				return ""
			}
		}
	}
	if streetBefore.MatchString(trimmed[:len(trimmed)-len(m[1])]) {
		return "" // the last part of an address line ("5 Elm Road, New Cairo"), not a person
	}
	return plausibleName(m[1], host)
}

var (
	arabicRun    = regexp.MustCompile(`\p{Arabic}`)
	arabicStop   = map[string]bool{}
	streetBefore = regexp.MustCompile(`\d+\s+\p{L}[^,]*,\s*$`)
	orgWords     = map[string]bool{"company": true, "trading": true, "ltd": true, "llc": true, "inc": true, "city": true, "kingdom": true, "road": true,
		"street": true, "avenue": true, "states": true, "republic": true, "group": true, "corporation": true, "co": true, "gmbh": true}
)

func init() {
	for _, w := range strings.Fields("للتواصل اتصل اتصال الاتصال تواصل التواصل راسلنا معنا بنا مع على من في إلى خدمة خدمات العملاء عملاء مبيعات المبيعات الدعم الفني الإدارة ادارة إدارة شركة مؤسسة مكتب عيادة مركز محل متجر شارع مدينة ميدان العنوان عنوان الاسم للحجز الحجز للاستفسار الاستفسار والاستفسار فرع الفرع أرقام ارقام القاهرة الجيزة الإسكندرية مصر السعودية") {
		arabicStop[w] = true
	}
}

// nameAfter reads "jane@… (Jane Roe)" and "+1 555… – Jane Roe".
func nameAfter(after, host string) string {
	m := nameHead.FindStringSubmatch(after)
	if m == nil {
		return ""
	}
	return plausibleName(m[1], host)
}

func cleanValue(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), " .,;:-–—"))
	if len([]rune(s)) < 3 {
		return ""
	}
	return s
}

// ---- schema.org JSON-LD -----------------------------------------------

// ldNode is one schema.org node that has contact details.
type ldNode struct {
	types   []string
	name    string
	address string
	url     string
	sameAs  []string
	emails  []string
	phones  []string
}

func (n ldNode) has(is idTest) bool {
	for _, e := range n.emails {
		if is(e) {
			return true
		}
	}
	for _, p := range n.phones {
		if is(p) {
			return true
		}
	}
	return false
}

var ldBlock = regexp.MustCompile(`(?is)<script[^>]+type=["']application/ld\+json["'][^>]*>(.*?)</script>`)

// ldNodes returns every JSON-LD node that carries a telephone or e-mail (contactPoint children are folded into their parent).
func ldNodes(doc string) []ldNode {
	var out []ldNode
	for _, b := range ldBlock.FindAllStringSubmatch(doc, -1) {
		var v any
		raw := strings.TrimSpace(b[1])
		if json.Unmarshal([]byte(raw), &v) != nil && json.Unmarshal([]byte(html.UnescapeString(raw)), &v) != nil {
			continue
		}
		walkLD(v, &out, 0)
	}
	return out
}

func walkLD(v any, out *[]ldNode, depth int) {
	if depth > 8 {
		return
	}
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			walkLD(x, out, depth+1)
		}
	case map[string]any:
		if g, ok := t["@graph"]; ok {
			walkLD(g, out, depth+1)
		}
		n := ldNode{types: ldStrings(t["@type"]), name: ldStr(t["name"]), url: ldStr(t["url"]), sameAs: ldStrings(t["sameAs"])}
		if n.name == "" {
			n.name = ldStr(t["legalName"])
		}
		n.address = ldAddress(t["address"])
		n.emails = append(n.emails, ldStrings(t["email"])...)
		n.phones = append(n.phones, ldStrings(t["telephone"])...)
		for _, cp := range ldList(t["contactPoint"]) {
			if m, ok := cp.(map[string]any); ok {
				n.emails = append(n.emails, ldStrings(m["email"])...)
				n.phones = append(n.phones, ldStrings(m["telephone"])...)
			}
		}
		if len(n.emails)+len(n.phones) > 0 {
			*out = append(*out, n)
		}
		for k, c := range t {
			if k == "contactPoint" || k == "@graph" {
				continue
			}
			switch c.(type) {
			case map[string]any, []any:
				walkLD(c, out, depth+1)
			}
		}
	}
}

func ldList(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	}
	return []any{v}
}

func ldStr(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(html.UnescapeString(s))
	}
	return ""
}

func ldStrings(v any) []string {
	var out []string
	for _, x := range ldList(v) {
		if s := ldStr(x); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func ldAddress(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		var parts []string
		for _, k := range []string{"streetAddress", "addressLocality", "addressRegion", "postalCode", "addressCountry"} {
			if s := ldStr(t[k]); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}
