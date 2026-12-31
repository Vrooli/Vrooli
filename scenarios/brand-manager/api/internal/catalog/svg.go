package catalog

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"

	"brand-manager/internal/contrast"
)

const visualReview = "review"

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
			return state.faint(), state.drawable
		}
		if err != nil || !state.accept(token) {
			return "", false
		}
	}
}

type svgInspection struct {
	depth, elements            int
	light, dark                bool
	drawable, complex, painted bool
	paintValue                 string
	mixed                      bool
	emptyPaint                 bool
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
	case "style", "filter", "mask", "pattern", "defs", "clippath", "lineargradient", "radialgradient", "animate", "set", "animatetransform":
		s.complex = true
	case "image", "use":
		s.drawable = true
		s.complex = true
	case "path", "rect", "circle", "ellipse", "line", "polygon", "polyline", "text":
		s.drawable = true
	case "script", "foreignobject", "iframe", "object", "embed":
		return false
	}
	for _, a := range tag.Attr {
		key, value := strings.ToLower(a.Name.Local), strings.ToLower(strings.TrimSpace(a.Value))
		if unsafeSVGAttribute(key, value) {
			return false
		}
		switch key {
		case "style", "opacity", "stroke-opacity", "fill-opacity", "visibility", "display", "clip-path", "mask", "filter":
			s.complex = true
		case "fill", "stroke":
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
		s.emptyPaint = true
		return
	case "white":
		value = "#ffffff"
	case "black":
		value = "#000000"
	}
	rgb, err := contrast.ParseHex(value)
	if err != nil {
		s.complex = true
		return
	}
	if s.painted && s.paintValue != value {
		s.mixed = true
	}
	s.painted = true
	s.paintValue = value
	luminance := contrast.RelativeLuminance(rgb)
	s.light = s.light && luminance > .42
	s.dark = s.dark && luminance < .06
}

func (s svgInspection) faint() string {
	if s.complex || (!s.painted && s.emptyPaint) {
		return visualReview
	}
	// A plain SVG shape without paint declarations defaults to black.
	if !s.painted {
		return "dark"
	}
	if s.light && !s.dark {
		return "light"
	}
	if s.dark && !s.light {
		return "dark"
	}
	if s.mixed {
		return visualReview
	}
	return ""
}
