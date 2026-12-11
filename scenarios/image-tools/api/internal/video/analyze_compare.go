package video

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"math/big"
	"os/exec"
	"strconv"
	"strings"
)

type FrameComparison struct {
	Frames                   int      `json:"frames"`
	MeanRGBAbsoluteError     float64  `json:"mean_rgb_absolute_error"`
	MeanRGBSquaredError      float64  `json:"mean_rgb_squared_error"`
	RGBPSNRDB                *float64 `json:"rgb_psnr_db,omitempty"`
	MaxFrameRGBAbsoluteError float64  `json:"max_frame_rgb_absolute_error"`
	FractionPixelsOver25     float64  `json:"fraction_pixels_over_25"`
	MeanAdjacentLumaError    float64  `json:"mean_adjacent_luma_error"`
	MaxAdjacentLumaError     float64  `json:"max_adjacent_luma_error"`
	// MaxAdjacentLumaFrame is the zero-based index of the later frame in the
	// worst transition. Omitted for a single-frame comparison.
	MaxAdjacentLumaFrame *int `json:"max_adjacent_luma_frame,omitempty"`
	// MaxLocalAdjacentLuma summarizes the worst occupied cell of an 8x8
	// analysis-canvas grid across all frame transitions.
	MaxLocalAdjacentLuma *LocalTransition `json:"max_local_adjacent_luma,omitempty"`
}

type LocalTransition struct {
	Error  float64 `json:"error"`
	Frame  int     `json:"frame"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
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
	expectedFrames, err := t.compareFrameTimes(ctx, input, reference)
	if err != nil {
		return AnalysisReport{}, err
	}
	var summary frameSummary
	var comparison comparisonSummary
	count, err := t.streamPixelFrames(ctx, frameStreamArgs(reference, analysisScale), func(next nextPixelFrame) (int, error) {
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
	if count != expectedFrames {
		return AnalysisReport{}, errors.New("decoded frame count does not match probed frame timestamps")
	}
	aggregate, difference := summary.aggregate(), comparison.aggregate()
	return AnalysisReport{Source: source, Aggregate: &aggregate, Comparison: &difference}, nil
}

// Matching average rates rule out a common timeline mismatch; individual
// presentation times are checked separately.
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

// compareFrameTimes compares presentation times relative to each stream's
// first frame. A millisecond allows ordinary container time-base rounding while
// rejecting materially different frame schedules, including variable-rate clips
// with identical average rates. This does not validate audio synchronization.
func (t Tools) compareFrameTimes(ctx context.Context, input, reference string) (int, error) {
	first, err := t.frameTimes(ctx, input)
	if err != nil {
		return 0, fmt.Errorf("probe source frame times: %w", err)
	}
	second, err := t.frameTimes(ctx, reference)
	if err != nil {
		return 0, fmt.Errorf("probe reference frame times: %w", err)
	}
	if len(first) != len(second) {
		return 0, errors.New("matched clips require the same number of frame timestamps")
	}
	for i := range first {
		if math.Abs((first[i]-first[0])-(second[i]-second[0])) > 0.001 {
			return 0, fmt.Errorf("matched clips require aligned frame timestamps: frame %d differs", i)
		}
	}
	return len(first), nil
}

// frameTimes reads at most the same number of frames accepted by the decoder.
// ffprobe emits one CSV row per frame; side data can add a trailing comma.
func (t Tools) frameTimes(ctx context.Context, path string) ([]float64, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-v", "error", "-max_alloc", "67108864", "-probesize", "8388608", "-analyzeduration", "5000000"}
	args = append(args, inputOptions...)
	args = append(args, "-select_streams", "v:0", "-show_entries", "frame=best_effort_timestamp_time", "-of", "csv=p=0", "-i", path)
	cmd := exec.CommandContext(ctx, t.ffprobe, args...)
	var diagnostic bytes.Buffer
	cmd.Stderr = &limitedBuffer{buffer: &diagnostic, remaining: 4096}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var times []float64
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		row := strings.TrimSpace(scanner.Text())
		if row == "" {
			continue
		}
		value, _, _ := strings.Cut(row, ",")
		seconds, parseErr := strconv.ParseFloat(value, 64)
		if parseErr != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || len(times) >= maxStreamFrames || len(times) > 0 && seconds < times[len(times)-1] {
			cancel()
			_ = cmd.Wait()
			return nil, errors.New("invalid or excessive frame timestamps")
		}
		times = append(times, seconds)
	}
	if err := scanner.Err(); err != nil {
		cancel()
		_ = cmd.Wait()
		return nil, fmt.Errorf("read frame timestamps: %w", err)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("probe frame timestamps: %w: %s", err, diagnostic.String())
	}
	if len(times) == 0 {
		return nil, errors.New("clip has no frame timestamps")
	}
	return times, nil
}

type comparisonSummary struct {
	result                                       FrameComparison
	pixels                                       int64
	rgbError, squaredError, changed, motionError int64
	priorLuma                                    []int16
	tileX                                        []uint8
	width, height                                int
}

func (s *comparisonSummary) observe(frame, reference *image.NRGBA) error {
	width, height := frame.Rect.Dx(), frame.Rect.Dy()
	if width <= 0 || height <= 0 {
		return errors.New("matched clips need non-empty analysis frames")
	}
	if width != reference.Rect.Dx() || height != reference.Rect.Dy() {
		return errors.New("matched clips need the same analysis frame geometry")
	}
	if s.result.Frames == 0 {
		s.priorLuma = make([]int16, width*height)
		s.tileX = make([]uint8, width)
		for x := range s.tileX {
			s.tileX[x] = uint8(x * 8 / width)
		}
		s.width, s.height = width, height
	} else if width != s.width || height != s.height {
		return errors.New("analysis frame geometry changed during comparison")
	}
	var rgbError, squaredError, changed, motionError int64
	var localError, localCount [64]int64
	for y := 0; y < height; y++ {
		tileRow := (y * 8 / height) * 8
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
				delta := int64(absDifference(luma - int(s.priorLuma[index])))
				motionError += delta
				tile := tileRow + int(s.tileX[x])
				localError[tile] += delta
				localCount[tile]++
			}
			s.priorLuma[index] = int16(luma)
		}
	}
	if s.result.Frames > 0 {
		for tile, count := range localCount {
			if count == 0 {
				continue
			}
			value := float64(localError[tile]) / float64(count)
			if s.result.MaxLocalAdjacentLuma == nil || value > s.result.MaxLocalAdjacentLuma.Error {
				col, row := tile%8, tile/8
				x0, x1 := (col*width+7)/8, ((col+1)*width+7)/8
				y0, y1 := (row*height+7)/8, ((row+1)*height+7)/8
				s.result.MaxLocalAdjacentLuma = &LocalTransition{Error: value, Frame: s.result.Frames, X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
			}
		}
		frameError := float64(motionError) / float64(width*height)
		if s.result.MaxAdjacentLumaFrame == nil || frameError > s.result.MaxAdjacentLumaError {
			frameIndex := s.result.Frames
			s.result.MaxAdjacentLumaError = frameError
			s.result.MaxAdjacentLumaFrame = &frameIndex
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
