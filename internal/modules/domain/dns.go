// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package domain

import (
	"context"
	"errors"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/rdap"
	"github.com/sudosoc/argus/internal/util"
)

func lookupCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 6*time.Second)
}

// mailProviders maps substrings of MX hosts / SPF includes to a provider.
var mailProviders = []struct{ sub, name string }{
	{"aspmx.l.google.com", "Google Workspace"}, {"google.com", "Google Workspace"}, {"googlemail.com", "Google Workspace"},
	{"protection.outlook.com", "Microsoft 365"}, {"outlook.com", "Microsoft 365"},
	{"protonmail.ch", "Proton Mail"}, {"zoho.", "Zoho Mail"}, {"mimecast", "Mimecast"},
	{"pphosted.com", "Proofpoint"}, {"yandex.net", "Yandex Mail"}, {"fastmail.com", "Fastmail"},
	{"mailgun.org", "Mailgun"}, {"sendgrid.net", "SendGrid"}, {"amazonses.com", "Amazon SES"},
	{"mandrillapp.com", "Mandrill"}, {"mailchimp", "Mailchimp"}, {"spf.mailjet.com", "Mailjet"},
	{"secureserver.net", "GoDaddy"}, {"ovh.net", "OVH"}, {"hostinger", "Hostinger"}, {"messagingengine.com", "Fastmail"},
	{"icloud.com", "iCloud Mail"}, {"qq.com", "Tencent Exmail"}, {"barracudanetworks.com", "Barracuda"},
}

// verificationTokens identifies SaaS the owner signed up for, from TXT records.
var verificationTokens = []struct{ prefix, service string }{
	{"google-site-verification=", "Google Search Console / Workspace"}, {"ms=ms", "Microsoft 365"},
	{"facebook-domain-verification=", "Facebook / Meta Business"}, {"atlassian-domain-verification=", "Atlassian"},
	{"docusign=", "DocuSign"}, {"stripe-verification=", "Stripe"}, {"apple-domain-verification=", "Apple"},
	{"adobe-idp-site-verification=", "Adobe"}, {"zoom-domain-verification=", "Zoom"},
	{"slack-domain-verification=", "Slack"}, {"onetrust-domain-verification=", "OneTrust"},
	{"have-i-been-pwned-verification=", "Have I Been Pwned"}, {"mailchimp=", "Mailchimp"},
	{"hubspot-developer-verification=", "HubSpot"}, {"shopify-verification-code=", "Shopify"},
	{"github-challenge-", "GitHub org verification"}, {"cisco-ci-domain-verification=", "Cisco"},
	{"miro-verification=", "Miro"}, {"dropbox-domain-verification=", "Dropbox"}, {"airtable-verification=", "Airtable"},
	{"notion-domain-verification=", "Notion"}, {"canva-site-verification=", "Canva"}, {"zapier-domain-verification=", "Zapier"},
	{"detectify-verification=", "Detectify"}, {"_github-pages-challenge", "GitHub Pages"},
	{"postmark-verification", "Postmark"}, {"sendinblue-code", "Brevo (Sendinblue)"}, {"yandex-verification:", "Yandex"},
	{"mongodb-site-verification=", "MongoDB Atlas"}, {"smartsheet-site-validation=", "Smartsheet"},
}

var dkimSelectors = []string{"google", "selector1", "selector2", "default", "k1", "k2", "k3", "mail", "dkim",
	"s1", "s2", "mandrill", "smtp", "zoho", "mxvault", "everlytickey1", "pm", "protonmail"}

// dnsr is the resolver the DNS job uses; tests replace its functions.
var dnsr = struct {
	IP    func(ctx context.Context, name string) ([]net.IP, error)
	MX    func(ctx context.Context, name string) ([]*net.MX, error)
	NS    func(ctx context.Context, name string) ([]*net.NS, error)
	TXT   func(ctx context.Context, name string) ([]string, error)
	CNAME func(ctx context.Context, name string) (string, error)
}{
	IP: func(ctx context.Context, n string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", n)
	},
	MX:    func(ctx context.Context, n string) ([]*net.MX, error) { return net.DefaultResolver.LookupMX(ctx, n) },
	NS:    func(ctx context.Context, n string) ([]*net.NS, error) { return net.DefaultResolver.LookupNS(ctx, n) },
	TXT:   func(ctx context.Context, n string) ([]string, error) { return net.DefaultResolver.LookupTXT(ctx, n) },
	CNAME: func(ctx context.Context, n string) (string, error) { return net.DefaultResolver.LookupCNAME(ctx, n) },
}

