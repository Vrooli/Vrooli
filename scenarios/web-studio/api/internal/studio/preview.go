package studio

import (
	"context"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (s *Studio) imageDimensions(path string) string {
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		if cfg, _, err := image.DecodeConfig(f); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			return fmt.Sprintf("%d × %d", cfg.Width, cfg.Height)
		}
	}
	if w, h := webpDimensions(path); w > 0 && h > 0 {
		return fmt.Sprintf("%d × %d", w, h)
	}
	if out, err := exec.Command("python3", "-c", `from PIL import Image; import sys; im=Image.open(sys.argv[1]); print(f"{im.width} × {im.height}")`, path).Output(); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			return v
		}
	}
	return "image asset"
}

func webpDimensions(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	buf := make([]byte, 64)
	n, _ := f.Read(buf)
	buf = buf[:n]
	if n < 30 || string(buf[0:4]) != "RIFF" || string(buf[8:12]) != "WEBP" {
		return 0, 0
	}
	chunk := string(buf[12:16])
	switch chunk {
	case "VP8X":
		w := 1 + int(buf[24]) | int(buf[25])<<8 | int(buf[26])<<16
		h := 1 + int(buf[27]) | int(buf[28])<<8 | int(buf[29])<<16
		return w, h
	case "VP8L":
		if buf[20] != 0x2f {
			return 0, 0
		}
		bits := binary.LittleEndian.Uint32(buf[21:25])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1
	case "VP8 ":
		if n < 30 {
			return 0, 0
		}
		w := int(binary.LittleEndian.Uint16(buf[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(buf[28:30]) & 0x3fff)
		return w, h
	}
	return 0, 0
}

func (s *Studio) versionSnapshotDir(versionID string) string {
	return filepath.Join(s.dataDir, "versions", versionID)
}

func safeJoin(root, rel string) (string, bool) {
	rel = filepath.FromSlash(strings.TrimPrefix(rel, "/"))
	clean := filepath.Clean(rel)
	if clean == "." {
		return root, true
	}
	full := filepath.Join(root, clean)
	r, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(r, "..") || filepath.IsAbs(r) {
		return "", false
	}
	return full, true
}

func contentTypeFor(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".avif":
		return "image/avif"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".vtt":
		return "text/vtt; charset=utf-8"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".wav":
		return "audio/wav"
	case ".pdf":
		return "application/pdf"
	case ".wasm":
		return "application/wasm"
	case ".riv":
		return "application/octet-stream"
	case ".txt", ".md":
		return "text/plain; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

func writeFileResponse(w http.ResponseWriter, r *http.Request, path string) {
	file, err := os.Open(path)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", contentTypeFor(path))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.Header().Set("Cache-Control", "no-store")
	// Review players seek by byte range. Stream from the snapshot without buffering the full movie.
	http.ServeContent(w, r, filepath.Base(path), time.Time{}, file)
}

func (s *Studio) thumbnailPath(ctx context.Context, versionID string) string {
	dir := filepath.Join(s.dataDir, "captures", versionID)
	for _, name := range []string{"thumb.webp", "thumb.png", "desktop.webp", "desktop.png"} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// image version fallback: its own asset
	if media, entry, err := s.versionEntry(ctx, versionID); err == nil && media == "image" && entry != "" {
		if full, ok := safeJoin(s.versionSnapshotDir(versionID), entry); ok {
			if st, err := os.Stat(full); err == nil && !st.IsDir() {
				return full
			}
		}
	}
	return ""
}

func (s *Studio) handleThumbnail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path := s.thumbnailPath(r.Context(), id)
	if path == "" {
		http.Error(w, "no thumbnail", http.StatusNotFound)
		return
	}
	writeFileResponse(w, r, path)
}

func (s *Studio) handleCaptureArtifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	dir := filepath.Join(s.dataDir, "captures", id)
	full, ok := safeJoin(dir, name)
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	writeFileResponse(w, r, full)
}

func (s *Studio) handlePreview(w http.ResponseWriter, r *http.Request) {
	versionID := r.PathValue("id")
	rel := r.PathValue("path")
	_, entry, err := s.versionEntry(r.Context(), versionID)
	if err != nil {
		http.Error(w, "version not found", http.StatusNotFound)
		return
	}
	if strings.TrimSpace(rel) == "" {
		rel = entry
	}
	// Prevent traversal / leading slashes
	rel = strings.TrimPrefix(rel, "/")
	root := s.versionSnapshotDir(versionID)
	full, ok := safeJoin(root, rel)
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if st, err := os.Stat(full); err != nil || st.IsDir() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	// For HTML preview, strip nothing; the parent srcdoc wrapper owns CSP/sandbox.
	writeFileResponse(w, r, full)
}
