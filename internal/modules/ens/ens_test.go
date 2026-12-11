// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package ens

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/pool"
	"github.com/sudosoc/argus/internal/scanner"
)

// EIP-137's own examples, and the selectors computed from the function signatures.
func TestNamehashAndSelectors(t *testing.T) {
	for name, want := range map[string]string{
		"":        "0000000000000000000000000000000000000000000000000000000000000000",
		"eth":     "93cdeb708b7545dc668eb9280176169d1c33cfd8ed6f04690a0bcc88a93fc4ae",
		"foo.eth": "de9b09fd7c5f901e23a3f19fecc54828e9c848539801e86591bd9801b019f84f",
	} {
		h := Namehash(name)
		if got := hex.EncodeToString(h[:]); got != want {
			t.Errorf("namehash(%q) = %s, want %s", name, got, want)
		}
	}
	for sig, sel := range map[string]string{"resolver(bytes32)": selResolver, "addr(bytes32)": selAddr, "name(bytes32)": selName, "text(bytes32,string)": selText} {
		h := keccak256([]byte(sig))
		if got := hex.EncodeToString(h[:4]); got != sel {
			t.Errorf("selector of %s = %s, constant says %s", sig, got, sel)
		}
	}
	if !IsName("alice.eth") || !IsName("sub.alice.eth") || IsName("alice.com") || IsName("ünï.eth") || IsName(".eth") || IsName("a..eth") {
		t.Error("IsName")
	}
}

// ---- a fake Ethereum node that answers eth_call for a few names

type fakeChain struct {
	resolverOf map[string]string            // node hex -> resolver address
	addrOf     map[string]string            // node hex -> address
	nameOf     map[string]string            // reverse node hex -> name
	text       map[string]map[string]string // node hex -> key -> value
	calls      int
}

func abiAddress(a string) string {
	return strings.Repeat("0", 24) + strings.TrimPrefix(strings.ToLower(a), "0x")
}

func abiString(s string) string {
	h := hex.EncodeToString([]byte(s))
	for len(h)%64 != 0 {
		h += "0"
	}
	return fmt.Sprintf("%064x%064x", 32, len(s)) + h
}

func node(name string) string { h := Namehash(name); return hex.EncodeToString(h[:]) }

