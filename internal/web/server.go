// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package web serves argus's browser UI: a small JSON API, live results over
// Server-Sent Events, and an embedded single-page front end (no CDN, no
// external assets).
//
// Because the tool handles personal data and makes outbound requests on the
// operator's behalf, the server is locked down by default: it binds to
// loopback, requires a random access token (exchanged once for an HttpOnly
// SameSite=Strict cookie), rejects foreign Host/Origin headers and sends a
// strict Content-Security-Policy.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sudosoc/argus/internal/account"
	"github.com/sudosoc/argus/internal/app"
	"github.com/sudosoc/argus/internal/engine"
	"github.com/sudosoc/argus/internal/files"
	"github.com/sudosoc/argus/internal/health"
	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/identity"
	"github.com/sudosoc/argus/internal/media"
	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/modules/dorks"
	"github.com/sudosoc/argus/internal/modules/social"
	"github.com/sudosoc/argus/internal/output"
	"github.com/sudosoc/argus/internal/plan"
	"github.com/sudosoc/argus/internal/selftest"
	"github.com/sudosoc/argus/internal/sensitive"
	"github.com/sudosoc/argus/internal/settings"
)

//go:embed static
var staticFS embed.FS

const cookieName = "argus_session"

// Config configures the server.
type Config struct {
	Addr        string      // listen address, default 127.0.0.1:8080
	Token       string      // access token; generated when empty
	Base        app.Options // defaults for every scan (proxies, workers, sites, ...)
	MaxRunning  int         // concurrent scans (default 2)
	ReportDir   string      // when set, finished reports are also saved here
	CaseDir     string      // when set, finished scans are kept as re-openable cases here
	SettingsDir string      // encrypted API settings; default <user config dir>/argus; "-" keeps them in memory only
}

// Server is the web UI server.
type Server struct {
	cfg         Config
	token       string
	mgr         *manager
	cases       *caseStore
	modules     []moduleInfo
	siteCnt     int
	tiers       map[string]int // username sites per strength level: quick, core, extended, wide, all
	loopback    bool
	handler     http.Handler
	img         *httpx.Client // fetches profile pictures for the image proxy
	imgSlots    chan struct{} // bounds how many pictures are fetched at once
	imgFail     failures
	settings    *settings.Store
	selftestRun selftest.Runner // replaced in tests; the real runner builds one engine per collector
	selftestOn  atomic.Bool     // one self-test at a time: it sends requests to many public services
	upd         *updater        // runs update.sh for Settings > About and updates (update.go)
}

type moduleInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Optional    bool   `json:"optional,omitempty"` // opt-in: copies content, off unless ticked
}

