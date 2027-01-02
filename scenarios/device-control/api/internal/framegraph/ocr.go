package framegraph

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
)

type OCRWord struct {
	Text       string
	Left       int
	Top        int
	Width      int
	Height     int
	Confidence float64
	Line       int
}

// ParseTesseractTSVOutput parses tesseract TSV into text, lines, words, confidence.
func ParseTesseractTSVOutput(raw string, minConfidence float64) (string, []string, []OCRWord, float64) {
	lines := []string{}
	lineIDs := map[string]int{}
	var words []OCRWord
	rows := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for index, row := range rows {
		if strings.TrimSpace(row) == "" || (index == 0 && strings.HasPrefix(row, "level\t")) {
			continue
		}
		fields := strings.SplitN(row, "\t", 12)
		if len(fields) < 12 {
			continue
		}
		level, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil || level != 5 {
			continue
		}
		text := strings.TrimSpace(fields[11])
		if text == "" {
			continue
		}
		confidence, err := strconv.ParseFloat(strings.TrimSpace(fields[10]), 64)
		if err != nil || confidence < minConfidence {
			continue
		}
		left, leftErr := strconv.Atoi(strings.TrimSpace(fields[6]))
		top, topErr := strconv.Atoi(strings.TrimSpace(fields[7]))
		width, widthErr := strconv.Atoi(strings.TrimSpace(fields[8]))
		height, heightErr := strconv.Atoi(strings.TrimSpace(fields[9]))
		if leftErr != nil || topErr != nil || widthErr != nil || heightErr != nil {
			continue
		}
		key := fields[2] + "/" + fields[3] + "/" + fields[4]
		lineID, exists := lineIDs[key]
		if !exists {
			lineID = len(lines)
			lineIDs[key] = lineID
			lines = append(lines, "")
		}
		if lines[lineID] != "" {
			lines[lineID] += " "
		}
		lines[lineID] += text
		words = append(words, OCRWord{
			Text: text, Left: left, Top: top, Width: width, Height: height,
			Confidence: confidence, Line: lineID,
		})
	}
	text := strings.Join(lines, "\n")
	weighted, weight := 0.0, 0
	for _, word := range words {
		length := len([]rune(word.Text))
		weighted += word.Confidence * float64(length)
		weight += length
	}
	confidence := 0.0
	if weight > 0 {
		confidence = weighted / float64(weight)
	}
	return text, lines, words, confidence
}

func cropNearestScale(img image.Image, roi []float64, scale int) (*image.RGBA, int, int) {
	bounds := img.Bounds()
	cropX0 := bounds.Min.X + int(math.Round(roi[0]*float64(bounds.Dx())/LogicalWidth))
	cropY0 := bounds.Min.Y + int(math.Round(roi[1]*float64(bounds.Dy())/LogicalHeight))
	cropX1 := bounds.Min.X + int(math.Round((roi[0]+roi[2])*float64(bounds.Dx())/LogicalWidth))
	cropY1 := bounds.Min.Y + int(math.Round((roi[1]+roi[3])*float64(bounds.Dy())/LogicalHeight))
	if cropX0 < bounds.Min.X {
		cropX0 = bounds.Min.X
	}
	if cropY0 < bounds.Min.Y {
		cropY0 = bounds.Min.Y
	}
	if cropX1 > bounds.Max.X {
		cropX1 = bounds.Max.X
	}
	if cropY1 > bounds.Max.Y {
		cropY1 = bounds.Max.Y
	}
	cropW, cropH := cropX1-cropX0, cropY1-cropY0
	if cropW <= 0 || cropH <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), 1, 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, cropW*scale, cropH*scale))
	for y := 0; y < cropH; y++ {
		for x := 0; x < cropW; x++ {
			pixel := img.At(cropX0+x, cropY0+y)
			for sy := 0; sy < scale; sy++ {
				for sx := 0; sx < scale; sx++ {
					dst.Set(x*scale+sx, y*scale+sy, pixel)
				}
			}
		}
	}
	return dst, cropW, cropH
}

func tesseractBinary() string {
	if configured := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_BENCHMARK_TESSERACT")); configured != "" {
		return configured
	}
	return "tesseract"
}

