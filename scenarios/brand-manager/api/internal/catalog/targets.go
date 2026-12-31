package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"net/url"
	"os"
	"path"
	"strings"

	"brand-manager/internal/brandsurface"
	"brand-manager/internal/profiles"
)

// targetIssues preserves format, dimension and safe-zone diagnostics for
// legacy profile declarations. Pinned deliveries have their own file receipt.
func targetIssues(root *os.Root, data []byte) (problems []string, review string) {
	const service = ".vrooli/service.json"
	resolved, err := profiles.ResolveDeclared(root, data)
	if errors.Is(err, profiles.ErrNoBranding) {
		return nil, ""
	}
	if err != nil {
		return []string{service + ": " + err.Error()}, ""
	}
	for _, profile := range resolved {
		for _, target := range profile.Targets {
			if target.ID == "manifest" {
				continue
			}
			rel := path.Join(profile.Root, target.Path)
			issues, unverified := assetIssues(root, rel, target)
			problems = append(problems, issues...)
			if unverified {
				review = rel
			}
		}
		if profile.ID == profiles.WebPublicV1.ID {
			problems = append(problems, checkWebPublicWiring(root)...)
		}
	}
	return problems, review
}

func assetIssues(root *os.Root, rel string, target profiles.Target) ([]string, bool) {
	raw := read(root, rel)
	if len(raw) == 0 {
		return []string{rel + ": missing or unreadable"}, false
	}
	var problems []string
	if sum := sha256.Sum256(raw); placeholderHashes[hex.EncodeToString(sum[:])] != "" {
		problems = append(problems, rel+": placeholder bytes")
	}
	status := decodedIcon
	switch target.Format {
	case "png":
		problems = append(problems, pngIssues(raw, rel, target)...)
	case "svg":
		if _, ok := inspectSVG(raw); !ok {
			problems = append(problems, rel+": not a usable SVG")
		}
	case "ico":
		status = inspectICO(raw)
	case "icns":
		status = inspectICNS(raw)
	}
	if status == invalidIcon {
		problems = append(problems, rel+": unreadable "+strings.ToUpper(target.Format)+" icon data")
	}
	return problems, status == reviewIcon
}

func pngIssues(raw []byte, rel string, target profiles.Target) []string {
	var problems []string
	img, format := decodeRaster(raw)
	if format != "png" {
		problems = append(problems, fmt.Sprintf("%s: not a valid PNG", rel))
		return problems
	}
	size := img.Bounds().Size()
	if target.Width > 0 && size != image.Pt(target.Width, target.Height) {
		problems = append(problems, fmt.Sprintf("%s: %dx%d, want %dx%d", rel, size.X, size.Y, target.Width, target.Height))
	}

	return append(problems, variantIssues(img, rel, target)...)
}

func variantIssues(img image.Image, rel string, target profiles.Target) []string {
	var problems []string
	if variantIsOpaque(target.Variant) {
		if !pngFullyOpaque(img) {
			problems = append(problems, fmt.Sprintf("%s: %s variant must be fully opaque", rel, target.Variant))
		}
	}
	if target.Variant == profiles.VariantMaskable {
		if px := maskableOutsideSafeZone(img); px > 0 {
			problems = append(problems, fmt.Sprintf("%s: %d pixel(s) of content fall outside the 0.40 safe zone", rel, px))
		}
	}

	return problems
}

// variantIsOpaque reports whether a variant must have no transparent pixels.
// Rounded and vector variants intentionally keep translucent corners.
func variantIsOpaque(v profiles.Variant) bool {
	return v == profiles.VariantFullBleed || v == profiles.VariantMaskable || v == profiles.VariantSocialCard
}

func pngFullyOpaque(img image.Image) bool {
	if opaque, ok := img.(interface{ Opaque() bool }); ok {
		return opaque.Opaque()
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a < 0xffff {
				return false
			}
		}
	}
	return true
}

// Count pixels that differ from the corner background outside the maskable
// safe zone (radius 0.40 of the edge with one pixel of tolerance).
func maskableOutsideSafeZone(img image.Image) int {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	corners := []color.NRGBA{
		color.NRGBAModel.Convert(img.At(b.Min.X, b.Min.Y)).(color.NRGBA),
		color.NRGBAModel.Convert(img.At(b.Max.X-1, b.Min.Y)).(color.NRGBA),
		color.NRGBAModel.Convert(img.At(b.Min.X, b.Max.Y-1)).(color.NRGBA),
		color.NRGBAModel.Convert(img.At(b.Max.X-1, b.Max.Y-1)).(color.NRGBA),
	}
	var bg color.NRGBA
	for _, c := range corners {
		bg.R += c.R / 4
		bg.G += c.G / 4
		bg.B += c.B / 4
	}
	centerX := float64(b.Min.X) + float64(w)/2
	centerY := float64(b.Min.Y) + float64(h)/2
	radius := 0.40*float64(w) + 1
	var outside int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if maxChannelDiff(c, bg) <= 16 {
				continue
			}
			dx := float64(x) - centerX
			dy := float64(y) - centerY
			if math.Hypot(dx, dy) > radius {
				outside++
			}
		}
	}
	return outside
}

func maxChannelDiff(a, b color.NRGBA) int {
	diff := func(x, y uint8) int {
		d := int(x) - int(y)
		if d < 0 {
			return -d
		}
		return d
	}
	best := diff(a.R, b.R)
	if v := diff(a.G, b.G); v > best {
		best = v
	}
	if v := diff(a.B, b.B); v > best {
		best = v
	}
	return best
}

func checkWebPublicWiring(root *os.Root) []string {
	manifestRel := path.Join(profiles.WebPublicV1.Root, "site.webmanifest")
	raw := read(root, manifestRel)
	var doc struct{ Icons []struct{ Src string } }
	switch {
	case len(raw) == 0:
		return []string{manifestRel + ": missing or unreadable"}
	case json.Unmarshal(raw, &doc) != nil:
		return []string{manifestRel + ": invalid manifest"}
	case len(doc.Icons) == 0:
		return []string{manifestRel + ": no icons declared"}
	}
	var problems []string
	for _, ic := range doc.Icons {
		src := strings.TrimSpace(ic.Src)
		rel := manifestIconPath(src)
		if rel == "" {
			problems = append(problems, fmt.Sprintf("%s: icon src %q must be relative", manifestRel, src))
			continue
		}
		if info, err := root.Stat(rel); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			problems = append(problems, fmt.Sprintf("%s: icon %q missing or unreadable", manifestRel, src))
		}
	}
	return problems
}

func manifestIconPath(src string) string {
	u, err := url.Parse(src)
	if err != nil || u.Path == "" || u.IsAbs() || u.Host != "" || strings.HasPrefix(u.Path, "/") {
		return ""
	}
	base := url.URL{Path: brandsurface.PublicURLPrefix}
	return publicPath(base.ResolveReference(u).String())
}
