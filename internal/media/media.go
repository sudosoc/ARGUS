// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package media downloads profile pictures safely and fingerprints them.
//
// Fetching is SSRF-guarded (public hosts only, every redirect hop re-checked),
// size-capped and cached. Each image gets a SHA-256 and a perceptual "dHash",
// so the same photo re-used on different platforms is recognised even when it
// was re-encoded or resized.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/rwcarlsen/goexif/exif"
	"image"
	"image/color"
	_ "image/gif"  // register decoders
	_ "image/jpeg" //
	_ "image/png"  //
	"math"
	"math/bits"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	_ "golang.org/x/image/webp" // register the WebP decoder

	"github.com/sudosoc/argus/internal/httpx"
	"github.com/sudosoc/argus/internal/netguard"
)

// MaxBytes caps a downloaded image.
const MaxBytes = 4 << 20

// Image is a downloaded picture plus its fingerprints.
type Image struct {
	URL         string
	ContentType string
	Bytes       int
	Width       int
	Height      int
	SHA256      string
	DHash       uint64 // 0 when the format could not be decoded (SVG, ICO…)
	Hashed      bool
	Data        []byte

	// EXIF metadata, present only when the file still carries it (most
	// platforms strip it on upload; personal sites and CV photos often do not).
	HasGPS   bool
	Lat, Lon float64
	Taken    string
	Camera   string
	// Meta holds extra tags (software, author, serial numbers…) read with the
	// exiftool CLI when it is installed.
	Meta map[string]string
}

// DHashHex renders the perceptual hash.
func (i *Image) DHashHex() string {
	if !i.Hashed {
		return ""
	}
	const hexd = "0123456789abcdef"
	var b [16]byte
	for k := 0; k < 16; k++ {
		b[15-k] = hexd[(i.DHash>>(4*uint(k)))&0xf]
	}
	return string(b[:])
}

// Hamming is the number of differing bits between two perceptual hashes.
func Hamming(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// Similar reports whether two images are almost certainly the same picture.
func Similar(a, b *Image) bool {
	if a.SHA256 == b.SHA256 {
		return true
	}
	return a.Hashed && b.Hashed && Hamming(a.DHash, b.DHash) <= 8
}

// ---------------------------------------------------------------- safety

var errUnsafe = errors.New("refusing to fetch: not a public http(s) address")

var allowPrivate atomic.Bool

// AllowPrivateHostsForTests lets tests fetch from a loopback httptest server.
// Never call it outside tests.
func AllowPrivateHostsForTests(v bool) { allowPrivate.Store(v); netguard.AllowPrivateForTests(v) }

// CheckURL rejects anything that is not an http(s) URL to a public host. Names
// are resolved and every address must be public (basic SSRF/DNS-rebinding guard).
func CheckURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errUnsafe
	}
	if allowPrivate.Load() {
		return nil
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".localhost") {
		return errUnsafe
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if !publicAddr(a) {
			return errUnsafe
		}
		return nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("cannot resolve %s", h)
	}
	for _, ip := range ips {
		a, ok := netip.AddrFromSlice(ip.IP)
		if !ok || !publicAddr(a.Unmap()) {
			return errUnsafe
		}
	}
	return nil
}

func publicAddr(a netip.Addr) bool { return netguard.Public(a) }

// ------------------------------------------------------------------ cache

type cache struct {
	mu    sync.Mutex
	items map[string]*Image
	order []string
	size  int
	max   int
}

var shared = &cache{items: map[string]*Image{}, max: 96 << 20}

func (c *cache) get(u string) *Image {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items[u]
}

func (c *cache) put(img *Image) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[img.URL]; ok {
		return
	}
	c.items[img.URL] = img
	c.order = append(c.order, img.URL)
	c.size += len(img.Data)
	for c.size > c.max && len(c.order) > 0 {
		old := c.order[0]
		c.order = c.order[1:]
		if it, ok := c.items[old]; ok {
			c.size -= len(it.Data)
			delete(c.items, old)
		}
	}
}

// Cached returns an already downloaded picture, or nil. It never fetches.
func Cached(rawURL string) *Image { return shared.get(rawURL) }

// ------------------------------------------------------------------ fetch

