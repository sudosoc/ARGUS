// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package models

import (
	"strings"
	"time"
)

// Status is the outcome of a single check.
type Status string

const (
	StatusFound     Status = "found"
	StatusNotFound  Status = "not_found"
	StatusUncertain Status = "uncertain"
	StatusError     Status = "error"
)

// Entity types a finding can point at. The engine may pivot on them.
const (
	EntEmail    = "email"
	EntDomain   = "domain"
	EntIP       = "ip"
	EntUsername = "username"
	EntPhone    = "phone"
	EntName     = "name"
	EntURL      = "url"
	EntLocation = "location"
	EntOrg      = "organisation"
	EntImage    = "image"   // a profile picture / photo URL
	EntAccount  = "account" // a public account: platform:handle
)

// Entity is something new learned about the subject (an email, a domain, a
// username…). Strong entities are well enough attributed to the subject that
// the engine will follow them in a second pass.
type Entity struct {
	Type   string `json:"type"`
	Value  string `json:"value"`
	Strong bool   `json:"strong,omitempty"`
	Source string `json:"source,omitempty"` // filled in by the engine: module/source that found it
	// Basis says why the collector treats it as the person's own (a verified linked account, a site that links back, an address the account
	// publishes). Without a basis a Strong entity is one source's word and is not called confirmed.
	Basis string `json:"basis,omitempty"`
}

// Finding is one piece of intelligence (or one failed/negative check) emitted
// by a scanner module.
type Finding struct {
	Module      string            `json:"module"`
	Source      string            `json:"source"`
	Category    string            `json:"category,omitempty"`
	URL         string            `json:"url,omitempty"`
	Status      Status            `json:"status"`
	Confidence  float64           `json:"confidence"`            // how sure it is that the thing exists (the page, the record)
	Attribution *float64          `json:"attribution,omitempty"` // for a finding that implies a person: how well that person matches the subject (the resolved person's score); nil = not linked to any resolved person
	Details     map[string]string `json:"details,omitempty"`
	Entities    []Entity          `json:"entities,omitempty"`
	Record      *Record           `json:"record,omitempty"` // set when the finding describes a person profile
	Posts       []Post            `json:"posts,omitempty"`  // public posts copied by the posts collectors (moved to Report.Posts)
	PostSource  *PostSource       `json:"post_source,omitempty"`
	Evidence    []Evidence        `json:"evidence,omitempty"` // the pages this finding was read from (a module sets it; the engine moves it to Report.Evidence)
	EvidenceIDs []string          `json:"evidence_ids,omitempty"`
	Via         string            `json:"via,omitempty"` // set when found by following another finding, e.g. "email:a@b.c"
	Timestamp   time.Time         `json:"timestamp"`
}

