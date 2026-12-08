// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"net/http"
	"sort"

	"github.com/sudosoc/argus/internal/doctor"
	"github.com/sudosoc/argus/internal/modules/keyed"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/settings"
)

// capability is one collector as the Capabilities page shows it: generated from the registry, so it cannot drift from what runs.
type capability struct {
	Name     string     `json:"name"`
	Label    string     `json:"label"`
	Group    string     `json:"group"`
	Question string     `json:"question"`
	Needs    []string   `json:"needs"`         // the inputs it reads (name, username, e-mail…)
	SendsTo  string     `json:"sends_to"`      // where the details go ("" = nowhere)
	Weight   string     `json:"weight"`        // light | medium | heavy
	Requests string     `json:"requests"`      // rough number of requests, from the weight
	Optional bool       `json:"optional"`      // opt-in: copies content, off unless ticked
	Key      string     `json:"key,omitempty"` // name of an optional, user-supplied key that widens it (never required)
	KeyNote  string     `json:"key_note,omitempty"`
	Tools    []string   `json:"tools,omitempty"`   // programs it can use
	Missing  []string   `json:"missing,omitempty"` // of those, the ones not installed here
	Status   string     `json:"status"`            // ready | partial | missing
	Keyed    []keyState `json:"keyed,omitempty"`   // for the keyed collector: one row per service and whether its key is saved and switched on
}

type keyState struct {
	Provider string `json:"provider"`
	Label    string `json:"label"`
	State    string `json:"state"` // no key | saved, off | on
}

var requestRange = map[string]string{"light": "1 to 10", "medium": "10 to 100", "heavy": "100 or more"}

func (s *Server) capabilities() []capability {
	have := map[string]bool{}
	for _, r := range doctor.Check(doctor.LookPath) {
		have[r.Name] = r.Path != ""
	}
	order := map[string]int{}
	for i, g := range plan.Groups {
		order[g] = i
	}
	var out []capability
	for _, m := range s.modules {
		meta, cat := plan.Of(m.Name), plan.CatalogOf(m.Name)
		c := capability{Name: m.Name, Label: cat.Label, Group: cat.Group, Question: meta.Question, Needs: meta.Uses, SendsTo: meta.SendsTo,
			Weight: meta.Weight, Requests: requestRange[meta.Weight], Optional: m.Optional, Key: cat.Key, KeyNote: cat.Offers, Tools: cat.Tools, Status: "ready"}
		for _, t := range cat.Tools {
			if !have[t] {
				c.Missing = append(c.Missing, t)
			}
		}
		switch {
		case len(cat.Tools) > 0 && len(c.Missing) == len(cat.Tools) && (m.Name == "syswrap" || m.Name == "syswrapopt" || m.Name == "secretscan" || m.Name == "postsinstagram"):
			c.Status = "missing" // these exist only to run those programs
		case len(c.Missing) > 0:
			c.Status = "partial" // works on its own; the programs add detail
		}
		if m.Name == "keyed" {
			c.Keyed = s.keyStates()
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if order[out[i].Group] != order[out[j].Group] {
			return order[out[i].Group] < order[out[j].Group]
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func (s *Server) handleCapabilities(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"groups": plan.Groups, "collectors": s.capabilities()})
}

// keyStates reports, per keyed service, whether a key is saved and whether the service is switched on. Never the key itself.
func (s *Server) keyStates() []keyState {
	var out []keyState
	for _, id := range keyed.Providers {
		p, ok := settings.ProviderByID(id)
		if !ok {
			continue
		}
		st := "no key"
		if s.settings != nil {
			key, on := s.settings.Resolve(id)
			switch {
			case key != "" && on:
				st = "on"
			case key != "":
				st = "saved, off"
			}
		}
		out = append(out, keyState{Provider: id, Label: p.Label, State: st})
	}
	return out
}
