// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package doc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// The PDF library can recurse without end (stack overflow is a fatal error, not a panic), loop for ever on a cyclic
// page tree and allocate gigabytes for a tiny compressed stream. None of that can be recovered inside the process,
// so every PDF is parsed by a child process of this same binary: it reads the file from stdin, has a memory ceiling
// and a small stack, and is killed after childTimeout. Whatever happens to it, the parent only sees "unreadable PDF".

const (
	childEnv     = "ARGUS_PDF_CHILD" // "text" or "info"; set only by the parent, never documented as a user switch
	childTimeout = 20 * time.Second
	childMemory  = 1 << 30
	childStack   = 64 << 20
)

// childTimeoutFor is a variable so tests can shorten it.
var childLimit = childTimeout

func init() {
	mode := os.Getenv(childEnv)
	if mode == "" {
		return
	}
	os.Exit(runChild(mode, os.Stdin, os.Stdout))
}

// runChild is the whole of the child process: it never touches the network or the disk.
func runChild(mode string, in io.Reader, out io.Writer) int {
	limitMemory(childMemory)
	debug.SetMaxStack(childStack)
	debug.SetMemoryLimit(childMemory * 3 / 4)
	data, err := io.ReadAll(io.LimitReader(in, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return 3
	}
	switch mode {
	case "text":
		t, err := pdfTextLocal(data)
		if err != nil {
			fmt.Fprint(os.Stderr, err.Error())
			return 4
		}
		_, _ = io.WriteString(out, t)
	case "info":
		_ = json.NewEncoder(out).Encode(pdfInfoLocal(data))
	default:
		return 5
	}
	return 0
}

// cap stops a writer at max bytes and reports an error, so a child cannot fill the parent's memory.
type capWriter struct {
	buf bytes.Buffer
	max int
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		return 0, errors.New("output too large")
	}
	return w.buf.Write(p)
}

// runPDFChild runs the child in the given mode and returns its output.
func runPDFChild(data []byte, mode string, maxOut int) ([]byte, error) {
	if len(data) > maxBytes {
		return nil, errors.New("document too large")
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("unreadable PDF: cannot start the reader")
	}
	ctx, cancel := context.WithTimeout(context.Background(), childLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = []string{childEnv + "=" + mode} // nothing else: no keys, no proxy settings, no tool paths
	cmd.Stdin = bytes.NewReader(data)
	out := &capWriter{max: maxOut}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	detach(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("unreadable PDF: took too long")
		}
		return nil, errors.New("unreadable PDF")
	}
	return out.buf.Bytes(), nil
}

func pdfText(data []byte) (string, error) {
	out, err := runPDFChild(data, "text", maxText+1024)
	if err != nil {
		return "", err
	}
	return clip(string(out)), nil
}

// PDFInfo returns the document information dictionary (Author, Title, Creator, Producer, CreationDate, ModDate) as
// the PDF library decodes it (hex strings, octal escapes and UTF-16 included), read in the same contained child. An
// empty map with a nil error means the file has no Info dictionary or is encrypted.
func PDFInfo(data []byte) (map[string]string, error) {
	out, err := runPDFChild(data, "info", 64<<10)
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, errors.New("unreadable PDF")
	}
	return m, nil
}

// pdfTextLocal is the extraction itself; only the child calls it.
func pdfTextLocal(data []byte) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", fmt.Errorf("unreadable PDF: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for i := 1; i <= r.NumPage() && i <= maxPages; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		t, perr := p.GetPlainText(nil)
		if perr != nil {
			continue
		}
		sb.WriteString(t)
		sb.WriteByte('\n')
		if sb.Len() > maxText {
			break
		}
	}
	if strings.TrimSpace(sb.String()) == "" {
		return "", errors.New("no extractable text (scanned image?)")
	}
	return clip(sb.String()), nil
}

func pdfInfoLocal(data []byte) (out map[string]string) {
	out = map[string]string{}
	defer func() { _ = recover() }()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return out
	}
	tr := r.Trailer()
	if !tr.Key("Encrypt").IsNull() {
		return out
	}
	info := tr.Key("Info")
	for _, k := range []string{"Author", "Title", "Creator", "Producer", "CreationDate", "ModDate"} {
		if v := info.Key(k); !v.IsNull() {
			out[k] = strings.TrimSpace(v.Text())
		}
	}
	return out
}