// ModuleRun summarises the execution of one scanner.
type ModuleRun struct {
	Name       string `json:"name"`
	Via        string `json:"via,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Checked    int    `json:"checked"`
	Found      int    `json:"found"`
	Errors     int    `json:"errors"`
	Error      string `json:"error,omitempty"`
	// Early counts the reads of an enricher that started while the first pass was still running (early enrichment).
	Early int `json:"early,omitempty"`
	// StartedAt is when the collector started, so a run can be drawn on a time axis (cases saved before it was recorded leave it empty).
	StartedAt time.Time `json:"started_at,omitzero"`
	// Sites lists, for a collector that checks many sites one by one (social), when each check started and how it ended. It is
	// measured while checking, so it costs no extra request; it is empty for every other collector.
	Sites []SiteTime `json:"sites,omitempty"`
}

// SiteTime is one site check of a collector: when it started, how long it took and how it ended. The keys are short because a
// username scan has thousands of them.
type SiteTime struct {
	Site    string `json:"s"`           // the site's name
	User    string `json:"u,omitempty"` // the username asked for, when the collector checked more than one
	StartMS int64  `json:"t"`           // milliseconds after the collector's StartedAt
	MS      int64  `json:"d"`           // how long the check took, in milliseconds
	Outcome string `json:"o"`           // ok | slow | blocked | error | timeout
	Hit     bool   `json:"h,omitempty"` // the account was found
	Retry   bool   `json:"r,omitempty"` // a check of the second pass (a transient failure asked again)
}

// Outcomes of a timed site check.
const (
	OutcomeOK      = "ok"
	OutcomeSlow    = "slow"
	OutcomeBlocked = "blocked"
	OutcomeError   = "error"
	OutcomeTimeout = "timeout"
)

// Phase is one stage of a run on the time axis: the first pass, a round of following leads, the enrichers, the analysis.
type Phase struct {
	Name  string    `json:"name"`            // first pass | round | enrich | analysis
	Round int       `json:"round,omitempty"` // for a round: its number (1, 2…)
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// Report is the complete result of one engine run.
type Report struct {
	Tool        string      `json:"tool"`
	Version     string      `json:"version"`
	Target      Target      `json:"target"`
	StartedAt   time.Time   `json:"started_at"`
	FinishedAt  time.Time   `json:"finished_at"`
	Interrupted bool        `json:"interrupted,omitempty"`
	Modules     []ModuleRun `json:"modules"`
	Skipped     []string    `json:"skipped,omitempty"`
	Entities    []Entity    `json:"entities,omitempty"`
	Findings    []Finding   `json:"findings"`

	// Failures lists checks that could not be completed (blocked, timed out,
	// service offline). They are coverage gaps: a missing result is not proof
	// that nothing exists.
	Identities   []Identity        `json:"identities,omitempty"`      // resolved people, best match first
	Ambiguity    string            `json:"ambiguity,omitempty"`       // set when several people plausibly match
	Splits       []Split           `json:"identity_splits,omitempty"` // merges the operator undid
	Photos       []Photo           `json:"photos,omitempty"`
	Timeline     []TimelineEvent   `json:"timeline,omitempty"`
	Notes        map[string]string `json:"notes,omitempty"` // analyst notes keyed by what they are about
	Geo          *GeoSummary       `json:"geo,omitempty"`   // where the subject probably is, with evidence
	ManualLeads  []Lead            `json:"manual_leads,omitempty"`
	Failures     []Failure         `json:"failures,omitempty"`
	TLSHosts     []TLSHost         `json:"tls_hosts,omitempty"` // the hosts that failed certificate verification most often, each diagnosed once (never read over a relaxed connection)
	Coverage     *Coverage         `json:"coverage,omitempty"`  // how many checks gave no answer, split into by-design walls, dead definitions and real failures
	ToolRuns     []ToolRun         `json:"tool_runs,omitempty"` // the complete, unparsed output of every external tool and raw check list
	Settings     map[string]string `json:"settings,omitempty"`  // how the run was configured, for reproducibility
	Integrity    *Integrity        `json:"integrity,omitempty"`
	Insights     *Insights         `json:"insights,omitempty"`     // conclusions derived from the evidence by fixed rules
	Posts        []Post            `json:"posts,omitempty"`        // public posts and other items copied from accounts the operator opted in
	Accounts     []Account         `json:"accounts,omitempty"`     // one entry per public account ARGUS read, with everything it gathered
	Correlations []Correlation     `json:"correlations,omitempty"` // which accounts may be one person's, with weighted reasons
	Relations    []Relation        `json:"relations,omitempty"`    // who mentions, replies to, forwards or links to whom
	Evidence     []Evidence        `json:"evidence,omitempty"`     // every page fetched: when, status, access result, hash
	PostSources  []PostSource      `json:"post_sources,omitempty"`
	Dossiers     []Dossier         `json:"dossiers,omitempty"`      // one merged, sourced fact list per resolved person (a view, no new information)
	Decisions    []Decision        `json:"decisions,omitempty"`     // the analyst's own verdicts on open questions (confirm, reject, keep apart); never used for scoring
	Hypotheses   []Hypothesis      `json:"hypotheses,omitempty"`    // the analyst's own working claims, each with evidence for and against
	Offers       []Offer           `json:"offers,omitempty"`        // leads found but not followed, each with a reason and the collector that would follow it
	Wrapped      *WrappedSummary   `json:"wrapped,omitempty"`       // how many username hits reported by outside tools ARGUS checked itself
	Inferences   []Inference       `json:"inferences,omitempty"`    // conclusions drawn from the evidence, each with its evidence ids and confidence
	Discovery    *Discovery        `json:"discovery,omitempty"`     // the log of the automatic discovery rounds: what was followed, held back, and why the run stopped
	HostThrottle []HostThrottle    `json:"host_throttle,omitempty"` // hosts that asked to be slowed down, and how the spacing answered (see hostthrottle.go)
	Phases       []Phase           `json:"phases,omitempty"`        // when each stage of the run started and ended (the run timeline)
	Analysis     *Analysis         `json:"analysis,omitempty"`      // near-miss ledger, contradictions and case health (set by insights.Build)
	InfraLinks   []InfraLink       `json:"infra_links,omitempty"`   // relations between domains and other assets with the shared value, a grade and a caveat (see infra.go)
}

// Discovery is the complete record of the automatic following of leads. Every decision is a step with its reason, so the way from
// the typed input to each discovered entity can be read back.
type Discovery struct {
	Mode      string          `json:"mode"`                // "fixed" (a set number of rounds) or "adaptive" (rounds continue while they keep producing evidence)
	MaxDepth  int             `json:"max_depth"`           // the most rounds this run could take
	Rounds    int             `json:"rounds"`              // rounds actually run
	Budget    string          `json:"budget,omitempty"`    // time allowed for the following phase, if one was set
	Stopped   string          `json:"stopped,omitempty"`   // why the following ended
	Followed  int             `json:"followed"`            // leads followed
	Skipped   int             `json:"skipped,omitempty"`   // leads never followed because they are not a person's own choice (a generated handle)
	Held      int             `json:"held"`                // leads kept for the operator's approval
	NewEntity int             `json:"new_entities"`        // entities first found by the following rounds
	Early     int             `json:"early,omitempty"`     // leads followed while the first pass still ran (round 0)
	Retracted int             `json:"retracted,omitempty"` // of those, leads the full first pass tied to another candidate: kept apart and offered
	Steps     []DiscoveryStep `json:"steps,omitempty"`
}

// DiscoveryStep is one decision of the discovery engine.
type DiscoveryStep struct {
	Round    int       `json:"round"`
	Action   string    `json:"action"`          // followed | held | skipped | stopped | retracted (followed early, then kept apart) | enriched (accounts read early)
	Early    bool      `json:"early,omitempty"` // decided while the first pass still ran
	Type     string    `json:"type,omitempty"`  // entity type
	Value    string    `json:"value,omitempty"`
	Source   string    `json:"source,omitempty"` // where the lead came from
	Trust    string    `json:"trust,omitempty"`  // confirmed (a strong identifier) | lead (plausible, not confirmed)
	Reason   string    `json:"reason"`
	Findings int       `json:"findings,omitempty"` // results this step produced (followed steps)
	Entities int       `json:"entities,omitempty"` // entities this step added that were not known before
	Context  []string  `json:"context,omitempty"`  // for a name followed as a lead: what was sent along to tell people of that name apart
	At       time.Time `json:"at,omitzero"`        // when the step was taken (for a followed lead: when its collectors started)
}

// Inference is a conclusion the engine draws from what the run collected, with the evidence behind it. It is a reading of the
// evidence, never a verdict: similarity is not proof of identity.
type Inference struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"` // same-owner | employer-domain | name-on-platforms
	Statement  string   `json:"statement"`
	Confidence float64  `json:"confidence"`         // 0-1, capped below certainty
	Evidence   []string `json:"evidence,omitempty"` // evidence ids (e1...) of the findings it rests on
	Basis      []string `json:"basis,omitempty"`    // the sources it rests on, in words
	Caveat     string   `json:"caveat"`
}

