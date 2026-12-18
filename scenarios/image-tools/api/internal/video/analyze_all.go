package video

import (
	"context"
	"errors"
	"image"
	"math"
	"math/bits"

	"image-tools/internal/analysis"
	"image-tools/internal/percepthash"
)

const analysisScale = "scale=w='min(384,iw)':h='min(384,ih)':force_original_aspect_ratio=decrease"

// Analyze a bounded canvas in display order. Only aggregates leave this process.
func (t Tools) analyzeAllFrames(ctx context.Context, input string) (FrameAggregate, error) {
	var summary frameSummary
	if _, err := t.decodePixelFrames(ctx, frameStreamArgs(input, analysisScale), summary.observe); err != nil {
		return FrameAggregate{}, err
	}
	return summary.aggregate(), nil
}

type frameSummary struct {
	result                                          FrameAggregate
	lastHash                                        uint64
	lastBrightness, sharpness, brightness, contrast float64
	distanceSum                                     int
}

func (s *frameSummary) observe(pixels image.Image) error {
	q, err := analysis.AssessImageQuality(pixels)
	if err != nil {
		return err
	}
	hash := percepthash.PHash(pixels)
	if s.result.Frames == 0 {
		s.result.AnalysisWidth, s.result.AnalysisHeight = q.Width, q.Height
	} else {
		if s.result.AnalysisWidth != q.Width || s.result.AnalysisHeight != q.Height {
			return errors.New("analysis frame geometry changed during decoding")
		}
		distance := bits.OnesCount64(s.lastHash ^ hash)
		s.distanceSum += distance
		s.result.MaxAdjacentDistance = max(s.result.MaxAdjacentDistance, distance)
		s.result.MaxAdjacentBrightnessChange = max(s.result.MaxAdjacentBrightnessChange, math.Abs(q.Brightness-s.lastBrightness))
	}
	s.result.Frames++
	s.sharpness += q.Sharpness
	s.brightness += q.Brightness
	s.contrast += q.Contrast
	if q.Blurry {
		s.result.SoftFrames++
	}
	switch q.Exposure {
	case "underexposed":
		s.result.UnderexposedFrames++
	case "overexposed":
		s.result.OverexposedFrames++
	}
	s.lastHash, s.lastBrightness = hash, q.Brightness
	return nil
}

func (s *frameSummary) aggregate() FrameAggregate {
	result := s.result
	frames := float64(result.Frames)
	result.MeanSharpness = s.sharpness / frames
	result.MeanBrightness = s.brightness / frames
	result.MeanContrast = s.contrast / frames
	if result.Frames > 1 {
		result.MeanAdjacentDistance = float64(s.distanceSum) / (frames - 1)
	}
	return result
}