// New validates the configuration and prepares the server.
func New(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:8080"
	}
	if cfg.MaxRunning <= 0 {
		cfg.MaxRunning = 2
	}
	host, _, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", cfg.Addr, err)
	}
	s := &Server{cfg: cfg, token: cfg.Token, imgSlots: make(chan struct{}, 6), upd: newUpdater()}
	if s.token == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		s.token = hex.EncodeToString(b)
	}
	if len(s.token) < 16 {
		return nil, errors.New("access token must be at least 16 characters")
	}
	ip := net.ParseIP(host)
	s.loopback = host == "localhost" || (ip != nil && ip.IsLoopback())

	dir := cfg.SettingsDir
	switch dir {
	case "":
		dir = settings.DefaultDir()
	case "-":
		dir = ""
	}
	st, err := settings.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	s.settings = st
	cfg.Base.Keys = st.Resolve

	// All scans share one Searcher so search-engine rate limits and "blocked"
	// state hold across scans, not per scan.
	if cfg.Base.Searcher == nil {
		sr, err := dorks.NewSearcher(cfg.Base.DorkEngines, cfg.Base.DorkDelay)
		if err != nil {
			return nil, err
		}
		cfg.Base.Searcher = sr
	}
	built, err := app.Build(cfg.Base)
	if err != nil {
		return nil, err
	}
	for _, sc := range built.Engine.Scanners() {
		s.modules = append(s.modules, moduleInfo{sc.Name(), sc.Description(), plan.IsOptional(sc.Name())})
	}
	s.siteCnt = built.SocialSites
	s.tiers = map[string]int{}
	for i, name := range social.LevelNames {
		if sm, err := social.New(social.Config{SitesFile: app.ResolveSites(cfg.Base.SitesFile), Tier: i + 1}); err == nil {
			s.tiers[name] = sm.SiteCount()
		}
	}
	s.mgr = newManager(ctx, cfg.Base, cfg.MaxRunning, cfg.ReportDir)
	s.cases = &caseStore{dir: cfg.CaseDir}
	s.mgr.cases = s.cases
	if s.img, err = httpx.New(httpx.Options{Timeout: cfg.Base.Timeout, Retries: 1, Proxies: cfg.Base.Proxies}); err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/capabilities", s.handleCapabilities)
	mux.HandleFunc("GET /api/scans", s.handleList)
	mux.HandleFunc("POST /api/scans", s.handleStart)
	mux.HandleFunc("POST /api/plan", s.handlePlan)
	mux.HandleFunc("POST /api/selftest", s.handleSelfTest)
	mux.HandleFunc("GET /api/scans/{id}", s.handleGet)
	mux.HandleFunc("POST /api/scans/{id}/cancel", s.handleCancel)
	mux.HandleFunc("GET /api/scans/{id}/compare", s.handleCompare)
	mux.HandleFunc("GET /api/scans/{id}/events", s.handleEvents)
	mux.HandleFunc("GET /api/scans/{id}/export", s.handleExport)
	mux.HandleFunc("POST /api/scans/{id}/notes", s.handleNotes)
	mux.HandleFunc("POST /api/scans/{id}/hypotheses", s.handleHypotheses)
	mux.HandleFunc("POST /api/scans/{id}/identities/split", s.handleIdentitySplit)
	mux.HandleFunc("POST /api/scans/{id}/decisions", s.handleDecisions)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/uploads", s.handleUpload)
	mux.HandleFunc("GET /api/settings", s.handleSettings)
	mux.HandleFunc("PUT /api/settings/llm", s.handleSettingsLLM)
	mux.HandleFunc("PUT /api/settings/{id}", s.handleSettingsUpdate)
	mux.HandleFunc("POST /api/settings/{id}/test", s.handleSettingsTest)
	mux.HandleFunc("GET /api/cases", s.handleCases)
	mux.HandleFunc("GET /api/cases/search", s.handleCaseSearch)
	mux.HandleFunc("GET /api/cases/{id}", s.handleCaseGet)
	mux.HandleFunc("POST /api/cases/{id}/open", s.handleCaseOpen)
	mux.HandleFunc("DELETE /api/cases/{id}", s.handleCaseDelete)
	s.registerTrust(mux)
	mux.HandleFunc("GET /api/about", s.handleAbout)
	mux.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("POST /api/update", s.handleUpdate)
	mux.HandleFunc("GET /api/update/events", s.handleUpdateEvents)
	mux.HandleFunc("GET /api/img", s.handleImage)
	mux.HandleFunc("GET /api/img/info", s.handleImageInfo)
	mux.HandleFunc("GET /api/tile/{z}/{x}/{y}", newTileProxy(s.img).handle)
	sub, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /", http.FileServerFS(sub))

	s.handler = s.secure(mux)
	return s, nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if r.URL.Query().Get("stream") == "1" {
		// one JSON object per line, sent as each service answers
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		fl, _ := w.(http.Flusher)
		enc := json.NewEncoder(w)
		health.Stream(ctx, s.img, func(res health.Result) {
			_ = enc.Encode(res)
			if fl != nil {
				fl.Flush()
			}
		})
		return
	}
	writeJSON(w, http.StatusOK, health.Check(ctx, s.img))
}

// Token returns the access token.
func (s *Server) Token() string { return s.token }