func (f *fakeChain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	var req struct {
		ID     int               `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	b, _ := io.ReadAll(r.Body)
	if json.Unmarshal(b, &req) != nil || req.Method != "eth_call" || len(req.Params) != 2 {
		w.WriteHeader(400)
		return
	}
	var call struct{ To, Data string }
	_ = json.Unmarshal(req.Params[0], &call)
	data := strings.TrimPrefix(call.Data, "0x")
	sel, nd := data[:8], data[8:72]
	out := ""
	switch {
	case strings.EqualFold(call.To, Registry) && sel == selResolver:
		if a := f.resolverOf[nd]; a != "" {
			out = abiAddress(a)
		} else {
			out = abiAddress("0x0000000000000000000000000000000000000000")
		}
	case sel == selAddr:
		if a := f.addrOf[nd]; a != "" {
			out = abiAddress(a)
		} else {
			out = abiAddress("0x0000000000000000000000000000000000000000")
		}
	case sel == selName:
		out = abiString(f.nameOf[nd])
	case sel == selText:
		kb, _ := hex.DecodeString(data[72+64+64:])
		var n int
		_, _ = fmt.Sscanf(data[72+64:72+128], "%x", &n)
		out = abiString(f.text[nd][string(kb[:n])])
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32000, "message": "execution reverted"}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": "0x" + out})
}

const (
	wallet   = "0xAbCdEf0123456789abcdef0123456789ABCDEF01"
	resolver = "0x231b0ee14048e9dccd1d247744d114a4eb5e8e63"
	stranger = "0x1111111111111111111111111111111111111111"
)

func fixtureChain() *fakeChain {
	rev := node(strings.TrimPrefix(strings.ToLower(wallet), "0x") + ".addr.reverse")
	liar := node(strings.TrimPrefix(stranger, "0x") + ".addr.reverse")
	return &fakeChain{
		resolverOf: map[string]string{rev: resolver, node("alice.eth"): resolver, liar: resolver, node("famous.eth"): resolver},
		addrOf:     map[string]string{node("alice.eth"): wallet, node("famous.eth"): "0x2222222222222222222222222222222222222222"},
		nameOf:     map[string]string{rev: "alice.eth", liar: "famous.eth"},
		text: map[string]map[string]string{node("alice.eth"): {
			"url": "https://alice.example.org", "com.twitter": "@alice_x", "github": "https://github.com/alicegh",
			"email": "Alice@Alice.example.org", "avatar": "https://img.example.org/a.png", "description": "builds things",
		}},
	}
}

// fakeHub answers the Farcaster node HTTP API for one account (fid 77, @alice) that uses alice.eth and verified the wallet.
func fakeHub(t *testing.T) http.Handler {
	owner := base64.StdEncoding.EncodeToString(mustHex(strings.TrimPrefix(strings.ToLower(wallet), "0x")))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/v1/userNameProofByName":
			if q.Get("name") == "alice.eth" {
				_, _ = fmt.Fprintf(w, `{"timestamp":1700000000,"name":"alice.eth","owner":%q,"signature":"c2ln","fid":77,"type":"USERNAME_TYPE_ENS_L1"}`, owner)
				return
			}
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errCode":"not_found","message":"NotFound"}`))
		case "/v1/onChainIdRegistryEventByAddress":
			w.WriteHeader(404)
		case "/v1/userDataByFid":
			if q.Get("fid") != "77" {
				t.Errorf("profile asked for fid %s", q.Get("fid"))
			}
			_, _ = w.Write([]byte(`{"messages":[
{"data":{"type":"MESSAGE_TYPE_USER_DATA_ADD","fid":77,"timestamp":100,"userDataBody":{"type":"USER_DATA_TYPE_DISPLAY","value":"Old Name"}}},
{"data":{"type":"MESSAGE_TYPE_USER_DATA_ADD","fid":77,"timestamp":200,"userDataBody":{"type":"USER_DATA_TYPE_DISPLAY","value":"Alice A."}}},
{"data":{"type":"MESSAGE_TYPE_USER_DATA_ADD","fid":77,"timestamp":150,"userDataBody":{"type":"USER_DATA_TYPE_USERNAME","value":"alice"}}},
{"data":{"type":"MESSAGE_TYPE_USER_DATA_ADD","fid":77,"timestamp":150,"userDataBody":{"type":"USER_DATA_TYPE_BIO","value":"onchain since 2017"}}},
{"data":{"type":"MESSAGE_TYPE_USER_DATA_ADD","fid":77,"timestamp":150,"userDataBody":{"type":"USER_DATA_TYPE_PFP","value":"https://img.example.org/fc.png"}}}],"nextPageToken":""}`))
		case "/v1/verificationsByFid":
			_, _ = fmt.Fprintf(w, `{"messages":[{"data":{"type":"MESSAGE_TYPE_VERIFICATION_ADD_ETH_ADDRESS","fid":77,"verificationAddAddressBody":{"address":%q,"protocol":"PROTOCOL_ETHEREUM","chainId":0}}},
{"data":{"verificationAddAddressBody":{"address":"c29sYW5h","protocol":"PROTOCOL_SOLANA"}}}]}`, strings.ToLower(wallet))
		case "/v1/linksByTargetFid":
			if q.Get("pageToken") == "" {
				_, _ = w.Write([]byte(`{"messages":[{},{}],"nextPageToken":"p2"}`))
				return
			}
			_, _ = w.Write([]byte(`{"messages":[{}],"nextPageToken":""}`))
		case "/v1/linksByFid":
			_, _ = w.Write([]byte(`{"messages":[{}],"nextPageToken":""}`))
		default:
			w.WriteHeader(404)
		}
	})
}

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func run(t *testing.T, tg models.Target) []models.Finding {
	t.Helper()
	c, _ := httpx.New(httpx.Options{Retries: 0})
	p := pool.New(2, 16)
	defer p.Close()
	var got []models.Finding
	if err := New().Scan(context.Background(), tg, scanner.Deps{HTTP: c, Pool: p}, func(f models.Finding) { got = append(got, f) }); err != nil {
		t.Fatal(err)
	}
	return got
}

func bySource(fs []models.Finding, prefix string) *models.Finding {
	for i := range fs {
		if strings.HasPrefix(fs[i].Source, prefix) {
			return &fs[i]
		}
	}
	return nil
}

func withServers(t *testing.T, chain http.Handler, hub http.Handler) {
	rpc := httptest.NewServer(chain)
	h := httptest.NewServer(hub)
	oldR, oldH := RPCURL, HubURL
	RPCURL, HubURL = rpc.URL, h.URL
	t.Cleanup(func() { RPCURL, HubURL = oldR, oldH; rpc.Close(); h.Close() })
}

