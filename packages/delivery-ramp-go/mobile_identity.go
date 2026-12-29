package deliveryramp

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var androidPreviewVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+.~-]{0,127}$`)
var mobileVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}$`)

// MobileIdentity validates shared store inputs before either platform starts
// a signing tool. Preview projects may omit identity and artwork.
func MobileIdentity(req BuildRequest, idKey string) (image.Image, error) {
	p := req.Parameters
	if p["store_prep"] != "" && p["store_prep"] != "true" && p["store_prep"] != "false" {
		return nil, fmt.Errorf("store_prep must be true or false")
	}
	strict := p["store_prep"] == "true"
	if strict {
		for _, k := range []string{idKey, "app_name", "version_name", "version_code"} {
			if strings.TrimSpace(p[k]) == "" {
				return nil, fmt.Errorf("store preparation requires %s", k)
			}
		}
		if strings.TrimSpace(p[idKey]) == "com.vrooli.generated.app" || p["distribution"] == "sideload" {
			return nil, fmt.Errorf("store preparation needs a dedicated app identity and store distribution")
		}
		info, err := os.Lstat(filepath.Join(req.SourceRef, "index.html"))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, fmt.Errorf("store preparation needs a nonempty index.html")
		}
	}
	if strings.IndexFunc(p["app_name"], unicode.IsControl) >= 0 {
		return nil, fmt.Errorf("invalid app name")
	}
	if v := p["version_name"]; v != "" && !mobileVersion.MatchString(v) && (strict || idKey != "package_name" || !androidPreviewVersion.MatchString(v)) {
		return nil, fmt.Errorf("version_name needs one to three numeric components")
	}
	if c := p["version_code"]; c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 1 || n > 2100000000 || strconv.Itoa(n) != c {
			return nil, fmt.Errorf("invalid version_code")
		}
	}
	path := filepath.Join(req.SourceRef, "mobile-icon.png")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) && !strict {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 10<<20 {
		return nil, fmt.Errorf("provide mobile-icon.png in the web bundle (up to 10 MiB)")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	cfg, err := png.DecodeConfig(file)
	if err != nil || cfg.Width != 1024 || cfg.Height != 1024 {
		return nil, fmt.Errorf("mobile-icon.png must be a 1024 by 1024 PNG")
	}
	if _, err = file.Seek(0, 0); err != nil {
		return nil, err
	}
	img, err := png.Decode(file)
	if err != nil {
		return nil, err
	}
	opaque, ok := img.(interface{ Opaque() bool })
	if !ok || !opaque.Opaque() {
		return nil, fmt.Errorf("mobile-icon.png must be opaque")
	}
	return img, nil
}

// WriteMobileIcon takes an opaque 1024px master and averages the source pixels
// for each destination pixel. Re-encoding removes any source alpha channel.
func WriteMobileIcon(path string, img image.Image, size int) error {
	if img == nil || size < 1 || size > 1024 || img.Bounds() != image.Rect(0, 0, 1024, 1024) {
		return fmt.Errorf("invalid mobile icon dimensions")
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, n uint32
			for j := y * 1024 / size; j < (y+1)*1024/size; j++ {
				for i := x * 1024 / size; i < (x+1)*1024/size; i++ {
					a, c, d, _ := img.At(i, j).RGBA()
					r += a >> 8
					g += c >> 8
					b += d >> 8
					n++
				}
			}
			out.SetRGBA(x, y, color.RGBA{R: uint8(r / n), G: uint8(g / n), B: uint8(b / n), A: 255})
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = png.Encode(f, out)
	if closeErr := f.Close(); err == nil {
		return closeErr
	}
	return err
}
