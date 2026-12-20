package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
)

// lighthouseScores is the only data Web Studio accepts from Lighthouse:
// category scores measured by the real CLI. Missing or failed runs stay
// explicitly unavailable and never become invented numbers.
type lighthouseScores struct {
	Perf int
	A11y int
	BP   int
	SEO  int
}

func runLighthouseCLI(ctx context.Context, bin, url, device, outDir string) (lighthouseScores, error) {
	if err := storage.EnsureDirectory(outDir, 0o700); err != nil {
		return lighthouseScores{}, err
	}
	reportPath := filepath.Join(outDir, "lighthouse-"+device+".json")
	args := []string{
		url,
		"--quiet",
		"--output=json",
		"--output-path=" + reportPath,
		"--only-categories=performance,accessibility,best-practices,seo",
		"--chrome-flags=--headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage",
	}
	if device == "desktop" {
		args = append(args, "--preset=desktop")
	}
	runCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if len(msg) > 240 {
			msg = msg[:240]
		}
		if msg == "" {
			msg = err.Error()
		}
		return lighthouseScores{}, fmt.Errorf("lighthouse %s failed: %s", device, msg)
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return lighthouseScores{}, err
	}
	return parseLighthouseReport(raw)
}

func parseLighthouseReport(raw []byte) (lighthouseScores, error) {
	var doc struct {
		Categories map[string]struct {
			Score *float64 `json:"score"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return lighthouseScores{}, fmt.Errorf("invalid lighthouse report: %w", err)
	}
	score := func(key string) (int, bool) {
		c, ok := doc.Categories[key]
		if !ok || c.Score == nil {
			return 0, false
		}
		return int(math.Round(*c.Score * 100)), true
	}
	perf, ok := score("performance")
	if !ok {
		return lighthouseScores{}, fmt.Errorf("lighthouse report has no performance category")
	}
	a11y, _ := score("accessibility")
	bp, _ := score("best-practices")
	seo, _ := score("seo")
	return lighthouseScores{Perf: perf, A11y: a11y, BP: bp, SEO: seo}, nil
}

func (c *CaptureService) enrichLighthouse(ctx context.Context, url, outDir string, payload map[string]any) {
	bin, err := exec.LookPath("lighthouse")
	metrics, _ := payload["metrics"].(map[string]any)
	if metrics == nil {
		return
	}
	if err != nil {
		metrics["lighthouse"] = map[string]any{
			"available": false,
			"reason":    "Lighthouse CLI is not installed on this host; measured Web Vitals are recorded instead.",
		}
		return
	}
	scores := map[string]lighthouseScores{}
	for _, device := range []string{"desktop", "mobile"} {
		result, runErr := runLighthouseCLI(ctx, bin, url, device, outDir)
		if runErr != nil {
			metrics["lighthouse"] = map[string]any{"available": false, "reason": runErr.Error()}
			return
		}
		scores[device] = result
	}
	for device, result := range scores {
		dev, _ := metrics[device].(map[string]any)
		if dev == nil {
			continue
		}
		dev["perf"] = result.Perf
		dev["a11y"] = result.A11y
		dev["bp"] = result.BP
		dev["seo"] = result.SEO
	}
	metrics["lighthouse"] = map[string]any{"available": true}
	metrics["measuredBy"] = "playwright-chromium + lighthouse"
	payload["lighthouse"] = map[string]any{
		"desktop": scores["desktop"],
		"mobile":  scores["mobile"],
	}
}
