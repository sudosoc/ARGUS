// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package keyoxide

import (
	"context"
	"strings"
	"sync"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// IDKind is the identifier a two-way proof puts on the claimed account's record, so the accounts one key proves are tied
// together by the identity and correlation stages (an identifier both records carry).
const IDKind = "openpgp key"

// Holder is the key or signature profile that makes the claims.
type Holder struct {
	Kind  string // "OpenPGP key" or "signature profile"
	ID    string // the fingerprint (upper-case hex) or the aspe: address
	From  string // where it was read, in words
	Bound bool   // the key or profile is tied to the person searched for (an address-checked key directory, the account's own key list)
	Why   string // why it is, or is not, tied to the person
}

// Proof is the string a claimed account must show for this holder.
func (h Holder) Proof() string {
	if strings.HasPrefix(strings.ToLower(h.ID), "aspe:") {
		return h.ID
	}
	return Token(h.ID)
}

// MaxClaims is how many claims of one key or profile are checked.
const MaxClaims = 20

// CheckAll checks the claims (at most MaxClaims), four at a time, and returns them in the order given. It starts its own
// goroutines rather than using the shared pool, because it is called from inside pool tasks.
func CheckAll(ctx context.Context, c *httpx.Client, uris []string, proof string) []Claim {
	if len(uris) > MaxClaims {
		uris = uris[:MaxClaims]
	}
	out := make([]Claim, len(uris))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, u := range uris {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if ctx.Err() != nil {
				out[i] = Claim{URI: u, Status: Unchecked, How: "the run was stopped before it was checked"}
				return
			}
			out[i] = Check(ctx, c, u, proof)
		}()
	}
	wg.Wait()
	return out
}

// Finding turns one checked claim into a finding. A two-way proof from a key or profile tied to the person is owner-stated
// evidence: its account, handle or domain is a strong lead with a Basis, and the account record carries the key, so every
// account the same key proves is linked to the others. Anything less stays a claim: listed, never strong.
func Finding(h Holder, cl Claim) models.Finding {
	what := cl.Service
	if cl.Handle != "" {
		what += " @" + cl.Handle
	} else if cl.Domain != "" {
		what += " " + cl.Domain
	} else if cl.Profile != "" {
		what += " " + cl.Profile
	}
	d := map[string]string{
		"claim":        cl.URI,
		"claimed by":   h.Kind + " " + h.ID,
		"read from":    h.From,
		"proof":        cl.Status,
		"proof detail": cl.How,
	}
	if cl.Checked != "" {
		d["checked at"] = cl.Checked
	}
	if h.Why != "" {
		d["holder"] = h.Why
	}
	f := models.Finding{Source: "Keyoxide claim: " + what, Category: "identity-proof", URL: cl.Profile, Details: d}
	if f.URL == "" && cl.Domain != "" {
		f.URL = "https://" + cl.Domain
	}
	switch cl.Status {
	case Verified:
		f.Status, f.Confidence = models.StatusFound, 0.95
		d["note"] = "a two-way proof: the " + h.Kind + " names this account and the account shows the " + h.Kind + " back; it is the owner's own statement"
		if !h.Bound {
			f.Confidence = 0.6
			d["note"] = "a two-way proof between the " + h.Kind + " and this account, but the " + h.Kind + " itself is not tied to the person searched for (" + h.Why + "): it shows who holds the key, not that it is this person"
		}
	case Shown:
		f.Status, f.Confidence = models.StatusUncertain, 0.5
		d["note"] = "the claimed page shows the " + h.Kind + ", but it is not a field only the account's owner can edit: a claim, not a proof"
	case NotShown:
		f.Status, f.Confidence = models.StatusUncertain, 0.3
		d["note"] = "a one-way claim: the claimed account does not show the " + h.Kind + " back, so anyone could have written it"
	default:
		f.Status, f.Confidence = models.StatusUncertain, 0.4
		d["note"] = "a one-way claim that could not be checked with a public request; treat it as the key holder's word only"
	}
	strong := cl.Status == Verified && h.Bound
	basis := ""
	if strong {
		basis = "two-way Keyoxide proof (" + h.Kind + " " + short(h.ID) + " ↔ " + cl.URI + ")"
	}
	ent := func(typ, v string) models.Entity {
		return models.Entity{Type: typ, Value: v, Strong: strong, Basis: basis}
	}
	if cl.Profile != "" && cl.Service != "Web" {
		f.Entities = append(f.Entities, ent(models.EntURL, cl.Profile))
	} else if cl.Profile != "" {
		f.Entities = append(f.Entities, models.Entity{Type: models.EntURL, Value: cl.Profile}) // a page is never more than a link
	}
	if cl.Domain != "" {
		f.Entities = append(f.Entities, ent(models.EntDomain, cl.Domain))
	}
	if cl.Handle != "" && cl.Platform != "" {
		name, _, _ := strings.Cut(cl.Handle, "@")
		if strong && len(name) >= 3 {
			f.Entities = append(f.Entities, ent(models.EntUsername, name))
		}
		if cl.Status == Verified {
			// The key is on the record even when the key is not tied to the person searched for: two accounts that prove the
			// same key have the same holder, whoever that is.
			f.Record = &models.Record{Platform: cl.Platform, URL: cl.Profile, Usernames: []string{strings.ToLower(cl.Platform) + ":" + cl.Handle}, Self: true,
				IDs: map[string]string{IDKind: h.ID}}
			d["account"] = cl.Handle
		}
	}
	return f
}

// Summary is one line per claim for the holder's own finding: what it claims and what the check showed.
func Summary(cls []Claim) string {
	var lines []string
	for _, c := range cls {
		lines = append(lines, c.URI+" ("+c.Status+")")
	}
	return strings.Join(lines, "; ")
}

func short(id string) string {
	if len(id) > 16 && !strings.HasPrefix(strings.ToLower(id), "aspe:") {
		return id[len(id)-16:]
	}
	return id
}