func clipText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

// OCRImage runs bounded local tesseract OCR over one frame ROI.
func OCRImage(ctx context.Context, cfg OCRConfig, img image.Image) (map[string]any, error) {
	roi := cfg.ROI
	if len(roi) == 0 {
		roi = []float64{0, 0, LogicalWidth, LogicalHeight}
	}
	language := strings.TrimSpace(cfg.Language)
	if language == "" {
		language = "eng"
	}
	psm := cfg.PSM
	if psm == 0 {
		psm = 6
	}
	scale := cfg.Scale
	if scale == 0 {
		scale = 2
	}
	timeoutMS := cfg.TimeoutMS
	if timeoutMS == 0 {
		timeoutMS = 8000
	}
	started := time.Now()
	upscaled, cropW, cropH := cropNearestScale(img, roi, scale)
	file, err := os.CreateTemp("", "device-control-ocr-*.png")
	if err != nil {
		return nil, fmt.Errorf("create OCR image: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if err := png.Encode(file, upscaled); err != nil {
		file.Close()
		return nil, fmt.Errorf("encode OCR image: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close OCR image: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()
	command := exec.CommandContext(callCtx, tesseractBinary(), path, "stdout", "--psm", strconv.Itoa(psm), "-l", language, "tsv")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		if callCtx.Err() != nil {
			return nil, fmt.Errorf("observer.ocr timed out after %d ms: %w", timeoutMS, callCtx.Err())
		}
		return nil, fmt.Errorf("observer.ocr tesseract failed: %w: %s", err, clipText(stderr.String(), 200))
	}
	text, lines, words, confidence := ParseTesseractTSVOutput(stdout.String(), cfg.MinConfidence)
	wordValues := make([]any, 0, len(words))
	for _, word := range words {
		x := roi[0] + (float64(word.Left)+float64(word.Width)/2)/float64(scale)*roi[2]/float64(cropW)
		y := roi[1] + (float64(word.Top)+float64(word.Height)/2)/float64(scale)*roi[3]/float64(cropH)
		width := float64(word.Width) / float64(scale) * roi[2] / float64(cropW)
		height := float64(word.Height) / float64(scale) * roi[3] / float64(cropH)
		wordValues = append(wordValues, map[string]any{
			"text": word.Text, "x": x, "y": y, "width": width, "height": height,
			"confidence": word.Confidence, "line": word.Line,
		})
	}
	return map[string]any{
		"text": text, "lines": lines, "words": wordValues, "confidence": confidence,
		"engine": "tesseract", "roi": roi, "lines_count": len(lines),
		"duration_ms": time.Since(started).Milliseconds(),
	}, nil
}

// NormalizeOCRText canonicalizes OCR text for input.
func NormalizeOCRText(raw, mode string) string {
	if strings.ToLower(strings.TrimSpace(mode)) == "trim" {
		return strings.TrimSpace(raw)
	}
	return strings.Join(strings.Fields(raw), " ")
}

// TextDecision turns an OCR observation into a text action.
func TextDecision(cfg TextPolicyConfig, observation map[string]any) (agentgraph.Result, error) {
	raw, _ := observation["text"].(string)
	text := NormalizeOCRText(raw, cfg.Normalize)
	if text == "" {
		return agentgraph.Result{Value: map[string]any{"action": "wait", "found": false, "reason": "empty"}}, nil
	}
	maxChars := cfg.MaxChars
	if maxChars == 0 {
		maxChars = 500
	}
	if len([]rune(text)) > maxChars {
		return agentgraph.Result{}, fmt.Errorf("policy.text OCR text has %d characters; max_chars is %d", len([]rune(text)), maxChars)
	}
	action := map[string]any{"action": "text", "text": text, "found": true, "source": "ocr"}
	if len(cfg.Focus) == 2 {
		action["focus"] = []float64{cfg.Focus[0], cfg.Focus[1]}
	}
	if confidence, ok := NumericValue(observation["confidence"]); ok {
		action["confidence"] = confidence
	}
	return agentgraph.Result{Value: action}, nil
}
