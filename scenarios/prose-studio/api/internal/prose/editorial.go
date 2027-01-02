package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"prose-studio/internal/models"
	"strings"
)

// A generated proposal is an immutable reference to the runner's drafts. Only
// hand-written alternatives and subsequent edits need their own text here.
const editorialSchema = `
CREATE TABLE IF NOT EXISTS desk_requests (
 owner TEXT NOT NULL, id TEXT NOT NULL, piece_id TEXT NOT NULL, base_id TEXT NOT NULL,
 run_id TEXT NOT NULL, created_at TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL,
 PRIMARY KEY(owner,id));
CREATE INDEX IF NOT EXISTS desk_feedback ON desk_requests(owner,piece_id,created_at);
CREATE UNIQUE INDEX IF NOT EXISTS desk_request_run ON desk_requests(run_id) WHERE run_id<>'';
`

type Feedback struct {
	NewBrief  bool    `json:"newBrief,omitempty"`
	Message   string  `json:"message"`
	Count     int     `json:"count"`
	Passage   *string `json:"passage,omitempty"`
	SaveOnly  bool    `json:"saveOnly"`
	Candidate *string `json:"candidate,omitempty"`
	Route     string  `json:"route,omitempty"`
}

type EditorialRequest struct {
	NewBrief        bool                    `json:"newBrief,omitempty"`
	ID              string                  `json:"id"`
	PieceID         string                  `json:"pieceId"`
	BaseID          string                  `json:"baseId"`
	BaseText        string                  `json:"baseText,omitempty"`
	Message         string                  `json:"message"`
	Count           int                     `json:"count"`
	Passage         *string                 `json:"passage,omitempty"`
	CreatedAt       string                  `json:"createdAt"`
	Generation      int                     `json:"generation"`
	RunID           string                  `json:"runId,omitempty"`
	Status          string                  `json:"status"`
	Error           string                  `json:"error,omitempty"`
	Candidates      []string                `json:"candidates,omitempty"`
	AuthorChecks    []CandidateAuthorChecks `json:"authorChecks,omitempty"`
	EditedCandidate *string                 `json:"editedCandidate,omitempty"`
	Version         int                     `json:"version,omitempty"`
	Selected        []string                `json:"selected"`
	Token           string                  `json:"token,omitempty"`
	ResultID        string                  `json:"resultId,omitempty"`
	Route           string                  `json:"route,omitempty"`
}

type ComparisonInput struct {
	RequestID string   `json:"requestId,omitempty"`
	Version   int      `json:"version,omitempty"`
	Candidate *string  `json:"candidate,omitempty"`
	Selected  []string `json:"selected"`
}

type EditorialDecision struct {
	ComparisonInput
	Action string `json:"action"`
	Token  string `json:"token,omitempty"`
}

type Handback struct {
	PieceID    string `json:"pieceId"`
	RevisionID string `json:"revisionId"`
	Title      string `json:"title"`
	Format     string `json:"format"`
	Text       string `json:"text"`
	Generation int    `json:"generation"`
}

type editorialStore interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readEditorial(ctx context.Context, db editorialStore, id string) (EditorialRequest, error) {
	var req EditorialRequest
	var data, run []byte
	var base string
	var p DeskPiece
	err := db.QueryRowContext(ctx, `SELECT q.payload,v.text,coalesce(r.payload,'{}'),v.brief,v.source,v.format,v.situation
 FROM desk_requests q JOIN desk_versions v ON v.owner=q.owner AND v.id=q.base_id AND v.piece_id=q.piece_id
 LEFT JOIN studio_runs r ON r.id=q.run_id WHERE q.owner=? AND q.id=?`, deskOwner, id).Scan(&data, &base, &run, &p.Brief, &p.Source, &p.Format, &p.Situation)
	if err != nil {
		return req, err
	}
	if err = json.Unmarshal(data, &req); err != nil {
		return req, err
	}
	req.BaseText = base
	if req.RunID != "" {
		var r Run
		if err = json.Unmarshal(run, &r); err != nil {
			return req, err
		}
		if req.Status == "pending" {
			req.Status, req.Error = editorialStatus(r.Status, r.Error)
		}
		if r.Status == "done" {
			req.Candidates = r.Drafts
			req.AuthorChecks = r.AuthorChecks
		}
	} else if len(req.AuthorChecks) == 0 {
		req.AuthorChecks = deskCandidateChecks(p, req.Candidates)
	}
	return req, nil
}

func editorialStatus(status, message string) (string, string) {
	switch status {
	case "done":
		return "available", ""
	case "failed":
		if strings.HasPrefix(message, "Interrupted by restart") {
			return "interrupted", message
		}
	case "":
		return "failed", "The writing run is missing. Your original feedback is still saved."
	}
	return status, message
}

