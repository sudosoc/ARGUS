// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package ens

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

const testAddr = "0x00000000000000000000000000000000000000aa"

func TestENSRateLimitIsAGapNotAFact(t *testing.T) {
	var n atomic.Int32
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 { // the registry names a resolver
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":"0x000000000000000000000000000000000000000000000000000000000000beef"}`)
			return
		}
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":2,"error":{"code":-32005,"message":"rate limit exceeded"}}`)
	}))
	defer rpc.Close()
	old := RPCURL
	RPCURL = rpc.URL
	defer func() { RPCURL = old }()
	hc, _ := httpx.New(httpx.Options{Retries: 0})
	r := &reader{c: hc}
	var got []models.Finding
	r.lookupAddress(context.Background(), testAddr, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusError {
		t.Fatalf("want one error finding, got %+v", got)
	}
	for _, v := range got[0].Details {
		if strings.Contains(v, "not the address's name") || strings.Contains(v, "set no primary") {
			t.Errorf("an outage was written up as a fact: %q", v)
		}
	}
}

func TestENSRevertStillMeansNoRecord(t *testing.T) {
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":3,"message":"execution reverted"}}`)
	}))
	defer rpc.Close()
	old := RPCURL
	RPCURL = rpc.URL
	defer func() { RPCURL = old }()
	hc, _ := httpx.New(httpx.Options{Retries: 0})
	r := &reader{c: hc}
	if r.call(context.Background(), Registry, "00") != nil || r.err != "" {
		t.Errorf("a revert is not a failure: %q", r.err)
	}
}

func TestFarcasterOutageIsAnErrorNotAbsence(t *testing.T) {
	for _, code := range []int{500, 502} {
		hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		old := HubURL
		HubURL = hub.URL
		hc, _ := httpx.New(httpx.Options{Retries: 0})
		var got []models.Finding
		farcaster(context.Background(), hc, testAddr, "alice.eth", true, func(f models.Finding) { got = append(got, f) })
		HubURL = old
		hub.Close()
		if len(got) != 1 || got[0].Status != models.StatusError {
			t.Errorf("HTTP %d: %+v", code, got)
		}
	}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	defer hub.Close()
	old := HubURL
	HubURL = hub.URL
	defer func() { HubURL = old }()
	hc, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	farcaster(context.Background(), hc, testAddr, "alice.eth", true, func(f models.Finding) { got = append(got, f) })
	if len(got) != 1 || got[0].Status != models.StatusNotFound {
		t.Errorf("404 is a real absence: %+v", got)
	}
}
