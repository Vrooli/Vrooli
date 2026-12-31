package catalog

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"path"
	"strings"

	"brand-manager/internal/brandsurface"
	_ "golang.org/x/image/webp"
)

// Only local public assets named by the page can become catalog images.
func publicPath(href string) string {
	u, e := url.Parse(strings.TrimSpace(href))
	if e != nil || u.IsAbs() || u.Host != "" || u.Path == "" || strings.Contains(u.Path, "\\") {
		return ""
	}
	for part := range strings.SplitSeq(u.Path, "/") {
		if part == ".." {
			return ""
		}
	}
	return path.Join(brandsurface.RootAssetSourceDir, u.Path)
}

type asset struct {
	data       []byte
	mime       string
	starter    bool
	unverified bool
	faint      string
}

func picture(root *os.Root, href string, measure bool) asset {
	b := read(root, publicPath(href))
	if len(b) == 0 {
		return asset{}
	}
	out := asset{data: b, starter: placeholderHashes[fmt.Sprintf("%x", sha256.Sum256(b))] != ""}
	switch {
	case bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		status := inspectICO(b)
		if status == invalidIcon {
			return asset{}
		}
		out.unverified = status == reviewIcon
		out.mime = "image/x-icon"
		out.faint = visualReview
	case bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))), []byte("<")):
		faint, ok := inspectSVG(b)
		if !ok {
			return asset{}
		}
		out.mime = "image/svg+xml"
		out.faint = faint
	default:
		return rasterPicture(out, measure)
	}
	return out
}

// The header bounds memory use. Decode through the pixel data even for
// social and phone images, where contrast is irrelevant but corruption matters.
func decodeRaster(b []byte) (image.Image, string) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, ""
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || !hasVisiblePixel(img) {
		return nil, ""
	}
	return img, format
}

func hasVisiblePixel(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, alpha := img.At(x, y).RGBA(); alpha != 0 {
				return true
			}
		}
	}
	return false
}

func rasterPicture(out asset, measure bool) asset {
	img, format := decodeRaster(out.data)
	if img == nil {
		return asset{}
	}
	out.mime = "image/" + format
	if measure && !out.starter {
		out.faint = lowContrast(img)
	}
	return out
}

// Measure the share of the canvas visibly separated from each tab colour,
// compositing premultiplied RGBA onto a white and a charcoal surface.
func lowContrast(img image.Image) string {
	b := img.Bounds()
	light, dark := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, blue, a := img.At(x, y).RGBA()
			lum := (2126*r + 7152*g + 722*blue) / 10000
			if lum+65535-a < 50000 {
				light++
			}
			if lum+(65535-a)/8 > 20000 {
				dark++
			}
		}
	}
	if light*100 < b.Dx()*b.Dy()*3 {
		return "light"
	}
	if dark*100 < b.Dx()*b.Dy()*3 {
		return "dark"
	}
	return ""
}
