package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path"
	"strings"

	"brand-manager/internal/contrast"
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
	return path.Join("ui/public", u.Path)
}

func read(root *os.Root, rel string) []byte {
	if rel == "" {
		return nil
	}
	f, e := root.Open(rel)
	if e != nil {
		return nil
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(f, 16<<20))
	if e != nil {
		return nil
	}
	return b
}

type asset struct {
	data    []byte
	mime    string
	starter bool
	faint   string
}

func picture(root *os.Root, href string, measure bool) asset {
	b := read(root, publicPath(href))
	if len(b) == 0 {
		return asset{}
	}
	out := asset{data: b, starter: placeholderHashes[fmt.Sprintf("%x", sha256.Sum256(b))] != ""}
	switch {
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		out.mime = "image/webp"
	case len(b) > 22 && bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		out.mime = "image/x-icon"
	case bytes.Contains(b, []byte("<svg")):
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

func rasterPicture(out asset, measure bool) asset {
	b := out.data
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return asset{}
	}
	out.mime = "image/" + format
	if measure && !out.starter {
		img, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			return asset{}
		}
		out.faint = lowContrast(img)
	}
	return out
}

// SVG paint inspection catches single-colour marks with a transparent canvas.
// Gradients and embedded pictures require visual inspection.
func inspectSVG(b []byte) (string, bool) {
	// Only inspect bounded, self-contained artwork. Reject declarations before
	// parsing so the document cannot define entities or fetch external data.
	const maxSVG = 16 << 20
	if len(b) > maxSVG || bytes.Contains(b, []byte("<!DOCTYPE")) || bytes.Contains(b, []byte("<!ENTITY")) {
		return "", false
	}
	d := xml.NewDecoder(io.LimitReader(bytes.NewReader(b), maxSVG))
	state := svgInspection{light: true, dark: true}
	for {
		token, err := d.Token()
		if err == io.EOF {
			return state.faint(), state.elements > 0
		}
		if err != nil || !state.accept(token) {
			return "", false
		}
	}
}

type svgInspection struct {
	depth, elements int
	light, dark     bool
}

func (s *svgInspection) accept(token xml.Token) bool {
	switch tag := token.(type) {
	case xml.Directive:
		return false
	case xml.EndElement:
		s.depth--
	case xml.StartElement:
		if s.depth == 0 && (s.elements != 0 || tag.Name.Local != "svg") {
			return false
		}
		s.depth++
		s.elements++
		return s.depth <= 128 && s.elements <= 100000 && s.inspectTag(tag)
	}
	return true
}

func (s *svgInspection) inspectTag(tag xml.StartElement) bool {
	switch strings.ToLower(tag.Name.Local) {
	case "script", "foreignobject", "iframe", "object", "embed":
		return false
	}
	for _, a := range tag.Attr {
		key, value := strings.ToLower(a.Name.Local), strings.ToLower(strings.TrimSpace(a.Value))
		if unsafeSVGAttribute(key, value) {
			return false
		}
		if key == "fill" || key == "stroke" {
			s.paint(value)
		}
	}
	return true
}

func unsafeSVGAttribute(key, value string) bool {
	return strings.HasPrefix(key, "on") || strings.Contains(value, "javascript:") ||
		key == "href" && !strings.HasPrefix(value, "#") && !strings.HasPrefix(value, "data:image/")
}

func (s *svgInspection) paint(value string) {
	switch value {
	case "none", "transparent":
		return
	case "white":
		value = "#ffffff"
	case "black":
		value = "#000000"
	}
	rgb, err := contrast.ParseHex(value)
	s.light = s.light && err == nil && contrast.RelativeLuminance(rgb) > .42
	s.dark = s.dark && err == nil && contrast.RelativeLuminance(rgb) < .06
}

func (s svgInspection) faint() string {
	if s.light && !s.dark {
		return "light"
	}
	if s.dark && !s.light {
		return "dark"
	}
	return ""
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
