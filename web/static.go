// Package web serves Slynk's embedded front end.
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
)

//go:embed all:public
var files embed.FS

// Static serves the embedded assets with ETags and cached gzip.
type Static struct {
	fsys fs.FS
	mu   sync.Mutex
	memo map[string]*asset
}

type asset struct {
	raw, gz []byte
	etag    string
	ctype   string
}

// NewStatic returns the handler for the embedded UI.
func NewStatic() *Static {
	sub, _ := fs.Sub(files, "public")
	return &Static{fsys: sub, memo: map[string]*asset{}}
}

func (s *Static) load(name string) *asset {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.memo[name]; ok {
		return a
	}
	raw, err := fs.ReadFile(s.fsys, name)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(raw)
	a := &asset{raw: raw, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, ctype: mime.TypeByExtension(path.Ext(name))}
	if a.ctype == "" {
		a.ctype = http.DetectContentType(raw)
	}
	if strings.HasPrefix(a.ctype, "text/") || strings.Contains(a.ctype, "javascript") || strings.Contains(a.ctype, "json") || strings.Contains(a.ctype, "svg") || strings.HasSuffix(name, ".webmanifest") {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		if buf.Len() < len(raw) {
			a.gz = buf.Bytes()
		}
	}
	s.memo[name] = a
	return a
}

func (s *Static) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	a := s.load(name)
	if a == nil {
		// Single-page app: unknown paths without a file extension get the app shell.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
		a = s.load(name)
	}
	h := w.Header()
	h.Set("ETag", a.etag)
	h.Set("Content-Type", a.ctype)
	h.Set("Vary", "Accept-Encoding")
	if strings.HasPrefix(name, "fonts/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == a.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := a.raw
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = a.gz
	}
	_, _ = w.Write(body)
}
