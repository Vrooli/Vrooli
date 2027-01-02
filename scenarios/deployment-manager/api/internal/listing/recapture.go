package listing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// CaptureSummary is kept outside the writable draft. A normal PUT cannot
// manufacture a Device Control observation or change its evidence.
type CaptureSummary struct {
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Changed int    `json:"changed"`
}

func (s *Service) LastCapture(ctx context.Context, app string) (*CaptureSummary, error) {
	var c CaptureSummary
	err := s.db.QueryRowContext(ctx, "SELECT version,digest,changed FROM shop_picture_sets WHERE app=? ORDER BY started DESC LIMIT 1", app).Scan(&c.Version, &c.Digest, &c.Changed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Refresh only accepts bytes collected at the opens step. Stored originals
// let the next walk distinguish operator replacements from generated pixels.
func (s *Service) Refresh(ctx context.Context, result *ramp.JourneyResult, frames []ramp.ListingFrame) (int, error) {
	if !validWalk(result) || len(frames) == 0 {
		return 0, ErrInvalid
	}
	refs, err := captureRefs(result)
	if err != nil {
		return 0, err
	}
	next, order, err := captureImages(frames, refs)
	if err != nil {
		return 0, err
	}
	return s.saveCapture(ctx, result, next, order)
}

func validWalk(result *ramp.JourneyResult) bool {
	if result == nil || result.Walk == nil || result.CreatedAt.IsZero() {
		return false
	}
	w := result.Walk
	return w.Destroyed && !w.DestinationsIncomplete && w.ID != "" && w.Version != "" && len(w.Destinations) > 0 && matchesDownload(w)
}

func matchesDownload(w *ramp.WalkEvidence) bool {
	candidate := strings.TrimPrefix(w.CandidateSHA256, "sha256:")
	digest, err := hex.DecodeString(candidate)
	return err == nil && len(digest) == sha256.Size && strings.EqualFold(candidate, strings.TrimPrefix(w.DownloadSHA256, "sha256:"))
}

func passedOpen(step ramp.JourneyStep) bool {
	return step.ID == "opens" && step.Disposition == ramp.StepPassed && step.Decision != nil && step.Decision.Judge == "rule" && step.Decision.Verdict == "got_through"
}

func captureRefs(result *ramp.JourneyResult) (map[string]string, error) {
	refs := map[string]string{}
	for _, step := range result.Steps {
		if !passedOpen(step) {
			continue
		}
		for _, ref := range step.Evidence {
			if ref.Redacted && strings.HasPrefix(ref.URI, "device-control://") && ref.ID != "" {
				if _, duplicate := refs[ref.ID]; duplicate {
					return nil, ErrInvalid
				}
				refs[ref.ID] = strings.ToLower(strings.TrimPrefix(ref.Checksum, "sha256:"))
			}
		}
	}

	return refs, nil
}

func captureImages(frames []ramp.ListingFrame, refs map[string]string) (map[string]string, []string, error) {
	next := map[string]string{}
	var order []string
	var size int
	for _, frame := range frames {
		size += len(frame.PNG)
		if size > 8<<20 || !slug.MatchString(frame.Page) || refs[frame.CaptureID] != fmt.Sprintf("%x", sha256.Sum256(frame.PNG)) {
			return nil, nil, ErrInvalid
		}
		delete(refs, frame.CaptureID)

		id, err := pictureID(frame)
		if err != nil {
			return nil, nil, err
		}
		if next[id] != "" || !slug.MatchString(id) {
			return nil, nil, ErrInvalid
		}
		next[id] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(frame.PNG)
		if !validImage(next[id]) {
			return nil, nil, ErrInvalid
		}
		order = append(order, id)
	}

	return next, order, nil
}

func pictureID(frame ramp.ListingFrame) (string, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(frame.PNG))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 {
		return "", ErrInvalid
	}
	shape := "wide"
	if cfg.Height > cfg.Width {
		shape = "tall"
	}
	id := shape + "-" + frame.Page

	return id, nil
}

func (s *Service) saveCapture(ctx context.Context, result *ramp.JourneyResult, next map[string]string, order []string) (int, error) {
	w := result.Walk
	d, err := s.Get(ctx, result.ScenarioName)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	prev, err := previousCapture(ctx, tx, d.App, result.CreatedAt.UnixNano())
	if err != nil {
		return 0, err
	}
	changed := mergePictures(d, w.Version, next, prev, order)
	data, err := json.Marshal(next)
	if err != nil {
		return 0, err
	}
	if _, err = save(ctx, tx, *d); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO shop_picture_sets(app,walk,started,version,digest,changed,images) VALUES(?,?,?,?,?,?,?)", d.App, w.ID, result.CreatedAt.UnixNano(), w.Version, w.CandidateSHA256, changed, data); err != nil {
		return 0, err
	}
	return changed, tx.Commit()
}

