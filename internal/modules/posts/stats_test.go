// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package posts

import (
	"testing"

	"github.com/sudosoc/argus/internal/models"
)

// An account with no display name, no bio and no posts still gives its numbers and the link it sets, and the link is a lead.
func TestInstagramProfileNumbersAndLink(t *testing.T) {
	out := `{"profile":{"userid":1,"username":"sudosoc","full_name":"","biography":"","followers":12,"followees":46,"mediacount":0,"external_url":"https://sudosoc.com/","is_verified":false},"posts":[]}`
	f := finding(collector{module: "postsinstagram", platform: "Instagram"}, "sudosoc", parseInstagram([]byte(out), "sudosoc", "https://www.instagram.com/sudosoc/", nil, false))
	r := f.Record
	if f.Status != models.StatusFound || r == nil {
		t.Fatalf("%+v", f)
	}
	if r.Name != "" || r.Stats["followers"] != "12" || r.Stats["following"] != "46" || r.Stats["posts"] != "0" {
		t.Errorf("record %+v", r)
	}
	if len(r.Websites) != 1 || r.Websites[0] != "https://sudosoc.com/" || f.Details["website"] != "https://sudosoc.com/" {
		t.Errorf("the external link must be a website and a website field: %+v %v", r.Websites, f.Details)
	}
	var url bool
	for _, e := range f.Entities {
		url = url || (e.Type == models.EntURL && e.Value == "https://sudosoc.com/")
	}
	if !url {
		t.Error("the external link must be handed on")
	}
}

// A channel's counters (Telegram preview) become stats under stable keys.
func TestRecordStatsFromDetails(t *testing.T) {
	res := result{URL: "https://t.me/s/chan", Record: &models.Record{Platform: "Telegram", URL: "https://t.me/s/chan"}, Details: map[string]string{"subscribers": "1.2K", "photos": "40", "links": "3", "verified": "yes"}}
	f := finding(collector{module: "poststelegram", platform: "Telegram"}, "chan", res)
	if f.Record.Stats["subscribers"] != "1.2K" || f.Record.Stats["photos"] != "40" || f.Record.Stats["links"] != "" || !f.Record.Verified {
		t.Fatalf("%+v", f.Record)
	}
	if res.Record.Stats != nil {
		t.Error("the reader's own record must not be changed in place")
	}
}