// Handler exposes the full middleware chain (used by tests).
func (s *Server) Handler() http.Handler { return s.handler }

// URL is the address (with token) the operator should open.
func (s *Server) URL() string {
	host, port, _ := net.SplitHostPort(s.cfg.Addr)
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port) + "/?token=" + s.token
}

// Loopback reports whether the server only listens on a loopback interface.
func (s *Server) Loopback() bool { return s.loopback }

// Run serves until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context, onReady func()) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: SSE streams are long-lived.
	}
	if onReady != nil {
		onReady()
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		// running investigations are asked to stop and given time to save what they have before the process exits
		if s.mgr != nil {
			s.mgr.drain(20 * time.Second)
		}
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		return nil
	}
}

// ------------------------------------------------------------- middleware --

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()")

		// DNS-rebinding defence: on loopback only accept loopback host names.
		if s.loopback && !loopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}

		// First visit: ?token=… on the root exchanges the token for a cookie.
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			if t := r.URL.Query().Get("token"); t != "" {
				if !s.tokenOK(t) {
					http.Error(w, "invalid token", http.StatusUnauthorized)
					return
				}
				http.SetCookie(w, &http.Cookie{
					Name: cookieName, Value: s.token, Path: "/", HttpOnly: true,
					SameSite: http.SameSiteStrictMode, MaxAge: 12 * 3600,
					Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", // sent back over https only when it is served over https
				})
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
		}

		c, err := r.Cookie(cookieName)
		if (err != nil || !s.tokenOK(c.Value)) && !s.tokenOK(r.Header.Get("X-Argus-Token")) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintln(w, "argus: unauthorized. Open the URL printed in the terminal (it contains ?token=…).")
			return
		}

		// CSRF: state-changing requests must be same-origin and carry a custom header.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
			if r.Header.Get("X-Requested-With") != "argus" {
				http.Error(w, "missing X-Requested-With header", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, bodyLimit(r))
		}
		next.ServeHTTP(w, r)
	})
}

// bodyLimit is how much of a request body a handler may read. Handlers may set a smaller limit of their own.
func bodyLimit(r *http.Request) int64 {
	switch {
	case r.URL.Path == "/api/uploads":
		return files.MaxVideo + 1<<20 // the per-type limit is checked after sniffing
	case r.URL.Path == "/api/scans" || r.URL.Path == "/api/plan":
		return 1 << 20 // the form, the pasted text and the list of sites to retry
	case strings.HasSuffix(r.URL.Path, "/hypotheses"):
		return 256 << 10
	}
	return 64 << 10
}

func (s *Server) tokenOK(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

func loopbackHost(hostport string) bool {
	h := hostport
	if hh, _, err := net.SplitHostPort(hostport); err == nil {
		h = hh
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// --------------------------------------------------------------- handlers --

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": engine.Version, "modules": s.modules, "social_sites": s.siteCnt, "site_tiers": s.tiers, "goals": plan.Goals,
	})
}

