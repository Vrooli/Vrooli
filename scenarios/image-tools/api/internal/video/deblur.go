package video

import (
	"errors"
)

// DeblurRequest selects a constant output rate for the frame-based candidate.
// The bounded workload reflects the current 720p CPU experiment, not a quality
// or temporal-coherence guarantee.
type DeblurRequest struct {
	FPS int `json:"fps"`
}

func (d DeblurRequest) Validate() error {
	if d.FPS < 1 || d.FPS > 24 {
		return errors.New("video deblur requires a frame rate between 1 and 24")
	}
	return nil
}

func (d DeblurRequest) ValidateSource(source Info) error {
	if (source.DurationMS*int64(d.FPS)+999)/1000 > 96 || max(source.Width, source.Height) > 1280 || source.Width*source.Height > 1280*720 {
		return errors.New("video deblur requires up to 96 frames at the selected rate and a canvas up to 720p by area")
	}
	return nil
}
