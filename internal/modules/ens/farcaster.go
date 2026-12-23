// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package ens

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

// Farcaster node HTTP API (docs.farcaster.xyz, "HTTP API"): every call is a GET that reads public messages.
//
//	/v1/userNameProofByName?name=N           the account (fid) that uses N (an fname or an .eth name) as its username
//	/v1/onChainIdRegistryEventByAddress      the account whose custody address is the wallet
//	/v1/userDataByFid?fid=F                  profile fields (username, display name, bio, picture, url…)
//	/v1/verificationsByFid?fid=F             addresses the account proved it controls (each signed by that address)
//	/v1/linksByTargetFid, /v1/linksByFid     follow links, counted for the follower and following numbers

// maxLinkPages bounds the pages read to count followers and following (each page up to linkPageSize links).
const (
	maxLinkPages = 3
	linkPageSize = 1000
)

func hubGet(ctx context.Context, c *httpx.Client, path string, q url.Values, out any) (int, bool) {
	u := strings.TrimSuffix(HubURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	resp, err := c.Do(ctx, httpx.Request{URL: u, Timeout: 15 * time.Second, MaxBody: 4 << 20, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil {
		return 0, false
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, false
	}
	return 200, json.Unmarshal(resp.Body, out) == nil
}

// addrOf reads an address the node returns either as 0x hex or as base64 bytes (protobuf JSON).
func addrOf(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		return strings.ToLower(s)
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 20 {
		return "0x" + hex.EncodeToString(b)
	}
	return strings.ToLower(s)
}

type fcAccount struct {
	fid        uint64
	how        []string // how it was found
	custody    bool     // the wallet is its custody address
	proofOwner string   // the address that owns the username proof, when found by name
}

// farcaster finds the Farcaster account tied to an address and/or an .eth name and reads it. addr may be "" (a name the
// registry does not resolve); tied says the name is the address's own (typed, or a forward-checked primary name).
// hubFailure words a failed hub request; only 404/400 (unknown name or address) mean "no such account".
func hubFailure(code int) string {
	switch {
	case code == 0:
		return "the Farcaster node could not be reached"
	case code == 200:
		return "the Farcaster node's answer was unreadable"
	}
	return fmt.Sprintf("the Farcaster node answered HTTP %d", code)
}

func farcaster(ctx context.Context, c *httpx.Client, addr, name string, tied bool, emit func(models.Finding)) {
	found := map[uint64]*fcAccount{}
	var order []uint64
	add := func(fid uint64, how string) *fcAccount {
		a := found[fid]
		if a == nil {
			a = &fcAccount{fid: fid}
			found[fid] = a
			order = append(order, fid)
		}
		a.how = append(a.how, how)
		return a
	}
	refused := ""
	if name != "" && tied {
		var p struct {
			FID   uint64 `json:"fid"`
			Owner string `json:"owner"`
			Type  string `json:"type"`
		}
		code, ok := hubGet(ctx, c, "/v1/userNameProofByName", url.Values{"name": {name}}, &p)
		switch {
		case ok && p.FID > 0:
			a := add(p.FID, "it uses "+name+" as its username (a username proof on the Farcaster network)")
			a.proofOwner = addrOf(p.Owner)
		case !ok && code != 404 && code != 400:
			refused = hubFailure(code)
		}
	}
	if addr != "" && refused == "" {
		var ev struct {
			FID  uint64 `json:"fid"`
			Body struct {
				To        string `json:"to"`
				EventType string `json:"eventType"`
			} `json:"idRegisterEventBody"`
		}
		code, ok := hubGet(ctx, c, "/v1/onChainIdRegistryEventByAddress", url.Values{"address": {addr}}, &ev)
		switch {
		case ok && ev.FID > 0 && strings.EqualFold(addrOf(ev.Body.To), addr):
			add(ev.FID, "the wallet is its custody address (the address that holds the account)").custody = true
		case !ok && code != 404 && code != 400:
			refused = hubFailure(code)
		}
	}
	what := strings.TrimSpace(strings.Join(nonEmpty(name, short(addr)), " / "))
	if len(order) == 0 {
		f := models.Finding{Source: "Farcaster account of " + what, Category: "profile", Status: models.StatusNotFound,
			Details: map[string]string{"read from": host(HubURL), "note": "no Farcaster account uses this name as its username or this wallet as its custody address (an account that only lists the wallet as a verified address cannot be found from the wallet with the node's API)"}}
		if refused != "" {
			f.Status, f.Details = models.StatusError, map[string]string{"error": refused + "; not retried"}
		}
		emit(f)
		return
	}
	for i, fid := range order {
		if i >= 2 || ctx.Err() != nil {
			break
		}
		readFarcaster(ctx, c, found[fid], addr, emit)
	}
}

// verBody is the part of a verification message that names the address (older nodes call it verificationAddEthAddressBody).
type verBody struct {
	Address  string          `json:"address"`
	Protocol json.RawMessage `json:"protocol"` // "PROTOCOL_ETHEREUM" or 0; Solana addresses are left out
}

func nonEmpty(v ...string) []string {
	var out []string
	for _, s := range v {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// readFarcaster reads one account's profile, verified addresses and follow counts.
func readFarcaster(ctx context.Context, c *httpx.Client, a *fcAccount, addr string, emit func(models.Finding)) {
	fid := strconv.FormatUint(a.fid, 10)
	var ud struct {
		Messages []struct {
			Data struct {
				Timestamp int64 `json:"timestamp"`
				Body      struct {
					Type  string `json:"type"`
					Value string `json:"value"`
				} `json:"userDataBody"`
			} `json:"data"`
		} `json:"messages"`
	}
	if code, ok := hubGet(ctx, c, "/v1/userDataByFid", url.Values{"fid": {fid}}, &ud); !ok {
		emit(models.Finding{Source: "Farcaster account " + fid, Category: "profile", Status: models.StatusError,
			Details: map[string]string{"fid": fid, "error": fmt.Sprintf("the profile could not be read from %s (HTTP %d)", host(HubURL), code)}})
		return
	}
	latest := map[string]int64{}
	vals := map[string]string{}
	for _, m := range ud.Messages {
		t := strings.TrimPrefix(m.Data.Body.Type, "USER_DATA_TYPE_")
		if t == "" || m.Data.Timestamp < latest[t] {
			continue
		}
		latest[t], vals[t] = m.Data.Timestamp, strings.TrimSpace(m.Data.Body.Value)
	}
	user := vals["USERNAME"]
	d := map[string]string{"fid": fid, "read from": host(HubURL), "found because": strings.Join(a.how, "; ")}
	put := func(k, v string) {
		if v != "" {
			d[k] = clip(v, 600)
		}
	}
	put("username", user)
	put("display name", vals["DISPLAY"])
	put("bio", vals["BIO"])
	put("profile picture", vals["PFP"])
	put("website", vals["URL"])
	put("location", vals["LOCATION"])
	put("X / Twitter", vals["TWITTER"])
	put("GitHub", vals["GITHUB"])

	// addresses the account proved it controls
	var vs struct {
		Messages []struct {
			Data struct {
				Eth  *verBody `json:"verificationAddEthAddressBody"`
				Addr *verBody `json:"verificationAddAddressBody"`
			} `json:"data"`
		} `json:"messages"`
	}
	verified := false
	var vlist []string
	if _, ok := hubGet(ctx, c, "/v1/verificationsByFid", url.Values{"fid": {fid}}, &vs); ok {
		for _, m := range vs.Messages {
			body := m.Data.Addr
			if body == nil {
				body = m.Data.Eth
			}
			if body == nil || body.Address == "" {
				continue
			}
			if p := strings.Trim(string(body.Protocol), `"`); p != "" && p != "PROTOCOL_ETHEREUM" && p != "0" {
				continue
			}
			v := addrOf(body.Address)
			if !contains(vlist, v) {
				vlist = append(vlist, v)
			}
			if addr != "" && strings.EqualFold(v, addr) {
				verified = true
			}
		}
	}
	sort.Strings(vlist)
	if len(vlist) > 0 {
		d["verified addresses"] = strings.Join(first(vlist, 10), ", ")
	}
	followers := countLinks(ctx, c, "/v1/linksByTargetFid", "target_fid", fid)
	following := countLinks(ctx, c, "/v1/linksByFid", "fid", fid)
	put("followers", followers)
	put("following", following)
	if strings.HasPrefix(followers, "at least") || strings.HasPrefix(following, "at least") {
		d["counts"] = fmt.Sprintf("counted up to %d pages of follow links each; the node pages them, so a large account is counted only that far", maxLinkPages)
	}

	linked := a.custody || verified || (addr != "" && strings.EqualFold(a.proofOwner, addr))
	switch {
	case a.custody:
		d["wallet"] = "the wallet holds the account (custody address)"
	case verified:
		d["wallet"] = "the account lists the wallet as a verified address: a signature only the wallet's owner can make"
	case addr != "" && strings.EqualFold(a.proofOwner, addr):
		d["wallet"] = "the username proof is owned by the wallet"
	case addr != "":
		d["wallet"] = "the account does not list the wallet among its verified addresses: it is tied only through the name"
	}
	page := ""
	if user != "" {
		page = "https://farcaster.xyz/" + url.PathEscape(user)
	}
	src := "Farcaster account"
	if user != "" {
		src += " @" + user
	} else {
		src += " " + fid
	}
	rec := &models.Record{Platform: "Farcaster", URL: page, Self: true, Name: vals["DISPLAY"], Bio: vals["BIO"], IDs: map[string]string{"farcaster fid": fid}}
	if rec.Name != "" {
		rec.NameKind = "profile"
	}
	if user != "" {
		rec.Usernames = []string{"farcaster:" + strings.ToLower(user)}
	}
	if linked && addr != "" {
		rec.IDs["ethereum address"] = strings.ToLower(addr)
	}
	var ents []models.Entity
	basis := ""
	if linked {
		basis = "Farcaster account tied to the wallet on chain (" + d["wallet"] + ")"
	}
	if user != "" && !strings.HasSuffix(user, ".eth") && len(user) >= 3 {
		ents = append(ents, models.Entity{Type: models.EntUsername, Value: user, Strong: linked, Basis: basis})
	}
	if p := vals["PFP"]; strings.HasPrefix(p, "https://") {
		rec.Photo = p
		ents = append(ents, models.Entity{Type: models.EntImage, Value: p})
	}
	if w := vals["URL"]; strings.HasPrefix(w, "http") {
		rec.Websites = append(rec.Websites, w)
		ents = append(ents, models.Entity{Type: models.EntURL, Value: w})
	}
	for _, k := range []string{"TWITTER", "GITHUB"} {
		if h := strings.TrimPrefix(vals[k], "@"); h != "" {
			host := map[string]string{"TWITTER": "https://x.com/", "GITHUB": "https://github.com/"}[k]
			rec.Websites = append(rec.Websites, host+url.PathEscape(h))
		}
	}
	conf := 0.9
	if !linked {
		conf = 0.6
		d["note"] = "found through the name only; the account is not tied to the wallet by a signature"
	}
	emit(models.Finding{Source: src, Category: "profile", URL: page, Status: models.StatusFound, Confidence: conf, Details: d, Entities: ents, Record: rec})
}

// countLinks counts an account's follow links (followers with target_fid, following with fid), up to maxLinkPages pages.
func countLinks(ctx context.Context, c *httpx.Client, path, param, fid string) string {
	n, token := 0, ""
	for page := 0; page < maxLinkPages; page++ {
		q := url.Values{param: {fid}, "link_type": {"follow"}, "pageSize": {strconv.Itoa(linkPageSize)}}
		if token != "" {
			q.Set("pageToken", token)
		}
		var r struct {
			Messages      []json.RawMessage `json:"messages"`
			NextPageToken string            `json:"nextPageToken"`
		}
		if _, ok := hubGet(ctx, c, path, q, &r); !ok {
			if page == 0 {
				return ""
			}
			return "at least " + strconv.Itoa(n)
		}
		n += len(r.Messages)
		token = r.NextPageToken
		if token == "" {
			return strconv.Itoa(n)
		}
	}
	return "at least " + strconv.Itoa(n)
}

func first(in []string, n int) []string {
	if len(in) > n {
		return in[:n]
	}
	return in
}
