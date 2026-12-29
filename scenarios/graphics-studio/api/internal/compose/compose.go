package compose

import (
	"bytes"
	"fmt"
	designfonts "github.com/vrooli/design-fonts"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"strings"

	"graphics-studio/internal/catalog"
)

type (
	DeviceArrangement string
	Region            struct {
		X, Y, Width, Height float64
		Kind                string
	}
)

const (
	DeviceCenter DeviceArrangement = "device_center"
	CaptionAbove DeviceArrangement = "caption_above_device"
	CaptionBelow DeviceArrangement = "caption_below_device"
	CaptionOnly  DeviceArrangement = "caption_only"
)

// ComposeDeviceFrame places a supplied application screenshot into a stable
// device footprint. Capture remains owned by the mobile scenario; this seam
// accepts bytes and returns a composed PNG plus the reserved occlusion region.
func ComposeDeviceFrame(backdropPNG, screenshotPNG []byte, arrangement DeviceArrangement, caption string) ([]byte, Region, error) {
	backdrop, _, err := image.Decode(bytes.NewReader(backdropPNG))
	if err != nil {
		return nil, Region{}, fmt.Errorf("compose: decode backdrop: %w", err)
	}
	screenshot, _, err := image.Decode(bytes.NewReader(screenshotPNG))
	if err != nil {
		return nil, Region{}, fmt.Errorf("compose: decode screenshot: %w", err)
	}
	if arrangement != DeviceCenter && arrangement != CaptionAbove && arrangement != CaptionBelow && arrangement != CaptionOnly {
		return nil, Region{}, fmt.Errorf("compose: unsupported device arrangement %q", arrangement)
	}
	out := image.NewRGBA(backdrop.Bounds())
	draw.Draw(out, out.Bounds(), backdrop, image.Point{}, draw.Src)
	bounds := out.Bounds()
	region := Region{X: .08, Y: .09, Width: .84, Height: .82, Kind: "occlusion"}
	captionBox := Region{X: .06, Y: .04, Width: .88, Height: .17, Kind: "overlay"}
	switch arrangement {
	case CaptionOnly:
		region = Region{X: .08, Y: .18, Width: .84, Height: .64, Kind: "overlay"}
		captionBox = region
	case CaptionAbove:
		region.Y = .25
		region.Height = .7
	case CaptionBelow:
		region.Y = .05
		region.Height = .7
		captionBox.Y = .79
	}
	if arrangement != DeviceCenter {
		if err := drawCaption(out, caption, normalizedRect(bounds, captionBox)); err != nil {
			return nil, Region{}, err
		}
	}
	if arrangement != CaptionOnly {
		target := normalizedRect(bounds, region)
		deviceRect := fit(target, screenshot.Bounds())
		if deviceRect.Empty() {
			return nil, Region{}, fmt.Errorf("compose: target too small for device")
		}
		border := max(1, min(bounds.Dx(), bounds.Dy())/100)
		draw.Draw(out, inflate(deviceRect, border), image.NewUniform(color.RGBA{12, 14, 24, 255}), image.Point{}, draw.Src)
		xdraw.CatmullRom.Scale(out, deviceRect, screenshot, screenshot.Bounds(), draw.Over, nil)
		region = Region{float64(deviceRect.Min.X) / float64(bounds.Dx()), float64(deviceRect.Min.Y) / float64(bounds.Dy()), float64(deviceRect.Dx()) / float64(bounds.Dx()), float64(deviceRect.Dy()) / float64(bounds.Dy()), "occlusion"}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, Region{}, err
	}
	return buf.Bytes(), region, nil
}

func normalizedRect(bounds image.Rectangle, region Region) image.Rectangle {
	return image.Rect(
		bounds.Min.X+int(region.X*float64(bounds.Dx())),
		bounds.Min.Y+int(region.Y*float64(bounds.Dy())),
		bounds.Min.X+int((region.X+region.Width)*float64(bounds.Dx())),
		bounds.Min.Y+int((region.Y+region.Height)*float64(bounds.Dy())),
	)
}

func inflate(rect image.Rectangle, pixels int) image.Rectangle {
	return image.Rect(rect.Min.X-pixels, rect.Min.Y-pixels, rect.Max.X+pixels, rect.Max.Y+pixels)
}

func fit(box, src image.Rectangle) image.Rectangle {
	scale := min(float64(box.Dx())/float64(src.Dx()), float64(box.Dy())/float64(src.Dy()))
	w, h := int(float64(src.Dx())*scale+.5), int(float64(src.Dy())*scale+.5)
	minPt := box.Min.Add(image.Pt((box.Dx()-w)/2, (box.Dy()-h)/2))
	return image.Rectangle{Min: minPt, Max: minPt.Add(image.Pt(w, h))}
}

