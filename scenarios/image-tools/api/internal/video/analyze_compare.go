package video

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"math/big"
)

type FrameComparison struct {
	Frames                   int      `json:"frames"`
	MeanRGBAbsoluteError     float64  `json:"mean_rgb_absolute_error"`
	MeanRGBSquaredError      float64  `json:"mean_rgb_squared_error"`
	RGBPSNRDB                *float64 `json:"rgb_psnr_db,omitempty"`
	MaxFrameRGBAbsoluteError float64  `json:"max_frame_rgb_absolute_error"`
	FractionPixelsOver25     float64  `json:"fraction_pixels_over_25"`
	MeanAdjacentLumaError    float64  `json:"mean_adjacent_luma_error"`
}

// CompareFrames pairs already synchronized clips in decoded display order.
// The second decoder advances only when a source frame is available.
func (t Tools) CompareFrames(ctx context.Context, input, reference string, source Info) (AnalysisReport, error) {
	refInfo, err := t.Probe(ctx, reference)
	if err != nil {
		return AnalysisReport{}, fmt.Errorf("probe reference clip: %w", err)
	}
	if err := compareRates(source.AverageRate, refInfo.AverageRate); err != nil {
		return AnalysisReport{}, err
	}
	var summary frameSummary
	var comparison comparisonSummary
	_, err = t.streamPixelFrames(ctx, frameStreamArgs(reference, analysisScale), func(next nextPixelFrame) (int, error) {
		count, err := t.decodePixelFrames(ctx, frameStreamArgs(input, analysisScale), func(pixels image.Image) error {
			expected, err := next()
			if errors.Is(err, io.EOF) {
				return errors.New("reference ended before the source clip")
			}
			if err != nil {
				return fmt.Errorf("decode reference frame: %w", err)
			}
			if err := summary.observe(pixels); err != nil {
				return err
			}
			return comparison.observe(pixels.(*image.NRGBA), expected.(*image.NRGBA))
		})
		if err != nil {
			return count, err
		}
		if _, err := next(); !errors.Is(err, io.EOF) {
			if err != nil {
				return count, fmt.Errorf("finish reference clip: %w", err)
			}
			return count, errors.New("reference has more frames than the source clip")
		}
		return count, nil
	})
	if err != nil {
		return AnalysisReport{}, err
	}
	aggregate, difference := summary.aggregate(), comparison.aggregate()
	return AnalysisReport{Source: source, Aggregate: &aggregate, Comparison: &difference}, nil
}

// Matching average rates rule out a common timeline mismatch but do not prove
// individual presentation timestamps align, especially for variable-rate clips.
func compareRates(first, second string) error {
	parse := func(value string) (*big.Rat, bool) {
		if len(value) == 0 || len(value) > 64 {
			return nil, false
		}
		rate, ok := new(big.Rat).SetString(value)
		return rate, ok && rate.Sign() > 0
	}
	a, aOK := parse(first)
	b, bOK := parse(second)
	if !aOK || !bOK {
		return errors.New("matched clips require known positive average frame rates")
	}
	if a.Cmp(b) != 0 {
		return fmt.Errorf("matched clips require the same average frame rate: %s versus %s", first, second)
	}
	return nil
}

type comparisonSummary struct {
	result                                       FrameComparison
	pixels                                       int64
	rgbError, squaredError, changed, motionError int64
	priorLuma                                    []int16
}

func (s *comparisonSummary) observe(frame, reference *image.NRGBA) error {
	width, height := frame.Rect.Dx(), frame.Rect.Dy()
	if width != reference.Rect.Dx() || height != reference.Rect.Dy() {
		return errors.New("matched clips need the same analysis frame geometry")
	}
	if s.result.Frames == 0 {
		s.priorLuma = make([]int16, width*height)
	}
	var rgbError, squaredError, changed, motionError int64
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			left, right := 4*x+y*frame.Stride, 4*x+y*reference.Stride
			red := int(frame.Pix[left]) - int(reference.Pix[right])
			green := int(frame.Pix[left+1]) - int(reference.Pix[right+1])
			blue := int(frame.Pix[left+2]) - int(reference.Pix[right+2])
			redError, greenError, blueError := absDifference(red), absDifference(green), absDifference(blue)
			rgbError += int64(redError + greenError + blueError)
			squaredError += int64(red*red + green*green + blue*blue)
			if max(redError, greenError, blueError) > 25 {
				changed++
			}
			// The difference of successive luma errors measures disagreement
			// in adjacent-frame change. A constant color offset contributes zero.
			index := x + y*width
			luma := (54*red + 183*green + 19*blue) >> 8
			if s.result.Frames > 0 {
				motionError += int64(absDifference(luma - int(s.priorLuma[index])))
			}
			s.priorLuma[index] = int16(luma)
		}
	}
	s.result.Frames++
	s.pixels += int64(width * height)
	s.rgbError += rgbError
	s.squaredError += squaredError
	s.changed += changed
	s.motionError += motionError
	s.result.MaxFrameRGBAbsoluteError = max(s.result.MaxFrameRGBAbsoluteError, float64(rgbError)/float64(3*width*height))
	return nil
}

func absDifference(value int) int {
	return max(value, -value)
}

func (s *comparisonSummary) aggregate() FrameComparison {
	result := s.result
	result.MeanRGBAbsoluteError = float64(s.rgbError) / float64(3*s.pixels)
	result.MeanRGBSquaredError = float64(s.squaredError) / float64(3*s.pixels)
	if result.MeanRGBSquaredError > 0 {
		value := 10 * math.Log10(255*255/result.MeanRGBSquaredError)
		result.RGBPSNRDB = &value
	}
	result.FractionPixelsOver25 = float64(s.changed) / float64(s.pixels)
	if result.Frames > 1 {
		result.MeanAdjacentLumaError = float64(s.motionError) / float64(s.pixels-s.pixels/int64(result.Frames))
	}
	return result
}
