package ops

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/disintegration/imaging"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Overlay composites a watermark onto the base image. Exactly one of
// p.OverlayImage (an image watermark) or p.Text (a text watermark/annotation)
// must be set. Position anchors the overlay (default bottom-right for
// watermarks); Opacity blends an image overlay (default 1.0); Color/FontSize
// style text.
func Overlay(base image.Image, p *Settings) (image.Image, error) {
	switch {
	case len(p.OverlayImage) > 0 && p.Text != "":
		return nil, fmt.Errorf("ops: overlay accepts either an image or text, not both")
	case len(p.OverlayImage) > 0:
		return overlayImage(base, p)
	case p.Text != "":
		return overlayText(base, p)
	default:
		return nil, fmt.Errorf("ops: overlay requires an overlay image or text")
	}
}

func overlayImage(base image.Image, p *Settings) (image.Image, error) {
	wm, _, err := Decode(p.OverlayImage)
	if err != nil {
		return nil, fmt.Errorf("ops: decode overlay image: %w", err)
	}
	dst := imaging.Clone(base)
	PrepareImageOverlay(wm, p).Draw(dst)
	return dst, nil
}

// ImageOverlay keeps a decoded watermark and its compositing parameters.
type ImageOverlay struct {
	watermark image.Image
	position  string
	opacity   float64
}

// PrepareImageOverlay reuses a decoded image across multiple frames.
func PrepareImageOverlay(watermark image.Image, p *Settings) ImageOverlay {
	opacity := p.Opacity
	if opacity <= 0 {
		opacity = 1
	}
	return ImageOverlay{watermark: watermark, position: p.Position, opacity: opacity}
}

// Draw blends the intersecting patch using the same compositor as still edits.
func (o ImageOverlay) Draw(dst *image.NRGBA) {
	pos := overlayAnchorPoint(o.position, dst.Bounds(), o.watermark.Bounds(), "bottom-right").Add(dst.Bounds().Min)
	area := image.Rectangle{Min: pos, Max: pos.Add(o.watermark.Bounds().Size())}.Intersect(dst.Bounds())
	if area.Empty() {
		return
	}
	patch := imaging.Overlay(dst.SubImage(area), o.watermark, pos, o.opacity)
	draw.Draw(dst, area, patch, patch.Bounds().Min, draw.Src)
}

func overlayText(base image.Image, p *Settings) (image.Image, error) {
	overlay, err := PrepareTextOverlay(p)
	if err != nil {
		return nil, err
	}
	defer overlay.Close()
	dst := imaging.Clone(base)
	overlay.Draw(dst)
	return dst, nil
}

// TextOverlay holds the layout and glyph buffers for repeated drawing. Its
// font face belongs to one caller and must be closed after the final use.
type TextOverlay struct {
	face           font.Face
	ink            *image.Uniform
	text, position string
	bounds         image.Rectangle
	ascent         int
}

// PrepareTextOverlay measures the text and opens a reusable font face.
func PrepareTextOverlay(p *Settings) (*TextOverlay, error) {
	if p.Text == "" {
		return nil, fmt.Errorf("ops: overlay requires text")
	}
	col, err := parseHexColor(p.Color)
	if err != nil {
		return nil, err
	}
	if p.Color == "" {
		col = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	size := p.FontSize
	if size <= 0 {
		size = 24
	}
	face, err := newFontFace(size)
	if err != nil {
		return nil, err
	}
	metrics := face.Metrics()
	return &TextOverlay{
		face: face, ink: image.NewUniform(col), text: p.Text, position: p.Position,
		bounds: image.Rect(0, 0, font.MeasureString(face, p.Text).Ceil(), (metrics.Ascent + metrics.Descent).Ceil()),
		ascent: metrics.Ascent.Ceil(),
	}, nil
}

func (o *TextOverlay) Close() error { return o.face.Close() }

// Draw writes onto a caller-owned raster. The caller must avoid concurrent
// use of the same overlay because the face keeps mutable glyph buffers.
func (o *TextOverlay) Draw(dst *image.NRGBA) {
	pt := overlayAnchorPoint(o.position, dst.Bounds(), o.bounds, "bottom-right").Add(dst.Bounds().Min)
	d := font.Drawer{Face: o.face, Src: o.ink, Dst: dst, Dot: fixed.P(pt.X, pt.Y+o.ascent)}
	d.DrawString(o.text)
}

func newFontFace(size float64) (font.Face, error) {
	ttf, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("ops: parse font: %w", err)
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: size, DPI: 72})
	if err != nil {
		return nil, fmt.Errorf("ops: build font face: %w", err)
	}
	return face, nil
}

// overlayAnchorPoint returns the top-left point to place an inner rect within an
// outer rect for the given position name, with a small margin. Falls back to
// fallback when position is empty.
func overlayAnchorPoint(position string, outer, inner image.Rectangle, fallback string) image.Point {
	const margin = 12
	name := position
	if name == "" {
		name = fallback
	}
	ow, oh := outer.Dx(), outer.Dy()
	iw, ih := inner.Dx(), inner.Dy()
	pt := anchoredPoint(anchorFor(name), ow, oh, iw, ih)
	// Apply margins for edge/corner anchors.
	a := anchorFor(name)
	switch a {
	case imaging.TopLeft, imaging.Left, imaging.BottomLeft:
		pt.X += margin
	case imaging.TopRight, imaging.Right, imaging.BottomRight:
		pt.X -= margin
	}
	switch a {
	case imaging.TopLeft, imaging.Top, imaging.TopRight:
		pt.Y += margin
	case imaging.BottomLeft, imaging.Bottom, imaging.BottomRight:
		pt.Y -= margin
	}
	return pt
}
