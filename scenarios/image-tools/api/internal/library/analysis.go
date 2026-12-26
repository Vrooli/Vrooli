package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"log/slog"
	"time"
	"unicode/utf8"

	"image-tools/internal/access"
	"image-tools/internal/analysis"
	"image-tools/internal/percepthash"
)

// Model-backed observations stay on the existing local, admitted runners.
// A missing model can never trigger a purchase, remote fallback or download.
type LocalAnalysis struct {
	Busy      func(context.Context) bool
	Words     func(context.Context, []byte) (string, error)
	Things    func(context.Context, Asset) ([]string, error)
	Installed func(string) bool
	Wait      func(context.Context, string) error
}

type looker struct {
	name, version string
	run           func(*HTTPHandler, context.Context, string, Asset) error
}

var lookers = []looker{
	{"thumbnail", photoThumbnailVersion, func(h *HTTPHandler, ctx context.Context, _ string, a Asset) error {
		_, err := h.thumbnail(ctx, a)
		return err
	}},
	{"safety", "1", (*HTTPHandler).classify},
	{"date", photoMetadataExtractorVersion, (*HTTPHandler).readDate},
	{"similarity", "1", (*HTTPHandler).measure},
	{"words", "1", (*HTTPHandler).readWords},
	{"faces", "1", (*HTTPHandler).readFaces},
	{"things", "1", (*HTTPHandler).readThings},
}

func queueLooker(ctx context.Context, tx *sql.Tx, lib, asset string, index int) error {
	l := lookers[index]
	query := `INSERT INTO photo_analysis(asset_id,library_id,looker,version,state,priority,captured)
SELECT a.id,a.library_id,?,?,CASE WHEN ?='faces' AND NOT EXISTS(SELECT 1 FROM photo_library_face_policy p WHERE p.library_id=a.library_id AND p.enabled=1) THEN 'off' ELSE 'pending' END,?,` + captureSQL + `
FROM photo_asset a WHERE (a.media_kind='image' OR ?='thumbnail')`
	args := []any{l.name, l.version, l.name, index, l.name}
	if asset != "" {
		query += " AND a.id=? AND a.library_id=?"
		args = append(args, asset, lib)
	}
	_, err := tx.ExecContext(ctx, query+` ON CONFLICT(asset_id,looker) DO UPDATE SET version=excluded.version,state=excluded.state,priority=excluded.priority,captured=excluded.captured,failure=''
WHERE photo_analysis.version<>excluded.version AND photo_analysis.failure<>'forgotten' `, args...)
	return err
}
func enqueueAnalysis(ctx context.Context, tx *sql.Tx, lib, asset string) error {
	for i := range lookers {
		if err := queueLooker(ctx, tx, lib, asset, i); err != nil {
			return err
		}
	}
	return nil
}