// Offer is a lead the run found and did not follow: the collector that would follow it was not chosen, or several people
// plausibly match. The operator can follow it with one click; nothing is sent before they agree.
type Offer struct {
	Type      string `json:"type"`      // entity type: domain, email, ip, username
	Value     string `json:"value"`     // the lead itself
	Why       string `json:"why"`       // why it was not followed
	Collector string `json:"collector"` // the collector that would follow it
	Source    string `json:"source,omitempty"`
}

// Hypothesis is a claim the analyst is testing ("these two accounts are one person"). ARGUS never scores it: the board only keeps the
// reasoning next to the evidence so it can be reviewed and shared.
type Hypothesis struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Status   string     `json:"status"` // open | supported | refuted
	Evidence []HypProof `json:"evidence,omitempty"`
}

// HypProof is one piece of evidence the analyst attached to a hypothesis.
type HypProof struct {
	Side string `json:"side"`          // for | against
	Text string `json:"text"`          // what it shows, in the analyst's words
	Ref  string `json:"ref,omitempty"` // a finding or account address, or an evidence id
}

// ToolRun is the complete, unfiltered output of one external tool run (or the
// full table of a built-in check). Parsers turn output into findings, but the
// raw text is always kept so nothing a tool printed is ever lost.
type ToolRun struct {
	Tool      string `json:"tool"`
	Command   string `json:"command,omitempty"`
	Output    string `json:"output"`
	Stderr    string `json:"stderr,omitempty"`
	Error     string `json:"error,omitempty"`
	Via       string `json:"via,omitempty"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated,omitempty"` // the tool printed more than the capture limit
	Millis    int64  `json:"duration_ms,omitempty"`
}

