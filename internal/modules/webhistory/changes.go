// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package webhistory

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/util"
)

// ccBase is the Common Crawl index; tests point it at a local server.
var ccBase = "https://index.commoncrawl.org"

// archiveChanges reads one CDX listing of the domain's HTML pages and reports what the archive shows over time: pages that answered 200
// in an earlier capture and no longer do (removed or moved), and pages whose content changed many times (the digest differs between
// captures). A capture of a different digest is a real change; a repeat of the same digest is only the archive visiting again.
func archiveChanges(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	resp, err := c.Do(ctx, httpx.Request{URL: base + "/cdx/search/cdx?url=" + domain + "/*&output=json&fl=original,timestamp,statuscode,digest&filter=mimetype:text/html&limit=4000",
		Timeout: 60 * time.Second, MaxBody: 6 << 20})
	if err != nil || resp.StatusCode != 200 {
		return
	}
	var rows [][]string
	if json.Unmarshal(resp.Body, &rows) != nil || len(rows) < 2 {
		return
	}
	type page struct {
		everOK     bool
		lastStatus string
		lastTS     string
		digests    map[string]bool
	}
	pages := map[string]*page{}
	for _, r := range rows[1:] {
		if len(r) < 4 {
			continue
		}
		p := pages[r[0]]
		if p == nil {
			p = &page{digests: map[string]bool{}}
			pages[r[0]] = p
		}
		if r[2] == "200" {
			p.everOK = true
			p.digests[r[3]] = true
		}
		if r[1] >= p.lastTS {
			p.lastTS, p.lastStatus = r[1], r[2]
		}
	}
	var gone, busy []string
	for u, p := range pages {
		if p.everOK && p.lastStatus != "200" && (strings.HasPrefix(p.lastStatus, "4") || strings.HasPrefix(p.lastStatus, "3") || strings.HasPrefix(p.lastStatus, "5")) {
			gone = append(gone, u+" (last seen "+fmtTS(p.lastTS)+", HTTP "+p.lastStatus+")")
		}
		if len(p.digests) >= 5 {
			busy = append(busy, u+" ("+strconv.Itoa(len(p.digests))+" versions)")
		}
	}
	if len(gone) == 0 && len(busy) == 0 {
		return
	}
	sort.Strings(gone)
	sort.Strings(busy)
	d := map[string]string{"domain": domain, "pages in the listing": strconv.Itoa(len(pages)),
		"note": "from the archive's own capture list: a page that answered 200 earlier and answers an error or redirect in its latest capture; pages whose content changed in 5 or more captures"}
	util.Put(d, "pages no longer served ("+strconv.Itoa(len(gone))+")", strings.Join(util.ClipList(gone, 25), "\n"))
	util.Put(d, "pages that changed often ("+strconv.Itoa(len(busy))+")", strings.Join(util.ClipList(busy, 15), "\n"))
	emit(models.Finding{Source: "Archive: removed and changed pages", Category: "tracking", URL: base + "/web/*/" + domain + "/*", Status: models.StatusFound, Confidence: 0.7, Details: d})
}

// commonCrawl asks the latest Common Crawl index which pages of the domain it holds (2 requests).
func commonCrawl(ctx context.Context, c *httpx.Client, domain string, emit func(models.Finding)) {
	var colls []struct {
		ID     string `json:"id"`
		CDXAPI string `json:"cdx-api"`
	}
	if !util.GetJSON(ctx, c, ccBase+"/collinfo.json", &colls) || len(colls) == 0 || colls[0].CDXAPI == "" {
		return
	}
	resp, err := c.Do(ctx, httpx.Request{URL: colls[0].CDXAPI + "?url=*." + domain + "&output=json&limit=200&fl=url,timestamp,status",
		Timeout: 45 * time.Second, MaxBody: 2 << 20})
	if err != nil || resp.StatusCode != 200 {
		return
	}
	hosts := map[string]bool{}
	var urls []string
	sc := bufio.NewScanner(bytes.NewReader(resp.Body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var r struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.URL == "" {
			continue
		}
		urls = append(urls, r.URL)
		if h := hostOf(r.URL); h != "" {
			hosts[h] = true
		}
	}
	if len(urls) == 0 {
		return
	}
	var hl []string
	for h := range hosts {
		hl = append(hl, h)
	}
	sort.Strings(hl)
	d := map[string]string{"domain": domain, "crawl": colls[0].ID, "pages listed (up to 200)": strconv.Itoa(len(urls)), "hosts seen": strings.Join(util.ClipList(hl, 30), ", "),
		"examples": strings.Join(util.ClipList(urls, 10), "\n")}
	emit(models.Finding{Source: "Common Crawl index", Category: "tracking", URL: "https://index.commoncrawl.org/", Status: models.StatusFound, Confidence: 0.6, Details: d})
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, "/?#:"); i >= 0 {
		u = u[:i]
	}
	return strings.ToLower(u)
}