// Fit one or two centered lines without silently dropping a glyph or clipping the text.
func drawCaption(dst *image.RGBA, caption string, rect image.Rectangle) error {
	words := strings.Fields(caption)
	if len(words) == 0 {
		return nil
	}
	if len(caption) > 512 || rect.Empty() {
		return fmt.Errorf("compose: caption does not fit")
	}
	registry, err := designfonts.Default()
	if err != nil {
		return err
	}
	resolved, err := registry.Resolve("archivo")
	if err != nil {
		return err
	}
	parsed, err := opentype.Parse(resolved.Bytes)
	if err != nil {
		return err
	}
	for size := max(1, rect.Dy()*2/3); size >= 1; size -= max(1, size/12) {
		face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return err
		}
		for _, r := range caption {
			if _, ok := face.GlyphAdvance(r); !ok {
				face.Close()
				return fmt.Errorf("compose: unsupported caption glyph %q", r)
			}
		}
		lineHeight := face.Metrics().Height.Ceil()
		lines := []string{words[0]}
		for _, word := range words[1:] {
			last := len(lines) - 1
			next := lines[last] + " " + word
			if font.MeasureString(face, next).Ceil() <= rect.Dx() {
				lines[last] = next
			} else {
				lines = append(lines, word)
			}
		}
		fits := len(lines) <= 2 && len(lines)*lineHeight <= rect.Dy()
		for _, line := range lines {
			if font.MeasureString(face, line).Ceil() > rect.Dx() {
				fits = false
			}
		}
		if !fits {
			face.Close()
			continue
		}
		draw.Draw(dst, rect, image.NewUniform(color.RGBA{A: 200}), image.Point{}, draw.Over)
		y := rect.Min.Y + (rect.Dy()-len(lines)*lineHeight)/2 + face.Metrics().Ascent.Ceil()
		drawer := font.Drawer{Dst: dst, Src: image.White, Face: face}
		for _, line := range lines {
			drawer.Dot = fixed.P(rect.Min.X+(rect.Dx()-font.MeasureString(face, line).Ceil())/2, y)
			drawer.DrawString(line)
			y += lineHeight
		}
		face.Close()
		return nil
	}
	return fmt.Errorf("compose: caption does not fit")
}

type Brief struct {
	BrandID, Placement, Prompt string
	Seed                       int64
}
type BrandPalette interface {
	ResolveToken(name string) (string, bool)
}
type MapPalette map[string]string

func (m MapPalette) ResolveToken(name string) (string, bool) { v, ok := m[name]; return v, ok }

type (
	Operation struct{ Name, ParamsJSON string }
	Plan      struct {
		StyleID, Strategy     string
		Operations            []Operation
		ResolvedSlots         map[string]string
		ExpectedExecutionPath string
		Executable            bool
	}
)

func Resolve(style catalog.Style, brief Brief, palette BrandPalette, adapter string, adapterCommercialUse bool) (Plan, error) {
	if style.ID == "" || style.Strategy == "" {
		return Plan{}, fmt.Errorf("compose: style and strategy are required")
	}
	if brief.Placement != "" && !contains(style.Placements, brief.Placement) {
		return Plan{}, fmt.Errorf("compose: placement %q is not permitted by style %q", brief.Placement, style.ID)
	}
	if adapter != "" && !adapterCommercialUse {
		return Plan{}, fmt.Errorf("compose: adapter %q forbids commercial use", adapter)
	}
	plan := Plan{StyleID: style.ID, Strategy: style.Strategy, ResolvedSlots: map[string]string{}, Executable: true}
	for _, treatment := range style.Treatments {
		if strings.HasPrefix(treatment, "$brand.") {
			if palette == nil {
				return Plan{}, fmt.Errorf("compose: unresolved palette slot %s", treatment)
			}
			value, ok := palette.ResolveToken(treatment)
			if !ok || strings.TrimSpace(value) == "" {
				return Plan{}, fmt.Errorf("compose: unresolved palette slot %s", treatment)
			}
			plan.ResolvedSlots[treatment] = value
			continue
		}
		plan.Operations = append(plan.Operations, Operation{Name: treatment})
	}
	if len(plan.Operations) == 0 {
		return Plan{}, fmt.Errorf("compose: treatment chain is empty")
	}
	plan.ExpectedExecutionPath = "procedural"
	if style.Strategy == "guided" {
		plan.ExpectedExecutionPath = "scaffold → image-tools inference → treatment"
	}
	if style.Strategy == "synthesized" {
		plan.ExpectedExecutionPath = "image-tools inference → treatment"
	}
	return plan, nil
}

func contains(xs []string, value string) bool {
	for _, x := range xs {
		if x == value {
			return true
		}
	}
	return false
}
