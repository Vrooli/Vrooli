package shops

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/mux"
	repocontract "github.com/vrooli/repo-contract-go"
)

// Icon keeps the PNG download separate from an opt-in display fallback.
// A generated mark must never stand in for an assigned store asset.
func Icon(w http.ResponseWriter, r *http.Request) {
	repo, err := repocontract.ResolveRepoRoot()
	if err != nil {
		http.Error(w, "Cannot locate the app directory.", http.StatusServiceUnavailable)
		return
	}
	contract, err := repocontract.LoadDefault(repo)
	if err != nil {
		http.Error(w, "Cannot read the app directory.", http.StatusServiceUnavailable)
		return
	}
	dir, err := contract.ScenarioRoot(repo, mux.Vars(r)["app"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	display := r.URL.Query().Get("fallback") == "initials"
	data := readIcon(dir, display)
	if display && data == nil {
		root, err := os.OpenRoot(dir)
		if err == nil {
			defer root.Close()
			if st, err := root.Stat(".vrooli/service.json"); err == nil && st.Mode().IsRegular() {
				w.Header().Set("Content-Type", "image/svg+xml")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
				w.Header().Set("Cache-Control", "private, max-age=300")
				_, _ = io.WriteString(w, initialsIcon(mux.Vars(r)["app"]))
				return
			}
		}
	}
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "icon.png", time.Time{}, bytes.NewReader(data))
}

// Read through a rooted handle so links cannot escape the app directory.
func readIcon(dir string, display bool) []byte {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	for _, file := range []string{"ui/public/public/icon-192.png", "ui/public/public/icon-512.png", "ui/public/icon-192.png", "ui/public/icon-512.png"} {
		f, err := root.Open(file)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, 1<<20))
		closeErr := f.Close()
		if err != nil || closeErr != nil || len(data) == 1<<20 {
			continue
		}

		if clean := cleanIcon(data, display); clean != nil {
			return clean
		}
	}
	return nil
}

func cleanIcon(data []byte, display bool) []byte {
	info, err := png.DecodeConfig(bytes.NewReader(data))
	if err == nil && info.Width == info.Height && info.Width <= 1024 {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		if display && flatIcon(img) {
			return nil
		}
		var clean bytes.Buffer
		if png.Encode(&clean, img) == nil {
			return clean.Bytes()
		}
	}

	return nil
}

// A scaffold can supply a flat grey square or a fully transparent PNG.
func flatIcon(img image.Image) bool {
	bounds := img.Bounds()
	first := img.At(bounds.Min.X, bounds.Min.Y)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if img.At(x, y) != first {
				return false
			}
		}
	}
	return true
}

// Only ASCII letters and digits reach the SVG text node. No scenario
// manifest or caller-provided markup is embedded in this image.
func initialsIcon(id string) string {
	colors := [...]string{"#C93A22", "#0F706F", "#4A2545", "#2436C9", "#8A5A00", "#2F6B3C"}
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(id))
	letters := ""
	for _, part := range strings.FieldsFunc(strings.ToUpper(id), func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') }) {
		letters += part[:1]
		if len(letters) == 2 {
			break
		}
	}
	if letters == "" {
		letters = "?"
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="%s"/><text x="32" y="43" fill="white" font-family="sans-serif" font-weight="bold" font-size="30" text-anchor="middle">%s</text></svg>`, colors[int(hash.Sum32()%uint32(len(colors)))], letters)
}