// Failure is one check that did not complete.
type Failure struct {
	Module string `json:"module"`
	Source string `json:"source"`
	Error  string `json:"error"`
	Via    string `json:"via,omitempty"`
	URL    string `json:"url,omitempty"`    // the address that was asked, when the collector knew it (the host behind a certificate error)
	Cause  string `json:"cause,omitempty"`  // what stopped the check (see CauseOf), so gaps can be grouped and the transient ones retried
	Detail string `json:"detail,omitempty"` // a finer reason where one is known (for a TLS error: expired, wrong name, untrusted chain…)
}

// TLSHost is one host whose certificate was refused, with the diagnosis of why (see package tlsdiag).
type TLSHost struct {
	Host   string `json:"host"`
	Count  int    `json:"count"` // failed checks that named this host
	Class  string `json:"class"` // server_misconfigured | self_signed | untrusted_chain | expired | wrong_name | verifies | unreachable | other
	Detail string `json:"detail"`
	Issuer string `json:"issuer,omitempty"`
}

// Coverage counts how many checks ended without an answer, and why, so a wall the site put up on purpose is not mixed with a failure.
type Coverage struct {
	Checks   int            `json:"checks"`
	Failed   int            `json:"failed"`    // every check that gave no answer
	ByDesign int            `json:"by_design"` // the site refuses automated readers (bot check, sign-in wall, 403): not readable without evading it
	Dead     int            `json:"dead"`      // definitions whose site no longer exists
	Real     int            `json:"real"`      // timeouts, DNS trouble, certificate errors, 429/5xx, dropped connections: worth another try or a look
	Causes   map[string]int `json:"causes,omitempty"`
}

// ByDesign reports whether a cause is the site refusing automated readers. ARGUS never gets past these.
func ByDesign(cause string) bool {
	return cause == CauseBotCheck || cause == CauseSignIn || cause == CauseForbidden
}

// CoverageOf summarises a report's failures against the number of checks made.
func CoverageOf(checks int, fails []Failure) Coverage {
	c := Coverage{Checks: checks, Failed: len(fails), Causes: map[string]int{}}
	for _, f := range fails {
		cause := f.Cause
		if cause == "" {
			cause = CauseOf(f.Error)
		}
		c.Causes[cause]++
		switch {
		case cause == CauseDead:
			c.Dead++
		case ByDesign(cause):
			c.ByDesign++
		default:
			c.Real++
		}
	}
	return c
}

