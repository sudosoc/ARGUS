// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package syswrap

import (
	"regexp"
	"strings"

	"github.com/sudosoc/argus/internal/intel"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/phone"
)

// Inputs are the validated values substituted into tool command lines.
type Inputs struct {
	Username, Email, Domain, Phone string
	// Skipped says, for each typed value a tool will not receive, why (shown as a coverage gap instead of dropping it silently).
	Skipped []string
}

var (
	tokenRe  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9@._+-]{0,127}$`)
	domainRe = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$`)
	phoneRe  = regexp.MustCompile(`^\+?[0-9]{5,15}$`)
)

// inputsFrom extracts and validates the values tools may receive. Anything
// that fails validation is dropped, which also prevents argument injection
// (values can never start with '-' or contain shell/whitespace characters).
func inputsFrom(t models.Target) Inputs {
	var in Inputs
	u := t.Username
	if u == "" && len(t.Aliases) > 0 {
		u = t.Aliases[0]
	}
	if u = strings.TrimPrefix(strings.TrimSpace(u), "@"); tokenRe.MatchString(u) {
		in.Username = u
	} else if u != "" {
		in.Skipped = append(in.Skipped, "the username was not given to the tools (it must start with a letter, digit or _ and hold only letters, digits and . _ + - @)")
	}
	if tokenRe.MatchString(t.Email) {
		in.Email = t.Email
		if _, d, ok := strings.Cut(t.Email, "@"); ok && domainRe.MatchString(d) && !intel.IsFreeMail(d) && !intel.IsDisposable(d) { // the provider's domain is nobody's own
			in.Domain = strings.ToLower(d)
		}
	}
	if t.Domain != "" && domainRe.MatchString(t.Domain) {
		in.Domain = strings.ToLower(t.Domain)
	}
	if strings.TrimSpace(t.Phone) != "" {
		// Tools get the international form when the country is known; a number typed in local form (01012345678) means nothing to them.
		if e := phone.E164(t); e != "" {
			in.Phone = e
		} else if p := phone.Normalize(t.Phone); strings.HasPrefix(p, "+") && phoneRe.MatchString(strings.ReplaceAll(strings.ReplaceAll(p, " ", ""), "-", "")) {
			in.Phone = strings.ReplaceAll(strings.ReplaceAll(p, " ", ""), "-", "")
		} else {
			in.Skipped = append(in.Skipped, "the phone number was not given to the tools: its country is not known (type it with +country code, or give a place)")
		}
	}
	return in
}

func (in Inputs) get(field string) string {
	switch field {
	case "username":
		return in.Username
	case "email":
		return in.Email
	case "domain":
		return in.Domain
	case "phone":
		return in.Phone
	}
	return ""
}