// A restart requeues only interrupted work. A new or changed analyzer gets
// one backfill, with no library scan per preview or per completion.
func (r *SQLRepository) prepareAnalysis(ctx context.Context) error {
	tx, err := r.db.(sqlTransactor).BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE photo_analysis SET state='pending' WHERE state='running'"); err != nil {
		return err
	}
	for i, l := range lookers {
		result, err := tx.ExecContext(ctx, `INSERT INTO photo_analysis_versions(looker,version) VALUES(?,?) ON CONFLICT(looker) DO UPDATE SET version=excluded.version WHERE version<>excluded.version`, l.name, l.version)
		if err != nil {
			return err
		}
		if changed, _ := result.RowsAffected(); changed > 0 {
			if err = queueLooker(ctx, tx, "", "", i); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Work runs once per server. A background pass claims a single item, releases
// the writer, and checks for foreground jobs again before the next one.
func (h *HTTPHandler) Work(ctx context.Context) {
	if err := h.retryErasure(ctx); err != nil {
		slog.Warn("library erasure pending", "error", err)
	}
	if err := h.repository.prepareAnalysis(ctx); err != nil {
		slog.Warn("library analysis setup", "error", err)
		return
	}
	for ctx.Err() == nil {
		worked, err := h.processNext(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("library analysis", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (h *HTTPHandler) processNext(ctx context.Context) (bool, error) {
	db := h.repository.db
	var name, id, lib, owner string
	err := h.repository.read.QueryRowContext(ctx, `SELECT q.looker,q.asset_id,q.library_id,l.owner_key
FROM photo_analysis q JOIN photo_library l ON l.id=q.library_id JOIN photo_asset a ON a.id=q.asset_id
WHERE q.state='pending' AND a.lifecycle_state='active' AND NOT EXISTS (SELECT 1 FROM photo_analysis_pause p WHERE p.library_id=q.library_id)
ORDER BY q.captured DESC,q.priority,q.asset_id LIMIT 1`).Scan(&name, &id, &lib, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ctx = analysis.InstalledOnly(access.WithOwner(ctx, owner))
	if h.Local.Busy != nil && h.Local.Busy(ctx) {
		return false, nil
	}
	// Selection is advisory. A pause, move to Trash or revocation may
	// have landed while the worker was checking local capacity.
	n, err := changedRows(db.ExecContext(ctx, `UPDATE photo_analysis SET state='running'
WHERE asset_id=? AND library_id=? AND looker=? AND state='pending'
 AND NOT EXISTS(SELECT 1 FROM photo_analysis_pause WHERE library_id=?)
 AND EXISTS(SELECT 1 FROM photo_asset WHERE id=? AND lifecycle_state='active')`, id, lib, name, lib, id))
	if err != nil || n == 0 {
		return false, err
	}
	workErr := h.runAnalysis(ctx, owner, lib, id, name)
	state, failure := analysisOutcome(ctx, workErr)
	_, err = db.ExecContext(context.WithoutCancel(ctx), "UPDATE photo_analysis SET state=?,failure=? WHERE asset_id=? AND looker=? AND state='running'", state, failure, id, name)
	return true, err
}

func (h *HTTPHandler) runAnalysis(ctx context.Context, owner, lib, id, name string) error {
	a, err := h.repository.GetAsset(ctx, owner, lib, id)
	if err != nil {
		return err
	}
	for _, l := range lookers {
		if l.name == name {
			return l.run(h, ctx, owner, a)
		}
	}
	return ErrInvalid
}

func analysisOutcome(ctx context.Context, err error) (string, string) {
	switch {
	case ctx.Err() != nil:
		return "pending", ""
	case err == nil:
		return "done", ""
	case errors.Is(err, ErrPolicyDisabled):
		return "off", ""
	case errors.Is(err, errUnavailable):
		return "failed", "unavailable"
	default:
		return "failed", "processing_failed"
	}
}

var errUnavailable = errors.New("local analysis unavailable")

func (h *HTTPHandler) classify(ctx context.Context, _ string, a Asset) error {
	if h.check == nil {
		return errUnavailable
	}
	raw, err := h.originalBytes(ctx, a)
	if err != nil {
		return err
	}
	facts, err := h.check(ctx, raw)
	if err != nil {
		return err
	}
	if facts["picture.sexual"] == "" || facts["person.young"] == "" {
		return ErrInvalid
	}
	patch, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	_, err = h.repository.db.ExecContext(ctx, "UPDATE photo_asset SET facts_json=json_patch(facts_json,?),private=MAX(private,?) WHERE id=? AND sha256=?", string(patch), requiresPrivate(facts), a.ID, a.SHA256)
	return err
}

func (h *HTTPHandler) readDate(ctx context.Context, owner string, a Asset) error {
	// Never expand what this import allowed when the library default changes.
	var settings struct {
		Policy  string `json:"metadata_policy"`
		Capture string `json:"capture_time_utc"`
	}
	if json.Unmarshal([]byte(a.MetadataJSON), &settings) != nil {
		return ErrInvalid
	}
	if a.Orientation != 0 && (settings.Capture != "" || metadataPolicyRank[settings.Policy] == 0) {
		return nil
	}
	lib, err := h.repository.GetLibrary(ctx, owner, a.LibraryID)
	if err != nil {
		return err
	}
	raw, err := h.originalBytes(ctx, a)
	if err != nil {
		return err
	}
	meta := extractPhotoMetadata(raw, lib.Timezone, settings.Policy, a.Format)
	merged, changed := mergeBasicPhotoMetadata(a.MetadataJSON, meta.BasicJSON)
	if !changed && a.Orientation != 0 {
		return nil
	}
	w, height := a.Width, a.Height
	if a.Orientation == 0 {
		w, height = orientedDimensions(w, height, meta.Orientation)
	}
	_, err = h.repository.db.ExecContext(ctx, "UPDATE photo_asset SET metadata_json=?,exif_orientation=?,width=?,height=? WHERE id=? AND sha256=?", merged, meta.Orientation, w, height, a.ID, a.SHA256)
	return err
}

func (h *HTTPHandler) measure(ctx context.Context, _ string, a Asset) error {
	raw, err := h.thumbnail(ctx, a)
	if err != nil {
		return err
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	quality, err := analysis.AssessImageQuality(img)
	if err != nil {
		return err
	}
	_, err = h.repository.db.ExecContext(ctx, "UPDATE photo_asset SET sharpness=?,visual_hash=? WHERE id=?", quality.Sharpness, fmt.Sprintf("%016x", percepthash.PHash(img)), a.ID)
	return err
}

func (h *HTTPHandler) readWords(ctx context.Context, _ string, a Asset) error {
	if h.Local.Words == nil {
		return errUnavailable
	}
	raw, err := h.originalBytes(ctx, a)
	if err != nil {
		return err
	}
	text, err := h.Local.Words(ctx, raw)
	if err != nil {
		return err
	}
	if !utf8.ValidString(text) || len(text) > 1<<20 {
		return ErrInvalid
	}
	_, err = h.repository.db.ExecContext(ctx, "UPDATE photo_asset SET words=? WHERE id=?", text, a.ID)
	return err
}
func (h *HTTPHandler) readFaces(ctx context.Context, owner string, a Asset) error {
	if h.faceDetector == nil {
		return errUnavailable
	}
	p, err := h.repository.GetFacePolicy(ctx, owner, a.LibraryID)
	if err != nil {
		return err
	}
	if !p.Enabled {
		return ErrPolicyDisabled
	}
	var existing bool
	if err = h.repository.read.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM photo_face_detection WHERE asset_id=?)", a.ID).Scan(&existing); err != nil || existing {
		return err
	}
	raw, err := h.originalBytes(ctx, a)
	if err != nil {
		return err
	}
	result, err := h.faceDetector.DetectFaces(ctx, raw)
	if err != nil {
		return err
	}
	_, err = h.repository.ReplaceFaceDetections(ctx, owner, a.LibraryID, a.ID, p.Revision, result.DetectorID, result.DetectorRev, result.Faces)
	return err
}
func (h *HTTPHandler) readThings(ctx context.Context, _ string, a Asset) error {
	if h.Local.Things == nil {
		return errUnavailable
	}
	things, err := h.Local.Things(ctx, a)
	if err != nil {
		return err
	}
	if len(things) > 500 {
		return ErrInvalid
	}
	data, err := json.Marshal(things)
	if err != nil || len(data) > 65536 {
		return ErrInvalid
	}
	_, err = h.repository.db.ExecContext(ctx, "UPDATE photo_asset SET things_json=? WHERE id=?", string(data), a.ID)
	return err
}

type AnalysisStatus struct {
	Paused    bool            `json:"paused"`
	Pending   int             `json:"pending"`
	Running   int             `json:"running"`
	Done      int             `json:"done"`
	Failed    int             `json:"failed"`
	Off       int             `json:"off"`
	Breakdown []AnalysisCount `json:"breakdown"`
}
type AnalysisCount struct {
	Looker  string `json:"looker"`
	Version string `json:"version"`
	State   string `json:"state"`
	Failure string `json:"failure,omitempty"`
	Count   int    `json:"count"`
}

func (r *SQLRepository) Analysis(ctx context.Context, owner, lib, action string) (AnalysisStatus, error) {
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (AnalysisStatus, error) {
		var status AnalysisStatus
		var err error
		switch action {
		case "":
		case "pause":
			_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO photo_analysis_pause VALUES(?)", lib)
		case "resume":
			_, err = tx.ExecContext(ctx, "DELETE FROM photo_analysis_pause WHERE library_id=?", lib)
		case "retry":
			_, err = tx.ExecContext(ctx, "UPDATE photo_analysis SET state='pending',failure='' WHERE library_id=? AND state='failed'", lib)
		default:
			return status, ErrInvalid
		}
		if err != nil {
			return status, err
		}
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM photo_analysis_pause WHERE library_id=?)", lib).Scan(&status.Paused); err != nil {
			return status, err
		}
		status.Breakdown, err = libraryRows(ctx, tx, scanAnalysisCount, "SELECT looker,version,state,failure,COUNT(*) FROM photo_analysis WHERE library_id=? GROUP BY state,looker,version,failure", lib)
		status.summarize()
		return status, err
	})
}

func scanAnalysisCount(row rowScanner) (c AnalysisCount, err error) {
	err = row.Scan(&c.Looker, &c.Version, &c.State, &c.Failure, &c.Count)
	return
}

func (status *AnalysisStatus) summarize() {
	for _, count := range status.Breakdown {
		switch count.State {
		case "done":
			status.Done += count.Count
		case "off":
			status.Off += count.Count
		case "running":
			status.Running += count.Count
		case "failed":
			status.Failed += count.Count
		case "pending":
			status.Pending += count.Count
		}
	}
}