// TLSDetail names what is wrong with a certificate error, from Go's error text. ARGUS never turns verification off to get past it.
func TLSDetail(err string) string {
	e := strings.ToLower(err)
	switch {
	case strings.Contains(e, "certificate has expired") || strings.Contains(e, "not yet valid"):
		return "the certificate has expired"
	case strings.Contains(e, "certificate is valid for") || strings.Contains(e, "doesn't match") || strings.Contains(e, "not valid for"):
		return "the certificate is for another name"
	case strings.Contains(e, "unknown authority") || strings.Contains(e, "unable to get local issuer"):
		return "the certificate chain is not trusted (often a server that does not send its intermediate certificate, which browsers repair and Go does not)"
	case strings.Contains(e, "self-signed") || strings.Contains(e, "self signed"):
		return "the certificate is self-signed"
	case strings.Contains(e, "protocol version") || strings.Contains(e, "handshake failure") || strings.Contains(e, "no cipher") || strings.Contains(e, "alert"):
		return "the server only speaks an old or unusual TLS version"
	}
	return ""
}

// Causes a check can fail for. Transient ones are worth retrying; the others are the site's answer.
const (
	CauseTimeout     = "timeout"
	CauseDNS         = "dns"
	CauseTLS         = "tls"
	CauseConnection  = "connection"
	CauseRateLimited = "rate_limited"
	CauseForbidden   = "forbidden"
	CauseServer      = "server_error"
	CauseBotCheck    = "bot_check"
	CauseSignIn      = "sign_in"
	CauseRetryBudget = "retry_budget"    // the second pass ran out of its time limit before this check could be repeated
	CauseDead        = "dead_definition" // the site's domain no longer exists (confirmed by repeated DNS answers)
	CauseOther       = "other"
)

// CauseOf names why a check failed from the error text a module recorded.
func CauseOf(err string) string {
	e := strings.ToLower(err)
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(e, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("retry budget exhausted"):
		return CauseRetryBudget
	case has("dead definition"):
		return CauseDead
	case has("sign-in", "sign in", "without an account", "login required"):
		return CauseSignIn
	case has("bot check", "captcha", "challenge", "cloudflare", "access denied by"):
		return CauseBotCheck
	case has("too many requests", "rate limit", "rate-limit", "ratelimit", "429"):
		return CauseRateLimited
	case has("no such host", "dns", "lookup "):
		return CauseDNS
	case has("x509", "tls handshake", "tls:", "certificate"):
		return CauseTLS
	case has("timeout", "timed out", "deadline exceeded", "context deadline"):
		return CauseTimeout
	case has("connection refused", "connection reset", "eof", "broken pipe", "unreachable", "could not be reached", "connection"):
		return CauseConnection
	case has("http 5", "status 5", "502", "503", "504", "server error"):
		return CauseServer
	case has("blocked", "forbidden", "refused", "http 400", "http 401", "http 403", "http 451", "403"):
		return CauseForbidden
	}
	return CauseOther
}

// Transient reports whether a cause usually passes by itself, so trying again later is reasonable.
// A bot check or a sign-in wall is never retried: ARGUS does not get past them.
func Transient(cause string) bool {
	switch cause {
	case CauseTimeout, CauseDNS, CauseConnection, CauseRateLimited, CauseServer, CauseRetryBudget:
		return true
	}
	return false
}

// Integrity lets a report be verified later: Digest is the SHA-256 of the
// canonical JSON of the target, entities and findings.
type Integrity struct {
	Algorithm string `json:"algorithm"`
	Digest    string `json:"digest"`
	Findings  int    `json:"findings"`
	Entities  int    `json:"entities"`
}

// Hits returns only the positive findings.
func (r *Report) Hits() []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Status == StatusFound || f.Status == StatusUncertain {
			out = append(out, f)
		}
	}
	return out
}

