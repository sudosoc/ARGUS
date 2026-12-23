// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package pagecheck

import (
	"regexp"
	"strings"
)

var (
	orgNoun = `society|club|association|union|foundation|company|community|group|team|department|institute|organi[sz]ation|school|university|college|council|committee|chapter|collective|network|ltd|inc|llc|gmbh|corp|corporation|agency|studio|press|magazine|newsroom|charity|ngo|cooperative|fan ?page`
	// the whole bio is a noun phrase that ends in an organisation word: "Rhodes University's Computer Science and Information Systems Society"
	orgEnd = regexp.MustCompile(`(?i)\b(` + orgNoun + `)s?\s*[.!)\]]*\s*$`)
	// the page presents itself as an institution's page
	orgSelf = regexp.MustCompile(`(?i)\b(official (page|account|site|website|profile)|the official\b|page (for|of) (the )?[a-z]|this page is (for|run by)|we are (the|a|an)\b|our (members|society|club|team|community|mission)\b|welcome to (the|our)\b)`)
	// an organisation noun in the display name itself ("Chess Club", "Acme Inc")
	orgName = regexp.MustCompile(`(?i)\b(society|club|association|foundation|ltd|inc|llc|gmbh|corp|university|college|department|committee|council|chapter|official|team|community|group|fan ?page|news)\b`)
	// a person's words about themself: first person, or a role held at an institution ("student at X University")
	person = regexp.MustCompile(`(?i)\b(i|i'm|i’m|i am|my|me|myself|ive|i've)\b|\b(student|studying|undergrad|graduate|alumn[ai]|engineer|developer|programmer|researcher|professor|lecturer|teacher|intern|founder of|works? at|working at|ceo|cto|phd|msc|bsc|freelance|consultant|designer|writer|author)\b`)
	// "Nurse at Cairo University", "Journalist, Daily Press": the bio names where a person works, it does not describe the page
	affiliation  = regexp.MustCompile(`(?i)((\b(at|with|for)\s+|@\s*)[^.;|]*$|^[^,|]{2,40}[,|]\s)`)
	roleAudience = regexp.MustCompile(`(?i)\b(student|developer|engineer|programmer|researcher|designer|writer|author|teacher|alumni|alumnae|graduate)s?\s+(community|group|team|club|society|network|association)\b`)
	// an audience count written as visitors see it: "920 followers", "1.2K likes"
	audience = regexp.MustCompile(`(?i)^\s*[\d.,]+\s*[kmb]?\s*(followers?|likes?|members?|subscribers?)\b`)
)

// Organisation reports whether a profile reads as an organisation's page (a society, club, company, team) and not as a person, and
// says why. It needs words that describe the page itself: a bio that ends in an organisation noun, a page that calls itself official
// or "the page for …", or an organisation noun in the display name. A person's own words — "I", "my", or a role such as "student at
// X University" — veto it, so a person whose bio mentions a university is not mistaken for one. An audience count such as "920
// followers" is reported as a supporting signal and never decides alone.
func Organisation(name, bio string, numbers map[string]string) (bool, string) {
	bio = strings.TrimSpace(bio)
	// "developer community" names an audience, not a role the page's owner holds
	if person.MatchString(roleAudience.ReplaceAllString(bio, "")) {
		return false, ""
	}
	var why []string
	switch {
	case bio != "" && len([]rune(bio)) <= 200 && orgEnd.MatchString(strings.TrimRight(bio, " .!")) &&
		(!affiliation.MatchString(strings.TrimRight(bio, " .!")) || orgName.MatchString(name)):
		why = append(why, "the bio describes the page as an organisation ("+lastWords(bio)+")")
	case bio != "" && orgSelf.MatchString(bio):
		why = append(why, "the page calls itself an official or institutional page")
	}
	if len(why) == 0 && orgName.MatchString(name) && !person.MatchString(name) && len(strings.Fields(name)) >= 2 {
		why = append(why, "the name contains an organisation word")
	}
	if len(why) == 0 {
		return false, ""
	}
	for k, v := range numbers {
		if audience.MatchString(v+" "+k) || audience.MatchString(k+" "+v) {
			why = append(why, "audience shown as a count of "+k+" ("+v+") with no first-person text")
			break
		}
	}
	return true, strings.Join(why, "; ")
}

func lastWords(s string) string {
	f := strings.Fields(strings.Trim(s, " .!"))
	if len(f) > 3 {
		f = f[len(f)-3:]
	}
	return "… " + strings.Join(f, " ")
}