// dnsAbsent is true when a lookup answered "there is no such record" (or
// worked); a timeout, SERVFAIL or refusal says nothing about the record.
func dnsAbsent(err error) bool {
	if err == nil {
		return true
	}
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

func dnsJob(ctx context.Context, _ *httpx.Client, domain string, emit func(models.Finding)) {
	r := dnsr
	d := map[string]string{}

	lctx, cancel := lookupCtx(ctx)
	ips, _ := r.IP(lctx, domain)
	cancel()
	var a4, a6 []string
	var ents []models.Entity
	for _, ip := range ips {
		if ip.To4() != nil {
			a4 = append(a4, ip.String())
			ents = append(ents, models.Entity{Type: models.EntIP, Value: ip.String(), Strong: true})
		} else {
			a6 = append(a6, ip.String())
		}
	}
	sort.Strings(a4)
	sort.Strings(a6)
	util.Put(d, "A", strings.Join(a4, ", "))
	util.Put(d, "AAAA", strings.Join(a6, ", "))

	lctx, cancel = lookupCtx(ctx)
	mxs, mxErr := r.MX(lctx, domain)
	cancel()
	sort.Slice(mxs, func(i, j int) bool { return mxs[i].Pref < mxs[j].Pref })
	var mxHosts []string
	nullMX := false
	for _, m := range mxs {
		h := strings.TrimSuffix(m.Host, ".")
		if h == "" { // "MX 0 ." (RFC 7505): the domain accepts no mail
			nullMX = true
			continue
		}
		mxHosts = append(mxHosts, h)
	}
	if len(mxHosts) > 0 {
		nullMX = false
	}
	util.Put(d, "MX", strings.Join(mxHosts, ", "))

	lctx, cancel = lookupCtx(ctx)
	nss, _ := r.NS(lctx, domain)
	cancel()
	var nsHosts []string
	for _, n := range nss {
		nsHosts = append(nsHosts, strings.TrimSuffix(n.Host, "."))
	}
	sort.Strings(nsHosts)
	util.Put(d, "NS", strings.Join(nsHosts, ", "))

	lctx, cancel = lookupCtx(ctx)
	txts, txtErr := r.TXT(lctx, domain)
	cancel()
	util.Put(d, "TXT", list(txts, 12))

	lctx, cancel = lookupCtx(ctx)
	if cn, err := r.CNAME(lctx, domain); err == nil && strings.TrimSuffix(cn, ".") != domain {
		util.Put(d, "CNAME", strings.TrimSuffix(cn, "."))
	}
	cancel()

	if len(d) == 0 {
		emit(errFinding("DNS records", "dns", context.DeadlineExceeded))
		return
	}
	emit(fnd("DNS records", "dns", "", 0.95, d, ents...))

	// ---- e-mail infrastructure ------------------------------------------
	em := map[string]string{}
	providers := map[string]bool{}
	for _, h := range mxHosts {
		for _, p := range mailProviders {
			if strings.Contains(strings.ToLower(h), p.sub) {
				providers[p.name] = true
				break
			}
		}
	}
	// A claim of "missing" needs a clean "no such record" answer: a failed
	// lookup is "not read", never evidence of absence.
	mailKnown := len(mxHosts) > 0 && dnsAbsent(mxErr)
	if nullMX {
		em["Mail"] = "accepts no mail (null MX)"
	}

	// DMARC first: whether it enforces decides how the SPF gap is worded.
	lctx, cancel = lookupCtx(ctx)
	dm, dmErr := r.TXT(lctx, "_dmarc."+domain)
	cancel()
	dmarc := dmarcRecord(dm)
	inheritedFrom := ""
	if dmarc == "" && dnsAbsent(dmErr) {
		if parent := registrableOf(domain); parent != "" && parent != domain {
			lctx, cancel = lookupCtx(ctx)
			pm, pErr := r.TXT(lctx, "_dmarc."+parent)
			cancel()
			if rec := dmarcRecord(pm); rec != "" {
				dmarc, inheritedFrom = rec, parent
			} else if !dnsAbsent(pErr) {
				dmErr = pErr
			}
		}
	}
	var dmarcEnts []models.Entity
	policy := ""
	if dmarc != "" {
		util.Put(em, "DMARC", dmarc)
		if inheritedFrom != "" {
			em["DMARC applies from"] = inheritedFrom + " (organisational policy)"
		}
		sp := ""
		for _, part := range strings.Split(dmarc, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "p=") {
				policy = strings.TrimPrefix(part, "p=")
			}
			if strings.HasPrefix(part, "sp=") {
				sp = strings.TrimPrefix(part, "sp=")
			}
			if strings.HasPrefix(part, "rua=") || strings.HasPrefix(part, "ruf=") {
				for _, addr := range strings.Split(part[4:], ",") {
					addr = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(addr), "mailto:"))
					if i := strings.IndexByte(addr, '!'); i > 0 {
						addr = addr[:i]
					}
					if strings.Contains(addr, "@") {
						dmarcEnts = append(dmarcEnts, models.Entity{Type: models.EntEmail, Value: addr})
					}
				}
			}
		}
		if inheritedFrom != "" && sp != "" {
			policy = sp // for a subdomain the sp= tag wins over p=
		}
		if policy != "" {
			em["DMARC policy"] = policy
		}
	} else if !dnsAbsent(dmErr) {
		em["DMARC"] = "not read (DNS error)"
	} else if mailKnown {
		em["DMARC"] = "missing"
	}
	enforcing := policy == "quarantine" || policy == "reject"

	var spf string
	for _, t := range txts {
		if strings.HasPrefix(strings.ToLower(t), "v=spf1") {
			spf = t
		}
	}
	if spf != "" {
		util.Put(em, "SPF", spf)
		for _, tok := range strings.Fields(spf) {
			if strings.HasPrefix(tok, "include:") {
				for _, p := range mailProviders {
					if strings.Contains(strings.ToLower(tok), p.sub) {
						providers[p.name] = true
					}
				}
			}
		}
		switch {
		case strings.Contains(spf, "-all"):
			em["SPF policy"] = "strict (-all)"
		case strings.Contains(spf, "~all"):
			em["SPF policy"] = "soft fail (~all)"
		case strings.Contains(spf, "?all"), strings.Contains(spf, "+all"):
			if enforcing {
				em["SPF policy"] = "open (?all / +all); the DMARC policy still applies"
			} else {
				em["SPF policy"] = "permissive — spoofable"
			}
		}
	} else if !dnsAbsent(txtErr) {
		em["SPF"] = "not read (DNS error)"
	} else if mailKnown {
		if enforcing {
			em["SPF"] = "none published (DMARC " + policy + " is enforced)"
		} else {
			em["SPF"] = "missing — no SPF record, and without an enforcing DMARC policy others can send in the domain's name"
		}
	}

	var selectors []string
	for _, sel := range dkimSelectors {
		lctx, cancel = lookupCtx(ctx)
		recs, _ := r.TXT(lctx, sel+"._domainkey."+domain)
		cn, cerr := r.CNAME(lctx, sel+"._domainkey."+domain)
		cancel()
		if isDKIM(recs) || (cerr == nil && cn != "" && !strings.HasPrefix(cn, sel+"._domainkey")) {
			selectors = append(selectors, sel)
		}
		if ctx.Err() != nil {
			return
		}
	}
	util.Put(em, "DKIM selectors found", strings.Join(selectors, ", "))
	var names []string
	for p := range providers {
		names = append(names, p)
	}
	sort.Strings(names)
	util.Put(em, "Mail provider(s)", strings.Join(names, ", "))
	if len(em) > 0 {
		emit(fnd("E-mail infrastructure & security", "email-security", "", 0.9, em, dmarcEnts...))
	}

	// ---- SaaS used by the owner (domain verification tokens) ------------
	var services []string
	seen := map[string]bool{}
	for _, t := range txts {
		lt := strings.ToLower(t)
		for _, v := range verificationTokens {
			if strings.HasPrefix(lt, v.prefix) || strings.Contains(lt, v.prefix) {
				if !seen[v.service] {
					seen[v.service] = true
					services = append(services, v.service)
				}
			}
		}
	}
	if len(services) > 0 {
		sort.Strings(services)
		emit(fnd("Third-party services (from TXT records)", "tech", "", 0.8,
			map[string]string{"services": strings.Join(services, ", "),
				"note": "domain-verification tokens show which SaaS the owner signed up for"}))
	}
}

// dmarcRecord returns the DMARC record among TXT strings, or "".
func dmarcRecord(txts []string) string {
	for _, t := range txts {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "v=dmarc1") {
			return t
		}
	}
	return ""
}

// isDKIM reports whether any TXT string looks like a DKIM key record; a
// wildcard TXT (an SPF line, a verification token) is not one.
func isDKIM(txts []string) bool {
	for _, t := range txts {
		l := strings.ToLower(strings.ReplaceAll(t, " ", ""))
		if strings.Contains(l, "v=dkim1") || strings.HasPrefix(l, "k=") || strings.Contains(l, ";k=") ||
			strings.HasPrefix(l, "p=") || strings.Contains(l, ";p=") {
			return true
		}
	}
	return false
}

// registrableOf returns the registrable domain of a host (public suffix plus
// one label).
func registrableOf(host string) string {
	labels := strings.Split(strings.Trim(strings.ToLower(host), "."), ".")
	n := rdap.PublicSuffixLen(labels) + 1
	if len(labels) < n {
		return ""
	}
	return strings.Join(labels[len(labels)-n:], ".")
}
