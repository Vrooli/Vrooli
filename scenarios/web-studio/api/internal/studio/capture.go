package studio

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed capture.py
var captureScript []byte

type CaptureService struct {
	studio       *Studio
	once         sync.Once
	info         map[string]any
	evidence     evidenceClient
	lastEvidence atomic.Pointer[captureStatus]
	captureMu    sync.Mutex

	phAvailable bool
}

func newCaptureService(s *Studio) *CaptureService {
	return &CaptureService{studio: s, evidence: deviceControl()}
}

func (c *CaptureService) initStatus() {
	info := map[string]any{"engine": "static", "playwright": false, "lighthouse": false, "reason": ""}
	if _, err := exec.LookPath("performance-health"); err == nil {
		c.phAvailable = true
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		info["reason"] = "python3 not found"
		c.info = info
		return
	}
	if err := exec.Command(py, "-c", "import playwright, PIL").Run(); err != nil {
		info["reason"] = "python3 Playwright/Pillow not installed"
		c.info = info
		return
	}
	info["playwright"] = true
	info["engine"] = "playwright-chromium"
	if _, err := exec.LookPath("lighthouse"); err == nil {
		info["lighthouse"] = true
	} else {
		info["lighthouseReason"] = "Lighthouse CLI is not installed on this host; measured Web Vitals are recorded instead."
	}
	c.info = info
}

func (c *CaptureService) Status() map[string]any {
	c.once.Do(c.initStatus)
	out := make(map[string]any, len(c.info)+1)
	for k, v := range c.info {
		out[k] = v
	}
	playwright := map[string]any{
		"available": c.info["playwright"] == true,
		"role":      "Exact-version measured browser capture (Web Vitals, payload, geometry/content checks, screenshots)",
	}
	if c.info["reason"] != "" {
		playwright["reason"] = c.info["reason"]
	}
	lighthouse := map[string]any{
		"available": c.info["lighthouse"] == true,
		"role":      "Lighthouse category scores appended to the same exact-version capture when the CLI exists",
	}
	if reason, _ := c.info["lighthouseReason"].(string); reason != "" {
		lighthouse["reason"] = reason
	}
	ph := map[string]any{
		"available": c.phAvailable,
		"role":      "Performance authority for scenario-level Lighthouse, budgets and trends; exact-version preview URLs are scored directly by the Lighthouse CLI adapter",
	}
	out["adapters"] = map[string]any{
		"playwright":         playwright,
		"lighthouse":         lighthouse,
		"device_control":     c.evidenceStatus(),
		"performance_health": ph,
	}
	return out
}

