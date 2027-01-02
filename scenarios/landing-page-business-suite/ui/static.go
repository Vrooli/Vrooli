package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// immutableAsset names files whose address changes with their content: the
// bundler's own output and the product demos built by product-pieces.mjs.
var immutableAsset = regexp.MustCompile(`^/(?:assets/.+-[A-Za-z0-9_-]{8}\.\w+|pieces/[a-z]+-[a-f0-9]{16}/.+)$`)

var compressible = regexp.MustCompile(`^(?:text/|application/(?:javascript|json|manifest\+json|wasm)|image/svg\+xml)`)

// smallestCompressed is the size under which gzip saves less than it costs.
const smallestCompressed = 1024

type compressedFile struct {
	modified time.Time
	size     int64
	once     sync.Once
	body     []byte
}

// staticFiles serves the built files with long-lived caching for the ones that
// never change in place, and compresses text once per file rather than per visit.
type staticFiles struct {
	root  string
	plain http.Handler
	mu    sync.Mutex
	files map[string]*compressedFile
}

func newStaticFiles(root string) *staticFiles {
	return &staticFiles{root: root, plain: http.FileServer(http.Dir(root)), files: map[string]*compressedFile{}}
}

func (s *staticFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := path.Clean("/" + r.URL.Path)
	file := filepath.Join(s.root, filepath.FromSlash(name))
	info, err := os.Stat(file)
	if err != nil || info.IsDir() {
		s.plain.ServeHTTP(w, r)
		return
	}
	if immutableAsset.MatchString(name) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	kind := mime.TypeByExtension(filepath.Ext(name))
	if !compressible.MatchString(kind) || info.Size() < smallestCompressed {
		s.plain.ServeHTTP(w, r)
		return
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(r) || r.Header.Get("Range") != "" {
		s.plain.ServeHTTP(w, r)
		return
	}
	body := s.compressed(name, file, info)
	if body == nil {
		s.plain.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(body))
}

func acceptsGzip(r *http.Request) bool {
	for _, offer := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, weight, _ := strings.Cut(strings.TrimSpace(offer), ";")
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") && strings.ReplaceAll(weight, " ", "") != "q=0" {
			return true
		}
	}
	return false
}

func (s *staticFiles) compressed(name, file string, info os.FileInfo) []byte {
	s.mu.Lock()
	entry := s.files[name]
	if entry == nil || !entry.modified.Equal(info.ModTime()) || entry.size != info.Size() {
		entry = &compressedFile{modified: info.ModTime(), size: info.Size()}
		s.files[name] = entry
	}
	s.mu.Unlock()
	entry.once.Do(func() {
		source, err := os.Open(file)
		if err != nil {
			return
		}
		defer source.Close()
		var out bytes.Buffer
		writer := gzip.NewWriter(&out)
		if _, err := io.Copy(writer, source); err != nil {
			return
		}
		if writer.Close() == nil {
			entry.body = out.Bytes()
		}
	})
	return entry.body
}