func TestWalletPrimaryNameRecordsAndFarcaster(t *testing.T) {
	withServers(t, fixtureChain(), fakeHub(t))
	if !New().CanRun(models.Target{Wallet: wallet}) || New().CanRun(models.Target{Wallet: "bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq"}) {
		t.Fatal("CanRun")
	}
	got := run(t, models.Target{Wallet: wallet})

	pn := bySource(got, "ENS primary name")
	if pn == nil || pn.Status != models.StatusFound || pn.Details["primary name"] != "alice.eth" || !strings.Contains(pn.Details["check"], "resolves back") {
		t.Fatalf("primary name: %+v", pn)
	}
	nm := bySource(got, "ENS name alice.eth")
	if nm == nil || nm.Record == nil || nm.Record.IDs["ethereum address"] != strings.ToLower(wallet) {
		t.Fatalf("name: %+v", nm)
	}
	if nm.Details["X / Twitter"] != "@alice_x" || nm.Details["GitHub"] != "alicegh" || nm.Record.Bio != "builds things" || nm.Record.Photo != "https://img.example.org/a.png" {
		t.Errorf("records: %+v", nm.Details)
	}
	want := map[string]bool{"domain:alice.example.org": false, "username:alice_x": false, "username:alicegh": false, "email:alice@alice.example.org": false}
	for _, e := range nm.Entities {
		k := e.Type + ":" + e.Value
		if _, ok := want[k]; ok {
			want[k] = e.Strong && strings.Contains(e.Basis, "set by the name's owner")
		}
	}
	for k, ok := range want {
		if !ok {
			t.Errorf("%s should be an owner-stated lead with a basis: %+v", k, nm.Entities)
		}
	}

	fc := bySource(got, "Farcaster account @alice")
	if fc == nil || fc.Status != models.StatusFound || fc.Confidence < 0.9 {
		t.Fatalf("farcaster: %+v", got)
	}
	d := fc.Details
	if d["display name"] != "Alice A." || d["followers"] != "3" || d["following"] != "1" || d["fid"] != "77" || !strings.Contains(d["wallet"], "verified address") {
		t.Errorf("farcaster details: %+v", d)
	}
	if strings.Contains(d["verified addresses"], "sol") || fc.Record.IDs["ethereum address"] != strings.ToLower(wallet) || fc.URL != "https://farcaster.xyz/alice" {
		t.Errorf("farcaster record: %+v %+v", d, fc.Record)
	}
}

func TestUnconfirmedPrimaryNameIsNotTheWalletsName(t *testing.T) {
	withServers(t, fixtureChain(), fakeHub(t))
	got := run(t, models.Target{Wallet: stranger})
	pn := bySource(got, "ENS primary name")
	if pn == nil || pn.Status != models.StatusUncertain || !strings.Contains(pn.Details["check"], "does not resolve back") {
		t.Fatalf("%+v", got)
	}
	if bySource(got, "ENS name famous.eth") != nil {
		t.Error("the records of a name the wallet does not own were read as its own")
	}
	if f := bySource(got, "Farcaster account"); f == nil || f.Status != models.StatusNotFound {
		t.Errorf("no account: %+v", f)
	}
}

func TestTypedNameAndFailures(t *testing.T) {
	withServers(t, fixtureChain(), fakeHub(t))
	got := run(t, models.Target{Username: "Nobody.eth"})
	if f := bySource(got, "ENS name nobody.eth"); f == nil || f.Status != models.StatusNotFound {
		t.Fatalf("unknown name: %+v", got)
	}
	got = run(t, models.Target{Wallet: "alice.eth"})
	if f := bySource(got, "ENS name alice.eth"); f == nil || f.Status != models.StatusFound || f.Details["address"] != strings.ToLower(wallet) {
		t.Fatalf("typed name: %+v", got)
	}
	if f := bySource(got, "Farcaster account @alice"); f == nil || f.Confidence < 0.9 {
		t.Errorf("typed name's Farcaster account: %+v", got)
	}

	withServers(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }),
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	got = run(t, models.Target{Wallet: wallet})
	if f := bySource(got, "ENS primary name"); f == nil || f.Status != models.StatusError || !strings.Contains(f.Details["error"], "HTTP 503") {
		t.Errorf("node down: %+v", got)
	}
	if f := bySource(got, "Farcaster account"); f == nil || f.Status != models.StatusError || !strings.Contains(f.Details["error"], "not retried") {
		t.Errorf("hub refused: %+v", got)
	}
}