func previousCapture(ctx context.Context, tx *sql.Tx, app string, timestamp int64) (map[string]string, error) {
	var prev map[string]string
	var raw []byte
	var started int64
	err := tx.QueryRowContext(ctx, "SELECT started,images FROM shop_picture_sets WHERE app=? ORDER BY started DESC LIMIT 1", app).Scan(&started, &raw)
	if err == nil {
		if started >= timestamp {
			return nil, ErrConflict
		}
		if err = json.Unmarshal(raw, &prev); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	return prev, nil
}

func mergePictures(d *ramp.Listing, version string, next, prev map[string]string, order []string) int {
	seen := map[string]bool{}
	for i, p := range d.Pictures {
		seen[p.ID] = true
		image := next[p.ID]
		if image == "" || (!strings.HasPrefix(p.Image, "preview:") && prev[p.ID] != p.Image) {
			continue
		}
		d.Pictures[i].Image = image
		d.Pictures[i].Version = version
	}
	changed := 0
	for _, id := range order {
		if prev[id] != next[id] {
			changed++
		}
		if !seen[id] {
			shape, _, _ := strings.Cut(id, "-")
			d.Pictures = append(d.Pictures, ramp.ListingPicture{ID: id, Image: next[id], Version: version, Shape: shape, Captions: map[string]string{}})
		}
	}
	// Preserve provenance for other shapes and pages outside this session.
	for id, prior := range prev {
		if next[id] == "" {
			next[id] = prior
		}
	}

	return changed
}

// WalkPictures joins an exact walk to the app-only frames already retained
// for listing refresh. Failed steps and checkout screens are never sources.
func (s *Service) WalkPictures(ctx context.Context, result *ramp.JourneyResult) ([]ramp.WalkPicture, error) {
	if !validWalk(result) {
		return nil, nil
	}
	refs, err := captureRefs(result)
	if err != nil || len(refs) == 0 {
		return nil, err
	}
	w := result.Walk
	var raw []byte
	err = s.db.QueryRowContext(ctx, `SELECT images FROM shop_picture_sets
 WHERE app=? AND walk=? AND started=? AND version=? AND digest=?`,
		result.ScenarioName, w.ID, result.CreatedAt.UnixNano(), w.Version, w.CandidateSHA256).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var frames map[string]string
	if len(raw) > 12<<20 || json.Unmarshal(raw, &frames) != nil || len(frames) > len(refs) {
		return nil, ErrInvalid
	}
	byHash := make(map[string]string, len(frames))
	for _, src := range frames {
		data, ok := strings.CutPrefix(src, "data:image/png;base64,")
		if !ok {
			return nil, ErrInvalid
		}
		pixels, err := base64.StdEncoding.DecodeString(data)
		if err != nil || !validRaster("data:image/png;base64", pixels) {
			return nil, ErrInvalid
		}
		byHash[fmt.Sprintf("%x", sha256.Sum256(pixels))] = src
	}
	var pictures []ramp.WalkPicture
	for _, step := range result.Steps {
		if !passedOpen(step) {
			continue
		}
		for _, ref := range step.Evidence {
			key := refs[ref.ID]
			if src, ok := byHash[key]; ok && ref.Redacted {
				pictures = append(pictures, ramp.WalkPicture{CaptureID: ref.ID, PNG: src})
				delete(byHash, key)
			}
		}
	}
	if len(byHash) > 0 {
		return nil, ErrInvalid
	}
	return pictures, nil
}
