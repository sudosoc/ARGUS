// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package webhistory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
)

func TestArchiveChangesAndCommonCrawl(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/cdx/search/cdx", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[["original","timestamp","statuscode","digest"],
["http://example.org/about","20190101000000","200","A"],
["http://example.org/about","20230101000000","404","-"],
["http://example.org/blog","20190101000000","200","D1"],["http://example.org/blog","20200101000000","200","D2"],["http://example.org/blog","20210101000000","200","D3"],["http://example.org/blog","20220101000000","200","D4"],["http://example.org/blog","20230101000000","200","D5"],
["http://example.org/","20230101000000","200","H"]]`))
	})
	mux.HandleFunc("/collinfo.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"CC-MAIN-2026-01","cdx-api":"` + srv.URL + `/CC-MAIN-2026-01-index"}]`))
	})
	mux.HandleFunc("/CC-MAIN-2026-01-index", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"url\":\"https://www.example.org/\",\"timestamp\":\"20260101000000\",\"status\":\"200\"}\n{\"url\":\"https://shop.example.org/cart\",\"timestamp\":\"20260101000000\",\"status\":\"200\"}\n"))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	oB, oC := base, ccBase
	defer func() { base, ccBase = oB, oC }()
	base, ccBase = srv.URL, srv.URL
	c, _ := httpx.New(httpx.Options{Retries: 0})
	var got []models.Finding
	archiveChanges(context.Background(), c, "example.org", func(f models.Finding) { got = append(got, f) })
	commonCrawl(context.Background(), c, "example.org", func(f models.Finding) { got = append(got, f) })
	if len(got) != 2 {
		t.Fatalf("findings: %+v", got)
	}
	var gone, hosts string
	for k, v := range got[0].Details {
		if strings.HasPrefix(k, "pages no longer served") {
			gone = v
		}
	}
	for k, v := range got[1].Details {
		if k == "hosts seen" {
			hosts = v
		}
	}
	if !strings.Contains(gone, "/about") || strings.Contains(gone, "/blog") {
		t.Errorf("removed pages: %q", gone)
	}
	if !strings.Contains(got[0].Details["pages that changed often (1)"], "/blog") {
		t.Errorf("changed pages: %v", got[0].Details)
	}
	if hosts != "shop.example.org, www.example.org" {
		t.Errorf("hosts: %q", hosts)
	}
}