// Photo is a downloaded profile picture with fingerprints. Photos whose
// perceptual hashes match share a Group number (> 0): the same picture is used
// in several places, which is strong evidence that the accounts belong together.
type Photo struct {
	URL         string            `json:"url"`
	Sources     []string          `json:"sources"`
	ContentType string            `json:"content_type,omitempty"`
	Bytes       int               `json:"bytes"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	SHA256      string            `json:"sha256"`
	DHash       string            `json:"dhash,omitempty"`
	GPS         string            `json:"gps,omitempty"`    // "lat,lon" read from the file's EXIF
	Taken       string            `json:"taken,omitempty"`  // EXIF capture time
	Camera      string            `json:"camera,omitempty"` // EXIF make and model
	Meta        map[string]string `json:"meta,omitempty"`   // extra tags read with exiftool (software, author, serial numbers…)
	Group       int               `json:"group,omitempty"`
	Error       string            `json:"error,omitempty"`
	Brand       string            `json:"brand,omitempty"` // why this is site artwork or a shared default, not a person's picture; such a picture is never compared or grouped
}

// Lead is a manual follow-up: a source that cannot be queried automatically
// (login, CAPTCHA, paid) but is worth opening by hand for this identifier.
type Lead struct {
	Group string `json:"group"` // identifier type it applies to
	Label string `json:"label"`
	URL   string `json:"url"`
	Why   string `json:"why"`
}

// GeoPoint is one piece of location evidence, geocoded.
type GeoPoint struct {
	Label       string   `json:"label"`   // text as found, e.g. "Cairo, Egypt"
	Kind        string   `json:"kind"`    // self-declared | organisation | ip | phone | exif | activity | given
	Sources     []string `json:"sources"` // where it was stated
	Lat         float64  `json:"lat"`
	Lon         float64  `json:"lon"`
	Place       string   `json:"place,omitempty"` // geocoder's canonical name
	City        string   `json:"city,omitempty"`
	Region      string   `json:"region,omitempty"`
	Country     string   `json:"country,omitempty"`
	CountryCode string   `json:"country_code,omitempty"`
	Precision   string   `json:"precision"` // exact | city | region | country
	Weight      float64  `json:"weight"`    // how much this kind of evidence is trusted
}

// GeoCluster groups evidence that points to the same place.
type GeoCluster struct {
	Label       string   `json:"label"`
	Lat         float64  `json:"lat"`
	Lon         float64  `json:"lon"`
	Country     string   `json:"country,omitempty"`
	CountryCode string   `json:"country_code,omitempty"`
	Score       float64  `json:"score"`  // 0-1, noisy-OR of its evidence weights
	Kinds       []string `json:"kinds"`  // evidence types that support it
	Points      []int    `json:"points"` // indexes into GeoSummary.Points
}

// TZEstimate is a timezone guessed from when the subject is active online.
type TZEstimate struct {
	Offset     float64    `json:"utc_offset"`
	Label      string     `json:"label"`              // "UTC+02:00": the offset if the person sleeps around 03:30 local
	Lo         float64    `json:"range_lo,omitempty"` // offsets that fit a sleep centred between 02:00 and 08:00 local
	Hi         float64    `json:"range_hi,omitempty"`
	Range      string     `json:"range,omitempty"`     // "UTC-03:00 to UTC+02:00"
	QuietUTC   string     `json:"quiet_utc,omitempty"` // the quietest 7 hours in UTC, e.g. "02:00-09:00"
	Fit        string     `json:"fit,omitempty"`       // how the range compares with the location evidence
	Confidence float64    `json:"confidence"`
	Events     int        `json:"events"`
	ActiveDays int        `json:"active_days,omitempty"` // distinct days with activity behind the estimate
	SpanDays   int        `json:"span_days,omitempty"`   // days from the first to the last event
	Hours      [24]int    `json:"hours_utc"`             // activity histogram by UTC hour
	Grid       [7][24]int `json:"grid_utc"`              // weekday (Mon=0) x UTC hour
	Regions    []string   `json:"regions,omitempty"`
	Sources    []string   `json:"sources,omitempty"`
	Wide       bool       `json:"wide,omitempty"`   // the range is wider than 3 hours: no single offset is stated as the time zone
	Narrow     string     `json:"narrow,omitempty"` // what would narrow it
}

// MaxPointRange is the widest range (hours, Hi minus Lo) for which one offset may be named as the time zone.
const MaxPointRange = 3.0

// Shown is how the estimate is named in a headline, a finding or an export: the single offset only when the range is narrow,
// otherwise the range. The midpoint of a wide range is an arbitrary pick, never a statement.
func (t TZEstimate) Shown() string {
	if t.Wide && t.Range != "" {
		return t.Range
	}
	return t.Label
}

// GeoSummary is the location analysis of a report.
type GeoSummary struct {
	Points    []GeoPoint   `json:"points"`
	Clusters  []GeoCluster `json:"clusters"`
	Consensus string       `json:"consensus,omitempty"` // best-supported place
	Conflict  string       `json:"conflict,omitempty"`  // set when evidence disagrees
	Given     string       `json:"given,omitempty"`     // the location the operator supplied
	GivenFit  string       `json:"given_fit,omitempty"` // agrees | differs | unknown
	TZ        *TZEstimate  `json:"timezone,omitempty"`
	TZNote    string       `json:"timezone_note,omitempty"`   // why no timezone was estimated (the sample was too small)
	CommitTZ  *CommitTZ    `json:"commit_timezone,omitempty"` // the UTC offset recorded in the subject's own commits: a clock setting, not a place
	Notes     []string     `json:"notes,omitempty"`
}

// CommitTZ is the local UTC offset a git client wrote into the author dates of the account's own public commits.
type CommitTZ struct {
	Label      string         `json:"label"`   // "UTC+02:00" when one offset is chosen (Point), else a description of the mix
	Offset     float64        `json:"offset"`  // hours; meaningful only when Point
	Share      float64        `json:"share"`   // of the commits read, for the chosen offset
	Commits    int            `json:"commits"` // read
	Detail     string         `json:"detail"`  // every offset seen, with counts
	Fit        string         `json:"fit,omitempty"`
	Sources    []string       `json:"sources,omitempty"`
	Point      bool           `json:"point"`              // one offset is stated; false when the commits disagree with the activity range or with each other
	Confidence float64        `json:"confidence"`         // raised when the offset lies inside the activity range, lowered when every offset lies outside it
	Distinct   int            `json:"distinct,omitempty"` // how many different offsets the commits carry
	Offsets    []CommitOffset `json:"offsets,omitempty"`  // every offset with its count and share
	Conflict   string         `json:"conflict,omitempty"` // when the commits and the activity hours disagree: the possible explanations, not a verdict
}

// CommitOffset is one UTC offset seen in commit author dates.
type CommitOffset struct {
	Label   string  `json:"label"`
	Offset  float64 `json:"offset"`
	Commits int     `json:"commits"`
	Share   float64 `json:"share"`
	Inside  bool    `json:"inside,omitempty"` // lies inside the range the activity hours allow
}

// TimelineEvent is one dated fact.
type TimelineEvent struct {
	Date   string `json:"date"` // YYYY-MM-DD
	Event  string `json:"event"`
	Source string `json:"source"`
	URL    string `json:"url,omitempty"`
}

// WrappedSummary counts the username hits that outside tools (sherlock, maigret…) reported and what ARGUS's own check said about them.
// An unverified hit is a tool claim: capped at 45% and followed nowhere.
type WrappedSummary struct {
	Hits       int `json:"hits"`
	Verified   int `json:"verified"`
	Unverified int `json:"unverified"`
	Sensitive  int `json:"sensitive"` // hits on adult, dating, medical or political sites; hidden from account lists unless verified
}

// DetailKeptApart marks a finding of a lead that turned out to belong to another candidate: it stays listed, and no person is built from it.
const DetailKeptApart = "kept apart"
