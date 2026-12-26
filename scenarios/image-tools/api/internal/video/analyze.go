package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math/bits"

	"image-tools/internal/analysis"
	"image-tools/internal/opid"
	"image-tools/internal/percepthash"
)

const AnalyzeOperation = opid.VideoAnalyze

type AnalyzeRequest struct {
	TimestampsMS     []int64 `json:"timestamps_ms,omitempty"`
	AllFrames        bool    `json:"all_frames,omitempty"`
	CompareReference bool    `json:"compare_reference,omitempty"`
}

func (a AnalyzeRequest) Validate() error {
	if a.CompareReference && !a.AllFrames {
		return errors.New("compare_reference requires all_frames")
	}
	if a.AllFrames {
		if len(a.TimestampsMS) != 0 {
			return errors.New("all_frames and timestamps_ms are mutually exclusive")
		}
		return nil
	}
	return validateSampleTimestamps(a.TimestampsMS)
}

type FrameAssessment struct {
	RequestedMS   int64                  `json:"requested_timestamp_ms"`
	Quality       analysis.QualityResult `json:"quality"`
	Fingerprint   string                 `json:"perceptual_hash"`
	PriorDistance *int                   `json:"distance_from_previous_sample,omitempty"`
}

type AnalysisReport struct {
	Source     Info              `json:"source"`
	Samples    []FrameAssessment `json:"samples,omitempty"`
	Aggregate  *FrameAggregate   `json:"aggregate,omitempty"`
	Comparison *FrameComparison  `json:"comparison,omitempty"`
}

type FrameAggregate struct {
	Frames                      int     `json:"frames"`
	AnalysisWidth               int     `json:"analysis_width"`
	AnalysisHeight              int     `json:"analysis_height"`
	MeanSharpness               float64 `json:"mean_sharpness"`
	MeanBrightness              float64 `json:"mean_brightness"`
	MeanContrast                float64 `json:"mean_contrast"`
	SoftFrames                  int     `json:"soft_frames"`
	UnderexposedFrames          int     `json:"underexposed_frames"`
	OverexposedFrames           int     `json:"overexposed_frames"`
	MeanAdjacentDistance        float64 `json:"mean_adjacent_perceptual_distance"`
	MaxAdjacentDistance         int     `json:"max_adjacent_perceptual_distance"`
	MaxAdjacentBrightnessChange float64 `json:"max_adjacent_brightness_change"`
}

func (t Tools) Analyze(ctx context.Context, input string, request AnalyzeRequest, source Info) (AnalysisReport, error) {
	if err := request.Validate(); err != nil {
		return AnalysisReport{}, err
	}
	if request.CompareReference {
		return AnalysisReport{}, errors.New("video comparison requires a reference clip")
	}
	if request.AllFrames {
		aggregate, err := t.analyzeAllFrames(ctx, input)
		if err != nil {
			return AnalysisReport{}, err
		}
		return AnalysisReport{Source: source, Aggregate: &aggregate}, nil
	}
	report := AnalysisReport{Source: source, Samples: make([]FrameAssessment, 0, len(request.TimestampsMS))}
	var last uint64
	err := t.visitSamples(ctx, input, source, request.TimestampsMS, "", func(i int, pixels image.Image) error {
		quality, err := analysis.AssessImageQuality(pixels)
		if err != nil {
			return err
		}
		current := percepthash.PHash(pixels)
		sample := FrameAssessment{RequestedMS: request.TimestampsMS[i], Quality: quality, Fingerprint: fmt.Sprintf("%016x", current)}
		if i > 0 {
			distance := bits.OnesCount64(last ^ current)
			sample.PriorDistance = &distance
		}
		report.Samples = append(report.Samples, sample)
		last = current
		return nil
	})
	if err != nil {
		return AnalysisReport{}, err
	}
	return report, nil
}