func (c *CaptureService) Capture(ctx context.Context, versionID string) (map[string]any, error) {
	c.captureMu.Lock()
	defer c.captureMu.Unlock()

	var media, entry, sourcePath string
	err := c.studio.db.QueryRowContext(ctx, `SELECT media, COALESCE(entry_path,''), COALESCE(source_path,'') FROM versions WHERE id=?`, versionID).Scan(&media, &entry, &sourcePath)
	if err != nil {
		return nil, ErrNotFound
	}
	outDir := filepath.Join(c.studio.dataDir, "captures", versionID)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	scriptPath := filepath.Join(c.studio.dataDir, ".cache", "capture.py")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(scriptPath, captureScript, 0o644); err != nil {
		return nil, err
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		return nil, fmt.Errorf("capture requires python3: %w", err)
	}
	var args []string
	preview := ""
	if media == "image" {
		asset := filepath.Join(c.studio.versionSnapshotDir(versionID), filepath.FromSlash(entry))
		args = []string{scriptPath, "--image", asset, "--out", outDir}
	} else {
		preview, err = previewURL(versionID, entry)
		if err != nil {
			return nil, err
		}
		args = []string{scriptPath, "--url", preview, "--out", outDir}
	}
	runCtx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, py, args...)
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1")
	raw, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			// capture.py emits a JSON error object on stdout
			var env struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(raw, &env) == nil && env.Error != "" {
				return c.fallbackCapture(ctx, versionID, media, entry, sourcePath, env.Error)
			}
			return nil, fmt.Errorf("capture failed: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return c.fallbackCapture(ctx, versionID, media, entry, sourcePath, err.Error())
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("capture returned invalid json: %w", err)
	}
	if media == "image" {
		if img, ok := payload["image"].(map[string]any); ok {
			w, _ := img["width"].(float64)
			h, _ := img["height"].(float64)
			if w > 0 && h > 0 {
				dims := fmt.Sprintf("%.0f × %.0f", w, h)
				_, _ = c.studio.db.ExecContext(ctx, `UPDATE versions SET image_dims=? WHERE id=?`, dims, versionID)
			}
		}
	} else if preview != "" {
		c.enrichLighthouse(ctx, preview, outDir, payload)
		c.enrichEvidence(ctx, versionID, preview, payload)
	}
	payload["captured_at"] = nowISO()
	payloadJSON, _ := json.Marshal(payload)
	engine, _ := payload["engine"].(string)
	if _, err := c.studio.db.ExecContext(ctx, `INSERT INTO captures (version_id,captured_at,engine,payload_json) VALUES (?,?,?,?)`, versionID, payload["captured_at"], engine, string(payloadJSON)); err != nil {
		return nil, err
	}
	_, _ = c.studio.db.ExecContext(ctx, `UPDATE works SET updated_at=? WHERE id=(SELECT work_id FROM versions WHERE id=?)`, nowISO(), versionID)
	return payload, nil
}

var (
	placeholderRe = regexp.MustCompile(`(?i)(illustrative|lorem ipsum|placeholder|operator approval|sample only|session|design proposal v\d|v0\.0|todo:)`)
	tagRe         = regexp.MustCompile(`(?s)<style[^>]*>.*?</style>|<script[^>]*>.*?</script>|<[^>]+>`)
	spaceRe       = regexp.MustCompile(`\s+`)
)

func (c *CaptureService) fallbackCapture(ctx context.Context, versionID, media, entry, sourcePath, reason string) (map[string]any, error) {
	// Honest static fallback: no browser metrics are invented.
	payload := map[string]any{
		"engine":      "static",
		"error":       reason,
		"captured_at": nowISO(),
		"metrics":     nil,
		"checks": []map[string]any{
			{"label": "Browser capture", "status": "warn", "note": "unavailable: " + reason},
		},
	}
	if media == "html" {
		full := filepath.Join(c.studio.versionSnapshotDir(versionID), filepath.FromSlash(entry))
		if raw, err := os.ReadFile(full); err == nil {
			text := spaceRe.ReplaceAllString(tagRe.ReplaceAllString(string(raw), " "), " ")
			words := len(strings.Fields(text))
			hits := placeholderRe.FindAllString(text, -1)
			payload["content"] = map[string]any{"words": words, "placeholderHits": hits}
			checks := []map[string]any{
				{"label": "Browser capture", "status": "warn", "note": "unavailable: " + reason},
				{"label": "Placeholder / dev copy", "status": map[bool]string{true: "pass", false: "warn"}[len(hits) == 0], "note": fmt.Sprintf("%d hits", len(hits))},
				{"label": "Visible words (static)", "status": "info", "note": fmt.Sprintf("%d", words)},
			}
			payload["checks"] = checks
		}
	}
	raw, _ := json.Marshal(payload)
	if _, err := c.studio.db.ExecContext(ctx, `INSERT INTO captures (version_id,captured_at,engine,payload_json) VALUES (?,?,?,?)`, versionID, payload["captured_at"], "static", string(raw)); err != nil {
		return nil, err
	}
	_, _ = c.studio.db.ExecContext(ctx, `UPDATE works SET updated_at=? WHERE id=(SELECT work_id FROM versions WHERE id=?)`, nowISO(), versionID)
	return payload, nil
}