// Fetch downloads rawURL (following at most three redirects, re-validating each
// hop), verifies it is an image, and fingerprints it. Results are cached.
func Fetch(ctx context.Context, c *httpx.Client, rawURL string) (*Image, error) {
	if img := shared.get(rawURL); img != nil {
		return img, nil
	}
	cur := rawURL
	for hop := 0; hop < 4; hop++ {
		if err := CheckURL(ctx, cur); err != nil {
			return nil, err
		}
		resp, err := c.Do(ctx, httpx.Request{
			URL: cur, NoRedirect: true, PublicOnly: true, MaxBody: MaxBytes + 1, // the client default (512 KiB) would silently cut larger pictures
			Headers: map[string]string{"Accept": "image/avif,image/webp,image/apng,image/*,*/*;q=0.8", "Sec-Fetch-Dest": "image"},
		})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return nil, errors.New("redirect without Location")
			}
			next, err := url.Parse(cur)
			if err != nil {
				return nil, err
			}
			ref, err := next.Parse(loc)
			if err != nil {
				return nil, err
			}
			cur = ref.String()
			continue
		}
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		img, err := analyse(ctx, rawURL, resp.Body, resp.Header.Get("Content-Type"))
		if err != nil {
			return nil, err
		}
		shared.put(img)
		return img, nil
	}
	return nil, errors.New("too many redirects")
}

func analyse(ctx context.Context, rawURL string, data []byte, declared string) (*Image, error) {
	return analyseMax(ctx, rawURL, data, declared, MaxBytes)
}

// maxPixels bounds what is decoded: a small file can claim a canvas of gigabytes.
const maxPixels = 40_000_000

func analyseMax(ctx context.Context, rawURL string, data []byte, declared string, max int) (*Image, error) {
	if len(data) == 0 {
		return nil, errors.New("empty response")
	}
	if len(data) >= max {
		return nil, errors.New("image too large")
	}
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "image/") {
		// SVG is text; accept it only when the server says so and it looks like SVG.
		if strings.Contains(strings.ToLower(declared), "svg") && bytes.Contains(data[:min(len(data), 512)], []byte("<svg")) {
			ct = "image/svg+xml"
		} else {
			return nil, fmt.Errorf("not an image (%s)", ct)
		}
	}
	sum := sha256.Sum256(data)
	img := &Image{URL: rawURL, ContentType: ct, Bytes: len(data), SHA256: hex.EncodeToString(sum[:]), Data: data}
	// the declared size is read before decoding: a few bytes can claim a gigantic canvas
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && (cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 12000 || cfg.Height > 12000 || int64(cfg.Width)*int64(cfg.Height) > maxPixels) {
		img.Width, img.Height = cfg.Width, cfg.Height
		readEXIF(img)
		return img, nil
	} else if err != nil {
		cfg = image.Config{}
	}
	defer func() { recover() }()
	if m, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		b := m.Bounds()
		img.Width, img.Height = b.Dx(), b.Dy()
		if img.Width >= 2 && img.Height >= 2 {
			img.DHash, img.Hashed = dhash(m), true
		}
	}
	readEXIF(img)
	readExifTool(ctx, img)
	readOCR(ctx, img)
	return img, nil
}

// readEXIF fills GPS position, capture time and camera model when present.
func readEXIF(img *Image) {
	if img.ContentType != "image/jpeg" && img.ContentType != "image/tiff" {
		return
	}
	if !exifSane(img.Data) {
		return
	}
	x, err := exif.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return
	}
	if lat, lon, err := x.LatLong(); err == nil && !(lat == 0 && lon == 0) && !math.IsNaN(lat) && !math.IsNaN(lon) && math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
		img.HasGPS, img.Lat, img.Lon = true, lat, lon
	}
	if t, err := x.DateTime(); err == nil {
		img.Taken = t.Format("2006-01-02 15:04:05")
	}
	var parts []string
	for _, f := range []exif.FieldName{exif.Make, exif.Model} {
		if tg, err := x.Get(f); err == nil {
			if v, err := tg.StringVal(); err == nil && strings.TrimSpace(v) != "" {
				parts = append(parts, strings.TrimSpace(v))
			}
		}
	}
	img.Camera = strings.Join(parts, " ")
}

