// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package company

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// gleif queries the Global LEI Foundation registry: official legal-entity
// records (legal name, registered and headquarters address, jurisdiction,
// legal form, status, registration dates). Only entities that actually
// contain the company's name tokens are reported.
func gleif(ctx context.Context, c *httpx.Client, name string, tokens []string, emit func(models.Finding)) {
	var r struct {
		Meta struct {
			Pagination struct {
				Total int `json:"total"`
			} `json:"pagination"`
		} `json:"meta"`
		Data []struct {
			Attributes struct {
				LEI    string `json:"lei"`
				Entity struct {
					LegalName struct {
						Name string `json:"name"`
					} `json:"legalName"`
					LegalAddress gleifAddr `json:"legalAddress"`
					HQAddress    gleifAddr `json:"headquartersAddress"`
					Jurisdiction string    `json:"jurisdiction"`
					Category     string    `json:"category"`
					Status       string    `json:"status"`
					CreationDate string    `json:"creationDate"`
					RegisteredAs string    `json:"registeredAs"`
					LegalForm    struct {
						Other string `json:"other"`
						ID    string `json:"id"`
					} `json:"legalForm"`
					OtherNames []struct {
						Name string `json:"name"`
					} `json:"otherNames"`
				} `json:"entity"`
			} `json:"attributes"`
		} `json:"data"`
	}
	u := gleifBase + "/lei-records?page%5Bsize%5D=8&filter%5Bfulltext%5D=" + url.QueryEscape(name)
	if !util.GetJSON(ctx, c, u, &r) {
		return
	}
	emitted := 0
	for _, rec := range r.Data {
		e := rec.Attributes.Entity
		legal := e.LegalName.Name
		low := strings.ToLower(legal)
		match := len(tokens) > 0
		for _, t := range tokens {
			if !strings.Contains(low, t) {
				match = false
			}
		}
		if !match || emitted >= 5 {
			continue
		}
		emitted++
		d := map[string]string{"LEI": rec.Attributes.LEI, "legal name": legal, "status": e.Status}
		util.Put(d, "jurisdiction", e.Jurisdiction)
		util.Put(d, "category", e.Category)
		util.Put(d, "legal form", strings.TrimSpace(e.LegalForm.Other+" "+e.LegalForm.ID))
		util.Put(d, "registered as (local ID)", e.RegisteredAs)
		util.Put(d, "legal address", e.LegalAddress.String())
		util.Put(d, "headquarters", e.HQAddress.String())
		util.Put(d, "created", e.CreationDate)
		var others []string
		for _, o := range e.OtherNames {
			others = append(others, o.Name)
		}
		util.Put(d, "other names", strings.Join(others, ", "))
		d["note"] = "official GLEIF record; several legal entities can share a brand name"
		var ents []models.Entity
		if loc := e.HQAddress.short(); loc != "" {
			ents = append(ents, models.Entity{Type: models.EntLocation, Value: loc})
		}
		emit(fnd("Legal entity: "+legal, "registry", "https://search.gleif.org/#/record/"+rec.Attributes.LEI, 0.8, d, ents...))
		if emitted <= 2 {
			gleifOwnership(ctx, c, rec.Attributes.LEI, legal, emit)
		}
	}
	if emitted == 0 && r.Meta.Pagination.Total > 0 {
		emit(fnd("GLEIF registry", "registry", "", 0.3, map[string]string{
			"results": strconv.Itoa(r.Meta.Pagination.Total),
			"note":    "records exist but none contain every word of the name; try the exact legal name"}))
	}
}

type gleifAddr struct {
	AddressLines []string `json:"addressLines"`
	City         string   `json:"city"`
	Region       string   `json:"region"`
	Country      string   `json:"country"`
	PostalCode   string   `json:"postalCode"`
}

func (a gleifAddr) String() string {
	parts := append([]string(nil), a.AddressLines...)
	for _, p := range []string{a.City, a.Region, a.PostalCode, a.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

func (a gleifAddr) short() string {
	var parts []string
	for _, p := range []string{a.City, a.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// gleifBase is the GLEIF API root; tests replace it.
var gleifBase = "https://api.gleif.org/api/v1"

type gleifRel struct {
	Data json.RawMessage `json:"data"`
}

// gleifNames reads the legal names (and LEIs) from a relationship answer, which is one record or a list of records.
func gleifNames(raw json.RawMessage) (names, leis []string) {
	type rec struct {
		Attributes struct {
			LEI    string `json:"lei"`
			Entity struct {
				LegalName struct {
					Name string `json:"name"`
				} `json:"legalName"`
			} `json:"entity"`
		} `json:"attributes"`
	}
	var many []rec
	var one rec
	if json.Unmarshal(raw, &many) != nil {
		if json.Unmarshal(raw, &one) != nil {
			return nil, nil
		}
		many = []rec{one}
	}
	for _, r := range many {
		if n := r.Attributes.Entity.LegalName.Name; n != "" {
			names, leis = append(names, n), append(leis, r.Attributes.LEI)
		}
	}
	return names, leis
}

// gleifOwnership asks the registry who owns a legal entity and what it owns: the direct parent, the ultimate parent and up to ten
// direct subsidiaries. These are the accounting-consolidation relationships companies report to the LEI system, not a full
// shareholder register; a missing parent may mean "none reported" or "exception declared".
func gleifOwnership(ctx context.Context, c *httpx.Client, lei, legal string, emit func(models.Finding)) {
	for _, rel := range []struct{ path, label string }{
		{"direct-parent", "Direct parent"}, {"ultimate-parent", "Ultimate parent"}, {"direct-children?page%5Bsize%5D=10", "Direct subsidiaries"},
	} {
		var r gleifRel
		if !util.GetJSON(ctx, c, gleifBase+"/lei-records/"+url.PathEscape(lei)+"/"+rel.path, &r) {
			continue
		}
		names, _ := gleifNames(r.Data)
		if len(names) == 0 {
			continue
		}
		d := map[string]string{"entity": legal, "LEI": lei, "relationship": rel.label, "names": strings.Join(names, "\n"),
			"note": "from the company's own LEI filing (accounting consolidation), not a full shareholder register"}
		var ents []models.Entity
		for _, n := range names {
			ents = append(ents, models.Entity{Type: models.EntOrg, Value: n})
		}
		emit(fnd(rel.label+" of "+legal, "registry", "https://search.gleif.org/#/record/"+lei, 0.75, d, ents...))
	}
}
