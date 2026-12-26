// Package opparams holds the controls consumed by the pixel and model runners.
package opparams

type PlateSpec struct {
	// Optional placement on a collage. An absent rectangle fills the scene.
	X      int    `json:"x,omitempty"`
	Y      int    `json:"y,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Name   string `json:"name,omitempty"`
	Depth  int    `json:"depth,omitempty"`
	Blend  string `json:"blend,omitempty"`
	// Opacity is 0..1. Zero is fully transparent, so a caller wanting the
	// default has to send 1 — the alternative, treating zero as "unset", makes
	// a deliberately hidden plate unexpressible.
	Opacity  float64  `json:"opacity"`
	Distance *float64 `json:"distance,omitempty"`
	// Image is the plate's pixels, set by the handler from a multipart part
	// rather than carried in JSON.
	Image []byte `json:"-"`
}

type LayeredCamera struct {
	X                 float64 `json:"x"`
	Y                 float64 `json:"y"`
	Z                 float64 `json:"z"`
	YawDegrees        float64 `json:"yaw_degrees"`
	PitchDegrees      float64 `json:"pitch_degrees"`
	FocalLengthPixels float64 `json:"focal_length_pixels"`
	RequireOpaque     bool    `json:"require_opaque"`
}

type ParallaxSequence struct {
	Start  LayeredCamera `json:"start"`
	End    LayeredCamera `json:"end"`
	Frames uint32        `json:"frames"`
	FPS    uint32        `json:"fps"`
}