func (s *Server) handleList(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.list())
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	var req ScanRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	known := map[string]bool{}
	for _, m := range s.modules {
		known[m.Name] = true
	}
	for _, m := range req.Modules {
		if !known[m] {
			writeErr(w, http.StatusBadRequest, "unknown module: "+m)
			return
		}
	}
	sc, err := s.mgr.start(req)
	switch {
	case errors.Is(err, errBusy):
		writeErr(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, errUpdating):
		writeErr(w, http.StatusConflict, err.Error())
	case err != nil:
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, sc.summary())
	}
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	writeJSON(w, http.StatusOK, sc.summary())
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	sc.mu.Lock()
	cancel := sc.cancel
	sc.mu.Unlock()
	if cancel != nil { // a case opened from disk has nothing running
		cancel()
	}
	writeJSON(w, http.StatusAccepted, sc.summary())
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	sc.mu.Lock()
	var rep *models.Report
	if sc.report != nil {
		cp := *sc.report // notes, board and people are replaced, never edited in place, so this copy stays consistent
		rep = &cp
	}
	sc.mu.Unlock()
	if rep == nil {
		writeErr(w, http.StatusConflict, "scan has no report yet")
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	ct, ext, ok := output.ContentType(format)
	if !ok {
		writeErr(w, http.StatusBadRequest, "format must be one of: "+output.Formats)
		return
	}
	// Render first, answer after: a failed export (a PDF without a local browser) must be an error, not an empty download.
	var buf bytes.Buffer
	if err := output.Render(&buf, rep, format); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	w.Header().Set("Content-Type", ct+"; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="argus_`+sc.ID+"."+ext+`"`)
	_, _ = w.Write(buf.Bytes())
}

// handleEvents streams a scan's log as Server-Sent Events. The full history is
// replayed first (so reloading the page loses nothing), then new events follow.
// Progress is sent as ephemeral snapshots, at most every 700 ms and only when
// it changed.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	idx := 0
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < math.MaxInt32 {
			idx = n + 1
		}
	}
	send := func(id int, typ string, data any) bool {
		b, err := json.Marshal(data)
		if err != nil {
			return false
		}
		if id >= 0 {
			_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, typ, b)
		} else {
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b)
		}
		return err == nil
	}

	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	lastProgress, lastLive := "", ""
	rc := http.NewResponseController(w)
	for {
		// A browser that stops reading must not hold this goroutine (and the scan's log) for ever.
		_ = rc.SetWriteDeadline(time.Now().Add(60 * time.Second))
		snap := sc.snapshotFrom(idx)
		for _, ev := range snap.events {
			if ev.Data == nil { // a live identities event that a newer one replaced: the slot stays so ids keep counting
				idx++
				continue
			}
			if !send(idx, ev.Type, ev.Data) {
				return
			}
			idx++
		}
		if pj, _ := json.Marshal(snap.progress); string(pj) != lastProgress {
			lastProgress = string(pj)
			if !send(-1, "progress", snap.progress) {
				return
			}
		}
		if lj, _ := json.Marshal(snap.live); string(lj) != lastLive {
			lastLive = string(lj)
			if !send(-1, "modules", snap.live) {
				return
			}
		}
		fl.Flush()

		if snap.state != stateRunning && len(snap.events) == 0 {
			return // everything delivered, including the final done/error event
		}
		select {
		case <-snap.notify:
		case <-tick.C:
		case <-r.Context().Done():
			return
		}
	}
}

// handleImage proxies a profile picture that a scan discovered. Going through
// the server keeps the operator's browser from contacting third-party hosts
// (no IP / Referer leak, works with the strict CSP) and lets the fetch be
// SSRF-guarded. Only URLs found by scans are served, so it is not an open proxy.
func (s *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	img, ok := s.fetchKnownImage(w, r)
	if !ok {
		return
	}
	h := w.Header()
	h.Set("Content-Type", img.ContentType)
	h.Set("Cache-Control", "private, max-age=600")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Length", strconv.Itoa(len(img.Data)))
	_, _ = w.Write(img.Data)
}

