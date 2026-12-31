package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path"
	"strings"

	"brand-manager/internal/profiles"
)

// targetIssues preserves format, dimension and safe-zone diagnostics for
// legacy profile declarations. Pinned deliveries have their own file receipt.
func targetIssues(root *os.Root) []string {
	_, targetIDs, err := profiles.Declared(read(root, ".vrooli/service.json"))
	if err != nil {
		return nil
	}
	var problems []string
	for _, id := range targetIDs {
		profile, ok := profiles.ByID(id)
		if !ok {
			continue
		}
		for _, target := range profile.Targets {
			if target.ID == "manifest" {
				continue
			}
			rel := path.Join(profile.Root, target.Path)
			problems = append(problems, assetIssues(root, rel, target)...)
		}
		if profile.ID == profiles.WebPublicV1.ID {
			problems = append(problems, checkWebPublicWiring(root)...)
		}
	}
	return problems
}

func assetIssues(root *os.Root, rel string, target profiles.Target) []string {
	var problems []string
	raw := read(root, rel)
	if len(raw) == 0 {
		problems = append(problems, fmt.Sprintf("%s: missing", rel))
		return problems
	}

	if sum := sha256.Sum256(raw); placeholderHashes[hex.EncodeToString(sum[:])] != "" {
		problems = append(problems, fmt.Sprintf("%s: placeholder bytes", rel))
	}

	if target.Format == "png" {
		return append(problems, pngIssues(raw, rel, target)...)
	}
	if target.Format == "svg" && !bytes.Contains(raw, []byte("<svg")) {
		problems = append(problems, fmt.Sprintf("%s: not an SVG", rel))
	}
	if target.Format == "ico" && !bytes.HasPrefix(raw, []byte{0x00, 0x00, 0x01, 0x00}) {
		problems = append(problems, fmt.Sprintf("%s: not an ICO", rel))
	}
	if target.Format == "icns" && !bytes.HasPrefix(raw, []byte("icns")) {
		problems = append(problems, fmt.Sprintf("%s: not an ICNS", rel))
	}

	return problems
}

func pngIssues(raw []byte, rel string, target profiles.Target) []string {
	var problems []string
	cfg, format, derr := image.DecodeConfig(bytes.NewReader(raw))
	if derr != nil || format != "png" || cfg.Width > 4096 || cfg.Height > 4096 {
		problems = append(problems, fmt.Sprintf("%s: not a valid PNG", rel))
		return problems
	}
	if target.Width > 0 && (cfg.Width != target.Width || cfg.Height != target.Height) {
		problems = append(problems, fmt.Sprintf("%s: %dx%d, want %dx%d", rel, cfg.Width, cfg.Height, target.Width, target.Height))
	}

	return append(problems, variantIssues(raw, rel, target)...)
}

func variantIssues(raw []byte, rel string, target profiles.Target) []string {
	var problems []string
	if variantIsOpaque(target.Variant) {
		if !pngFullyOpaque(raw) {
			problems = append(problems, fmt.Sprintf("%s: %s variant must be fully opaque", rel, target.Variant))
		}
	}
	if target.Variant == profiles.VariantMaskable {
		if px, ok := maskableOutsideSafeZone(raw); ok && px > 0 {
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

// pngFullyOpaque decodes PNG bytes and reports whether every pixel is opaque.
// A decode failure is reported as opaque so the caller's format/dimension check
// owns that error instead of double-reporting.
func pngFullyOpaque(raw []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return true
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

// maskableOutsideSafeZone decodes a maskable PNG and counts pixels whose colour
// differs from the corner background by more than 16 levels but that lie
// outside the W3C maskable safe zone: a radius of 0.40 x edge around the centre,
// with a 1 px tolerance. It returns (count, true) when the image decoded, so a
// decode failure is not treated as a safe-zone violation.
func maskableOutsideSafeZone(raw []byte) (int, bool) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return 0, true
	}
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
	return outside, true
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
	var problems []string
	manifestRel := path.Join(profiles.WebPublicV1.Root, "site.webmanifest")
	if raw := read(root, manifestRel); len(raw) > 0 {
		var doc struct {
			Icons []struct {
				Src string `json:"src"`
			} `json:"icons"`
		}
		if jerr := json.Unmarshal(raw, &doc); jerr == nil {
			for _, ic := range doc.Icons {
				if strings.HasPrefix(ic.Src, "/") || ic.Src == "" {
					problems = append(problems, fmt.Sprintf("%s: icon src %q must be relative", manifestRel, ic.Src))
				}
			}
		}
	}
	return problems
}
