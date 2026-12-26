package video

import (
	"context"
	"fmt"
	"path/filepath"

	corestorage "github.com/vrooli/api-core/storage"
	"image-tools/internal/analysis"
	"image-tools/internal/opid"
)

const OCROperation = opid.VideoOcr

type TextRequest struct {
	TimestampsMS    []int64 `json:"timestamps_ms"`
	MaxDetectorSide int     `json:"max_detector_side,omitempty"`
}

// ScratchBytes bounds the decoded frames staged for the recognizer.
func (r TextRequest) ScratchBytes() int64 {
	return int64(len(r.TimestampsMS) * maxFrameBytes)
}

func (r TextRequest) Validate() error {
	if r.MaxDetectorSide != 0 && (r.MaxDetectorSide < 640 || r.MaxDetectorSide > 3072) {
		return fmt.Errorf("max_detector_side must be between 640 and 3072 when specified")
	}
	return validateSampleTimestamps(r.TimestampsMS)
}

type TextRegion struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	Bounds     [4]int  `json:"bounds"`
}

type TextSample struct {
	RequestedMS int64        `json:"requested_timestamp_ms"`
	FullText    string       `json:"full_text"`
	Language    string       `json:"language,omitempty"`
	Regions     []TextRegion `json:"regions,omitempty"`
}

type TextReport struct {
	Source  Info         `json:"source"`
	Samples []TextSample `json:"samples"`
}

func (t Tools) RecognizeText(ctx context.Context, input, scratchDir string, request TextRequest, source Info, recognize func(context.Context, []string) ([]analysis.OCRResult, error)) (TextReport, error) {
	if err := request.Validate(); err != nil {
		return TextReport{}, err
	}
	paths := make([]string, 0, len(request.TimestampsMS))
	err := visitSampleCommands(input, source, request.TimestampsMS, "", func(i int, args []string) error {
		path := filepath.Join(scratchDir, fmt.Sprintf("ocr-%02d.png", i))
		_, err := t.decodeFrames(ctx, args, func(frame []byte) error {
			return corestorage.WriteFileAtomic(path, frame, 0600)
		})
		if err != nil {
			return err
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return TextReport{}, err
	}
	results, err := recognize(ctx, paths)
	if err != nil {
		return TextReport{}, err
	}
	if len(results) != len(paths) {
		return TextReport{}, fmt.Errorf("video OCR returned %d results for %d frames", len(results), len(paths))
	}
	report := TextReport{Source: source, Samples: make([]TextSample, 0, len(results))}
	for i, result := range results {
		sample := TextSample{RequestedMS: request.TimestampsMS[i], FullText: result.FullText, Language: result.Language}
		for _, region := range result.Blocks {
			box := region.Box
			sample.Regions = append(sample.Regions, TextRegion{Text: region.Text, Confidence: region.Confidence,
				Bounds: [4]int{box.X, box.Y, box.Width, box.Height}})
		}
		report.Samples = append(report.Samples, sample)
	}
	return report, nil
}