// fetchKnownImage fetches the picture named by ?u= for the image endpoints: only a picture a scan found, never one that
// failed a moment ago, and only a handful at once. On failure it has written the answer and returns false.
func (s *Server) fetchKnownImage(w http.ResponseWriter, r *http.Request) (*media.Image, bool) {
	u := r.URL.Query().Get("u")
	if u == "" || !s.mgr.knownImage(u) {
		writeErr(w, http.StatusForbidden, "unknown image")
		return nil, false
	}
	// A picture whose host did not answer is not asked again for a few minutes: the page would
	// otherwise keep a connection busy for the full timeout every time it redraws.
	if s.imgFail.recent(u) {
		writeErr(w, http.StatusBadGateway, "this picture could not be fetched a moment ago")
		return nil, false
	}
	// At most a handful of pictures are fetched at once, so slow hosts cannot pile up.
	select {
	case s.imgSlots <- struct{}{}:
		defer func() { <-s.imgSlots }()
	case <-r.Context().Done():
		return nil, false
	case <-time.After(5 * time.Second):
		writeErr(w, http.StatusServiceUnavailable, "busy: too many pictures are loading")
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	img, err := media.Fetch(ctx, s.img, u)
	if err != nil {
		if r.Context().Err() == nil { // a browser that went away (reload, closed tab) says nothing about the host
			s.imgFail.mark(u)
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return nil, false
	}
	return img, true
}

// handleImageInfo reads what the file of a found picture says about itself (size, type, fingerprints, and the camera, time and
// place when the file still carries them), for a picture the report has not described yet: the picture viewer shows it beside
// the picture. Same limits as /api/img; the picture is fetched once and cached for both.
func (s *Server) handleImageInfo(w http.ResponseWriter, r *http.Request) {
	img, ok := s.fetchKnownImage(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, photoInfo(img))
}

// photoInfo is the report's description of a picture (models.Photo), from a fetched image.
func photoInfo(im *media.Image) models.Photo {
	p := models.Photo{URL: im.URL, ContentType: im.ContentType, Bytes: im.Bytes, Width: im.Width, Height: im.Height, SHA256: im.SHA256,
		DHash: im.DHashHex(), Taken: im.Taken, Camera: im.Camera, Meta: im.Meta}
	if im.HasGPS {
		p.GPS = fmt.Sprintf("%.6f,%.6f", im.Lat, im.Lon)
	}
	return p
}

// failures remembers URLs that could not be fetched, for a short time.
type failures struct {
	mu sync.Mutex
	at map[string]time.Time
}

const failureTTL = 3 * time.Minute

func (f *failures) mark(u string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.at == nil {
		f.at = map[string]time.Time{}
	}
	if len(f.at) > 5000 {
		f.at = map[string]time.Time{}
	}
	f.at[u] = time.Now()
}

func (f *failures) recent(u string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.at[u]
	return ok && time.Since(t) < failureTTL
}

// planCollector is one row of the "what will be collected" step.
type planCollector struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Question    string   `json:"question"`
	Uses        []string `json:"uses"`     // the supplied details it reads
	SendsTo     string   `json:"sends_to"` // empty: nothing leaves this machine
	Weight      string   `json:"weight"`
	Requests    int      `json:"requests,omitempty"` // about how many requests (only where it is large and known)
	Selected    bool     `json:"selected"`           // proposed for the chosen goal
	Optional    bool     `json:"optional"`           // opt-in: copies content and is never proposed
}

// handlePlan answers, before anything runs: which collectors the question needs, what each
// would read from what was entered, and where it would be sent.
func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req ScanRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Modules = nil // the proposal covers every collector that could apply, opt-in ones included
	for _, m := range s.modules {
		req.Modules = append(req.Modules, m.Name)
	}
	probe, built, err := s.mgr.prepare(&req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	run, skipped, err := built.Engine.Plan(probe)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	goal := plan.GoalByID(req.Goal)
	desc := map[string]string{}
	for _, m := range s.modules {
		desc[m.Name] = m.Description
	}
	supplied := map[string]bool{
		"name": probe.FullName != "", "username": len(probe.Usernames()) > 0, "email": probe.Email != "", "phone": probe.Phone != "",
		"domain": probe.Domain != "", "ip": probe.IP != "", "company": probe.Company != "", "wallet": probe.Wallet != "", "asn": probe.ASN != "",
		"location": probe.Location != "", "files": len(probe.Files) > 0, "notes": probe.Notes != "", "coords": probe.Coords != "",
		"period": probe.DateFrom != "" || probe.DateTo != "",
	}
	kinds := []string{}
	for k, v := range supplied {
		if v {
			kinds = append(kinds, k)
		}
	}
	sort.Strings(kinds)

	type skip struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	out := struct {
		Goal       string                 `json:"goal"`
		Goals      []plan.Goal            `json:"goals"`
		Supplied   []string               `json:"supplied"`
		Collectors []planCollector        `json:"collectors"`
		Skipped    []skip                 `json:"skipped"`
		Requests   int                    `json:"requests"` // rough total for the proposed collectors
		Never      []string               `json:"never"`
		Warnings   []string               `json:"warnings,omitempty"`   // said before anything runs, e.g. a username many people share
		NamePivot  []plan.NamePivotChoice `json:"name_pivot,omitempty"` // collectors that may search a name found during the run (tick boxes)
		Notes      []string               `json:"notes,omitempty"`      // what will also be tried: other spellings of the name, the assumed country of a phone number
	}{Goal: goal.ID, Goals: plan.Goals, Supplied: kinds, Never: sensitive.Categories, Collectors: []planCollector{}, Skipped: []skip{}}
	out.Warnings = plan.UsernameWarnings(probe.Username, probe.Alias)
	out.Notes = plan.SearchNotes(probe)
	out.Notes = append(out.Notes, plan.StageNotes(probe, plan.StageOptions{Pivot: !req.NoPivot, NoArchive: s.mgr.base.NoWayback, FollowPosts: !req.NoFollowPosts && !s.mgr.base.NoFollowPosts})...)
	if !req.NoPivot && probe.FullName == "" {
		out.NamePivot = plan.NamePivotChoices(goal)
	}
	for _, sc := range run {
		m := plan.Of(sc.Name())
		uses := []string{}
		for _, u := range m.Uses {
			if supplied[u] {
				uses = append(uses, u)
			}
		}
		pc := planCollector{Name: sc.Name(), Description: desc[sc.Name()], Question: m.Question, Uses: uses, SendsTo: m.SendsTo,
			Weight: m.Weight, Selected: goal.Includes(sc.Name()) && !plan.IsOptional(sc.Name()), Optional: plan.IsOptional(sc.Name())}
		if len(uses) == 0 && m.SendsTo == "" { // offline and nothing of yours to read: it would do nothing
			pc.Selected = false
		}
		if sc.Name() == "social" {
			tier := req.SiteTier
			if tier == "" {
				tier = "all"
			}
			pc.Requests = s.tiers[tier] * len(probe.Usernames())
		}
		if pc.Selected {
			out.Requests += pc.Requests + map[string]int{"light": 6, "medium": 25, "heavy": 60}[pc.Weight]
		}
		out.Collectors = append(out.Collectors, pc)
	}
	for _, k := range skipped {
		name, why, _ := strings.Cut(k, ": ")
		out.Skipped = append(out.Skipped, skip{Name: name, Reason: why})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCompare weighs the evidence that two resolved people of a scan are one individual:
// GET /api/scans/{id}/compare?a=1&b=2 (identity numbers as shown in the case).
func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.mgr.get(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no such scan")
		return
	}
	a, e1 := strconv.Atoi(r.URL.Query().Get("a"))
	b, e2 := strconv.Atoi(r.URL.Query().Get("b"))
	if e1 != nil || e2 != nil || a == b {
		writeErr(w, http.StatusBadRequest, "give two different identity numbers: ?a=1&b=2")
		return
	}
	sc.mu.Lock()
	ids := sc.idents
	var photos []models.Photo
	var corrs []models.Correlation
	if sc.report != nil {
		ids, photos, corrs = sc.report.Identities, sc.report.Photos, sc.report.Correlations
	}
	sc.mu.Unlock()
	var ia, ib *models.Identity
	for i := range ids {
		switch ids[i].ID {
		case a:
			ia = &ids[i]
		case b:
			ib = &ids[i]
		}
	}
	if ia == nil || ib == nil {
		writeErr(w, http.StatusNotFound, "no such person in this scan")
		return
	}
	writeJSON(w, http.StatusOK, identity.CompareWithAccounts(*ia, *ib, photos, corrs, func(f models.Fact) string {
		plat, h, _ := strings.Cut(f.Value, ":")
		return account.Key(plat, h)
	}))
}