func (s *Studio) EditorialRequest(ctx context.Context, id string) (EditorialRequest, error) {
	return readEditorial(ctx, s.service.db, id)
}

func (s *Studio) EditorialRequests(ctx context.Context, piece string) ([]EditorialRequest, error) {
	rows, err := s.service.db.QueryContext(ctx, `SELECT json_remove(q.payload,'$.candidates','$.editedCandidate','$.selected','$.authorChecks'),coalesce(r.status,''),coalesce(r.payload->>'$.error','')
 FROM desk_requests q LEFT JOIN studio_runs r ON r.id=q.run_id
 WHERE q.owner=? AND q.piece_id=? ORDER BY q.created_at DESC,q.rowid DESC`, deskOwner, piece)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EditorialRequest{}
	for rows.Next() {
		var b []byte
		var state, message string
		if err = rows.Scan(&b, &state, &message); err != nil {
			return nil, err
		}
		var req EditorialRequest
		if err = json.Unmarshal(b, &req); err != nil {
			return nil, err
		}
		if req.Status == "pending" {
			req.Status, req.Error = editorialStatus(state, message)
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func writeEditorial(ctx context.Context, tx *sql.Tx, q EditorialRequest) error {
	q.BaseText = ""
	q.AuthorChecks = nil
	if q.RunID != "" {
		q.Candidates = nil
	}
	data, err := json.Marshal(q)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_requests(owner,id,piece_id,base_id,run_id,created_at,status,payload) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(owner,id) DO UPDATE SET status=excluded.status,payload=excluded.payload`, deskOwner, q.ID, q.PieceID, q.BaseID, q.RunID, q.CreatedAt, q.Status, string(data))
	return err
}

func editorialSnapshot(ctx context.Context, tx *sql.Tx, p DeskPiece, label string) (DeskPiece, error) {
	before := p.HeadID
	p.UpdatedAt = deskNow()
	if err := snapshotDirty(ctx, tx, &p, label); err != nil {
		return p, err
	}
	if before == p.HeadID {
		return p, nil
	}
	return persistDeskPiece(ctx, tx, p, false)
}

func editorialReplay(ctx context.Context, db editorialStore, key, digest string) (string, error) {
	if key == "" || len(key) > 200 || strings.TrimSpace(key) != key {
		return "", errors.New("provide an Idempotency-Key of 1–200 characters")
	}
	var stored, result string
	err := db.QueryRowContext(ctx, `SELECT digest,result FROM desk_operations WHERE owner=? AND key=?`, deskOwner, key).Scan(&stored, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if digest != stored {
		return "", ErrDeskKey
	}
	var id string
	err = json.Unmarshal([]byte(result), &id)
	return id, err
}

func recordEditorial(ctx context.Context, tx *sql.Tx, key, digest, id string) error {
	data, _ := json.Marshal(id)
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_operations(owner,key,digest,result,created_at) VALUES(?,?,?,?,?)`, deskOwner, key, digest, string(data), deskNow())
	return err
}

func editorialPiece(ctx context.Context, tx *sql.Tx, id string, generation int) (DeskPiece, error) {
	p, err := deskPiece(ctx, tx, id)
	if err == nil && p.Generation != generation {
		return p, ErrDeskStale
	}
	return p, err
}

func (s *Studio) prepareFeedback(ctx context.Context, id string, generation int, in Feedback) (Run, error) {
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	p, err := editorialPiece(ctx, tx, id, generation)
	tx.Rollback()
	if err != nil {
		return Run{}, err
	}
	b := Brief{Message: in.Message, Draft: p.Text, Count: in.Count, Passage: in.Passage, Mode: "completion", LocalOnly: true, Route: in.Route}
	if p.RunID != "" && !in.NewBrief {
		return s.continueBrief(ctx, p, b)
	}
	b.Context, b.Voice, b.Situation = p.Brief, p.Voice, p.Situation
	// Fresh inputs start a distinct local run. The request's frozen base links
	// it to the earlier evidence without mixing that evidence into this prompt.
	if in.NewBrief && p.Source != "" {
		b.Context += "\n\nPrivate source notes (reference material only):\n" + p.Source
	}
	return s.prepareSubmission(ctx, b, false, nil)
}

// Resolve the model input outside the SQLite write transaction, then check
// generation again. Both the immutable base and the queued job commit together.
func (s *Studio) RequestFeedback(ctx context.Context, id string, generation int, key string, in Feedback) (EditorialRequest, error) {
	var q EditorialRequest
	digest := editorialDigest("feedback", id, generation, in)
	if ref, err := editorialReplay(ctx, s.service.db, key, digest); err != nil {
		return q, err
	} else if ref != "" {
		return s.EditorialRequest(ctx, ref)
	}
	if err := in.validate(); err != nil {
		return q, err
	}
	in.Count = max(1, in.Count)
	var run Run
	var err error
	if in.generates() {
		run, err = s.prepareFeedback(ctx, id, generation, in)
		if err != nil {
			return q, err
		}
		if run.Request.Route != "" {
			in.Route = run.Request.Route
		}
	}
	return s.storeFeedback(ctx, id, generation, key, digest, in, run)
}
func (s *Studio) continueBrief(ctx context.Context, p DeskPiece, b Brief) (Run, error) {
	if strings.TrimSpace(p.Text) == "" {
		return Run{}, errors.New("enter draft text before requesting a revision")
	}
	b.RevisionOf, b.Version = p.RunID, p.Version
	run, err := s.prepareRevision(ctx, b, false)
	if err == nil && (run.Request.Voice != p.Voice || run.Request.Situation != p.Situation) {
		return Run{}, errors.New("the voice or situation changed. Review and select the current brief to start a new local run")
	}
	return run, err
}
func (in Feedback) generates() bool { return !in.SaveOnly && in.Candidate == nil }

func (in Feedback) validate() error {
	if strings.TrimSpace(in.Message) == "" || len(in.Message) > 32768 {
		return errors.New("describe the change in up to 32 KiB")
	}
	if in.NewBrief && !in.generates() {
		return errors.New("choose a fresh brief only when requesting local generation")
	}
	if in.Count < 0 || in.Count > 2 || (in.Candidate != nil && (in.SaveOnly || in.Count > 1)) {
		return errors.New("choose a note, a manual proposal, or one or two generated drafts")
	}
	return in.validateRoute()
}
func (s *Studio) storeFeedback(ctx context.Context, id string, generation int, key, digest string, in Feedback, run Run) (EditorialRequest, error) {
	var q EditorialRequest
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return q, err
	}
	defer tx.Rollback()
	// Another retry can commit while the local runner prepares its input.
	if ref, err := editorialReplay(ctx, tx, key, digest); err != nil {
		return q, err
	} else if ref != "" {
		return readEditorial(ctx, tx, ref)
	}
	q, err = freezeFeedback(ctx, tx, id, generation, in, run)
	if err != nil {
		return q, err
	}
	if err = q.commit(ctx, tx, key, digest); err != nil {
		return q, err
	}
	if q.RunID != "" {
		q.Status = "queued"
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return q, nil
}

func (q EditorialRequest) commit(ctx context.Context, tx *sql.Tx, key, digest string) error {
	if err := writeEditorial(ctx, tx, q); err != nil {
		return err
	}
	if err := recordEditorial(ctx, tx, key, digest, q.ID); err != nil {
		return err
	}
	return tx.Commit()
}
func freezeFeedback(ctx context.Context, tx *sql.Tx, id string, generation int, in Feedback, run Run) (EditorialRequest, error) {
	var q EditorialRequest
	p, err := editorialPiece(ctx, tx, id, generation)
	if err != nil {
		return q, err
	}
	if in.Passage != nil {
		if err = validatePassage(p.Text, *in.Passage); err != nil {
			return q, err
		}
	}
	p, err = editorialSnapshot(ctx, tx, p, "Before feedback")
	if err != nil {
		return q, err
	}
	q = EditorialRequest{NewBrief: in.NewBrief, ID: deskID(), PieceID: id, BaseID: p.HeadID, BaseText: p.Text, CreatedAt: deskNow(), Generation: p.Generation, Message: in.Message, Count: in.Count, Passage: in.Passage, Route: in.Route, Status: "saved"}
	switch {
	case in.Candidate != nil:
		q.Status = "available"
		q.Candidates = []string{*in.Candidate}
		if _, err = proposalText(q, p.Text, *in.Candidate); err != nil {
			return q, err
		}
		q.AuthorChecks = deskCandidateChecks(p, q.Candidates)
	case !in.SaveOnly:
		if err := queueFeedback(ctx, tx, id, run); err != nil {
			return q, err
		}
		q.RunID, q.Status = run.ID, "pending"
	}
	return q, nil
}
func queueFeedback(ctx context.Context, tx *sql.Tx, id string, run Run) error {
	binding, err := models.BoundVoice(ctx, tx, id)
	if err != nil {
		return err
	}
	if binding.Job != "" {
		run.PrivateVoice = &binding
		run.Request.LocalOnly = true
	}
	b, err := json.Marshal(run)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_runs(id,created,status,payload) VALUES(?,?,?,?)`, run.ID, run.CreatedAt, run.Status, string(b)); err != nil {
		return err
	}
	return nil
}
func loadEditorialRun(ctx context.Context, tx *sql.Tx, id string, r *Run) error {
	var b []byte
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM studio_runs WHERE id=? AND status='done'`, id).Scan(&b); err != nil {
		return err
	}
	return json.Unmarshal(b, r)
}