// dhash is the classic difference hash: shrink to 9x8 luminance cells and
// compare each cell with its right neighbour. Robust to scaling, re-encoding
// and mild colour changes.
func dhash(m image.Image) uint64 {
	b := m.Bounds()
	w, h := b.Dx(), b.Dy()
	var grid [8][9]float64
	for gy := 0; gy < 8; gy++ {
		for gx := 0; gx < 9; gx++ {
			x0, x1 := b.Min.X+gx*w/9, b.Min.X+(gx+1)*w/9
			y0, y1 := b.Min.Y+gy*h/8, b.Min.Y+(gy+1)*h/8
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			stepX, stepY := max(1, (x1-x0)/6), max(1, (y1-y0)/6)
			var sum float64
			n := 0
			for y := y0; y < y1; y += stepY {
				for x := x0; x < x1; x += stepX {
					sum += luma(m.At(x, y))
					n++
				}
			}
			grid[gy][gx] = sum / float64(n)
		}
	}
	var hash uint64
	for gy := 0; gy < 8; gy++ {
		for gx := 0; gx < 8; gx++ {
			hash <<= 1
			if grid[gy][gx] > grid[gy][gx+1] {
				hash |= 1
			}
		}
	}
	return hash
}

func luma(c color.Color) float64 {
	r, g, b, a := c.RGBA()
	if a == 0 {
		return 255 // transparent counts as white so cut-out avatars compare sensibly
	}
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 257
}

// AnalyseBytes fingerprints a picture the operator supplied (an uploaded file): hashes, EXIF, GPS, OCR.
// The picture is cached under upload://<sha16>/<name> so the photo stage and the image proxy treat it like a
// downloaded one, without any network request. maxBytes caps the size (0 = 100 MiB).
func AnalyseBytes(ctx context.Context, name string, data []byte, maxBytes int) (*Image, error) {
	if maxBytes <= 0 {
		maxBytes = 100 << 20
	}
	sum := sha256.Sum256(data)
	clean := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 32 {
			return '_'
		}
		return r
	}, name)
	if len(clean) > 80 {
		clean = clean[len(clean)-80:]
	}
	u := "upload://" + hex.EncodeToString(sum[:8]) + "/" + clean
	if img := shared.get(u); img != nil {
		return img, nil
	}
	img, err := analyseMax(ctx, u, data, "", maxBytes)
	if err != nil {
		return nil, err
	}
	shared.put(img)
	return img, nil
}

var tiffSize = [...]uint64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}

// exifSane refuses TIFF data whose tag counts exceed the file or whose directories loop: goexif multiplies size*count in 32 bits
// and then allocates count items, and follows a directory chain for ever.
func exifSane(data []byte) bool {
	if bytes.HasPrefix(data, []byte("II*\x00")) || bytes.HasPrefix(data, []byte("MM\x00*")) {
		return tiffSane(data)
	}
	for rest := data; ; {
		i := bytes.Index(rest, []byte("Exif\x00\x00"))
		if i < 0 {
			return true
		}
		rest = rest[i+6:]
		if !tiffSane(rest) {
			return false
		}
	}
}

func tiffSane(b []byte) bool {
	if len(b) < 8 {
		return true
	}
	var o binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		o = binary.BigEndian
	}
	todo, seen := []uint32{o.Uint32(b[4:])}, map[uint32]bool{}
	for len(todo) > 0 {
		at := todo[0]
		todo = todo[1:]
		if at == 0 || uint64(at)+2 > uint64(len(b)) {
			continue
		}
		if seen[at] {
			return false
		}
		seen[at] = true
		p, n := int(at)+2, max(0, int(int16(o.Uint16(b[at:]))))
		for ; n > 0 && p+12 <= len(b); n, p = n-1, p+12 {
			id, typ, cnt := o.Uint16(b[p:]), o.Uint16(b[p+2:]), o.Uint32(b[p+4:])
			if int(typ) < len(tiffSize) && tiffSize[typ]*uint64(cnt) > uint64(len(b)) {
				return false
			}
			if id == 0x8769 || id == 0x8825 || id == 0xA005 {
				todo = append(todo, o.Uint32(b[p+8:]))
			}
		}
		if n == 0 && p+4 <= len(b) {
			todo = append(todo, o.Uint32(b[p:]))
		}
	}
	return true
}
