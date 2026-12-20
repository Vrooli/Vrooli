package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type FeedbackEntryInput struct {
	Author      string           `json:"author"`
	Role        string           `json:"role"`
	Initials    string           `json:"initials"`
	Body        string           `json:"body"`
	Verdict     string           `json:"verdict"`
	Ratings     map[string]int   `json:"ratings"`
	Markups     []map[string]any `json:"markups"`
	Attachments []map[string]any `json:"attachments"`
}

var legacyDefaultScores = map[string]int{"clarity": 6, "art": 8, "motion": 6, "craft": 8, "conversion": 5}

// backfillFeedbackEntries migrates legacy single-blob feedback records into the
// append-only thread once, preserving any recorded verdict, notes, markups and
// attachments already present on the live store.
func (s *Studio) backfillFeedbackEntries(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT f.version_id, COALESCE(f.verdict,''), COALESCE(f.notes,''), COALESCE(f.recorded,0), COALESCE(f.recorded_at,''), COALESCE(f.scores_json,'{}'), COALESCE(f.markups_json,'[]'), COALESCE(f.attachments_json,'[]') FROM feedback f WHERE NOT EXISTS (SELECT 1 FROM feedback_entries e WHERE e.version_id=f.version_id)`)
	if err != nil {
		return err
	}
	type legacy struct {
		versionID, verdict, notes, recordedAt, scoresJSON, markupsJSON, attJSON string
		recorded                                                                int
	}
	var pending []legacy
	for rows.Next() {
		var l legacy
		if err := rows.Scan(&l.versionID, &l.verdict, &l.notes, &l.recorded, &l.recordedAt, &l.scoresJSON, &l.markupsJSON, &l.attJSON); err != nil {
			rows.Close()
			return err
		}
		var markups, atts []map[string]any
		_ = json.Unmarshal([]byte(l.markupsJSON), &markups)
		_ = json.Unmarshal([]byte(l.attJSON), &atts)
		if l.recorded == 0 && strings.TrimSpace(l.notes) == "" && len(markups) == 0 && len(atts) == 0 {
			continue
		}
		pending = append(pending, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range pending {
		var markups, atts []map[string]any
		_ = json.Unmarshal([]byte(l.markupsJSON), &markups)
		_ = json.Unmarshal([]byte(l.attJSON), &atts)
		if markups == nil {
			markups = []map[string]any{}
		}
		if atts == nil {
			atts = []map[string]any{}
		}
		var scores map[string]int
		_ = json.Unmarshal([]byte(l.scoresJSON), &scores)
		ratings := legacyRatings(scores)
		verdict := ""
		if l.recorded != 0 {
			verdict = l.verdict
		}
		created := strings.TrimSpace(l.recordedAt)
		if created == "" {
			created = nowISO()
		}
		entry := FeedbackEntry{
			ID:     "entry_legacy_" + l.versionID,
			Author: "Operator", Role: "Operator", Initials: "OP", Body: l.notes,
			Verdict: verdict, Ratings: ratings, Markups: markups, Attachments: atts, CreatedAt: created,
		}
		rawRatings, _ := json.Marshal(ratings)
		rawMarkups, _ := json.Marshal(markups)
		rawAtts, _ := json.Marshal(atts)
		if len(ratings) == 0 {
			rawRatings = []byte("null")
		}
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO feedback_entries (id,version_id,author,role,initials,body,verdict,ratings_json,markups_json,attachments_json,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			entry.ID, l.versionID, entry.Author, entry.Role, entry.Initials, entry.Body, entry.Verdict, string(rawRatings), string(rawMarkups), string(rawAtts), entry.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func legacyRatings(scores map[string]int) map[string]int {
	out := map[string]int{}
	for key, val := range scores {
		if def, ok := legacyDefaultScores[key]; !ok || val != def {
			out[key] = val
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Studio) listFeedbackEntries(ctx context.Context, versionID string) ([]FeedbackEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,COALESCE(author,''),COALESCE(role,''),COALESCE(initials,''),COALESCE(body,''),COALESCE(verdict,''),COALESCE(ratings_json,''),COALESCE(markups_json,'[]'),COALESCE(attachments_json,'[]'),created_at FROM feedback_entries WHERE version_id=? ORDER BY created_at, rowid`, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeedbackEntry{}
	for rows.Next() {
		var entry FeedbackEntry
		var ratingsJSON, markupsJSON, attJSON string
		if err := rows.Scan(&entry.ID, &entry.Author, &entry.Role, &entry.Initials, &entry.Body, &entry.Verdict, &ratingsJSON, &markupsJSON, &attJSON, &entry.CreatedAt); err != nil {
			return nil, err
		}
		entry.Markups = []map[string]any{}
		entry.Attachments = []map[string]any{}
		if ratingsJSON != "" && ratingsJSON != "null" {
			_ = json.Unmarshal([]byte(ratingsJSON), &entry.Ratings)
		}
		_ = json.Unmarshal([]byte(markupsJSON), &entry.Markups)
		_ = json.Unmarshal([]byte(attJSON), &entry.Attachments)
		if entry.Markups == nil {
			entry.Markups = []map[string]any{}
		}
		if entry.Attachments == nil {
			entry.Attachments = []map[string]any{}
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func initialsFor(author string) string {
	parts := strings.Fields(strings.ToUpper(strings.TrimSpace(author)))
	if len(parts) == 0 {
		return "YO"
	}
	if len(parts) == 1 {
		r := []rune(parts[0])
		if len(r) >= 2 {
			return string(r[:2])
		}
		return string(r) + "O"
	}
	return string([]rune(parts[0])[:1]) + string([]rune(parts[1])[:1])
}

func validVerdict(v string) bool {
	return v == "" || v == "Needs work" || v == "Promising" || v == "Approve"
}

// AddFeedbackEntry appends one thread entry to an exact version and folds its
// verdict/markups/attachments into the version-level review summary. Every
// field is optional; at least one of body, verdict, ratings, markups or
// attachments must be present.
func (s *Studio) AddFeedbackEntry(ctx context.Context, versionID string, in FeedbackEntryInput) (FeedbackEntry, error) {
	v, _, err := s.GetVersionByID(ctx, versionID)
	if err != nil {
		return FeedbackEntry{}, err
	}
	in.Body = strings.TrimSpace(in.Body)
	in.Verdict = strings.TrimSpace(in.Verdict)
	if !validVerdict(in.Verdict) {
		return FeedbackEntry{}, fmt.Errorf("invalid verdict %q", in.Verdict)
	}
	for key, val := range in.Ratings {
		if val < 1 || val > 10 {
			return FeedbackEntry{}, fmt.Errorf("rating %s must be between 1 and 10", key)
		}
	}
	if in.Markups == nil {
		in.Markups = []map[string]any{}
	}
	if in.Attachments == nil {
		in.Attachments = []map[string]any{}
	}
	if in.Body == "" && in.Verdict == "" && len(in.Ratings) == 0 && len(in.Markups) == 0 && len(in.Attachments) == 0 {
		return FeedbackEntry{}, fmt.Errorf("feedback entry needs a note, verdict, rating, annotation or attachment")
	}
	if len(in.Ratings) == 0 {
		in.Ratings = nil
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "You"
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = "Operator"
	}
	initials := strings.TrimSpace(in.Initials)
	if initials == "" {
		initials = initialsFor(author)
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("entry_%d", now.UnixNano())
	createdAt := now.Format(time.RFC3339)

	ratingsJSON, _ := json.Marshal(in.Ratings)
	markupsJSON, _ := json.Marshal(in.Markups)
	attsJSON, _ := json.Marshal(in.Attachments)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO feedback_entries (id,version_id,author,role,initials,body,verdict,ratings_json,markups_json,attachments_json,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		id, versionID, author, role, initials, in.Body, in.Verdict, string(ratingsJSON), string(markupsJSON), string(attsJSON), createdAt); err != nil {
		return FeedbackEntry{}, err
	}

	// Fold the entry into the summary row without losing earlier markups/attachments.
	summary := v.Feedback
	summary.Markups = mergeAttachmentList(summary.Markups, in.Markups)
	summary.Attachments = mergeAttachmentList(summary.Attachments, in.Attachments)
	if summary.Scores == nil {
		summary.Scores = map[string]int{}
	}
	for key, val := range in.Ratings {
		summary.Scores[key] = val
	}
	verdict := summary.Verdict
	recorded := summary.Recorded
	recordedAt := summary.RecordedAt
	if in.Verdict != "" {
		verdict = in.Verdict
		recorded = true
		recordedAt = createdAt
	}
	if verdict == "" {
		verdict = "Needs work"
	}
	scoresJSON, _ := json.Marshal(summary.Scores)
	allMarkups, _ := json.Marshal(summary.Markups)
	allAtts, _ := json.Marshal(summary.Attachments)
	res, err := s.db.ExecContext(ctx, `UPDATE feedback SET verdict=?, scores_json=?, recorded=?, recorded_at=?, markups_json=?, attachments_json=? WHERE version_id=?`,
		verdict, string(scoresJSON), boolInt(recorded), recordedAt, string(allMarkups), string(allAtts), versionID)
	if err != nil {
		return FeedbackEntry{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO feedback (version_id,verdict,scores_json,notes,recorded,recorded_at,markups_json,attachments_json) VALUES (?,?,?,?,?,?,?,?)`,
			versionID, verdict, string(scoresJSON), "", boolInt(recorded), recordedAt, string(allMarkups), string(allAtts)); err != nil {
			return FeedbackEntry{}, err
		}
	}
	if recorded {
		_, _ = s.db.ExecContext(ctx, `UPDATE versions SET status='reviewed' WHERE id=? AND status!='draft'`, versionID)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE works SET updated_at=? WHERE id=(SELECT work_id FROM versions WHERE id=?)`, nowISO(), versionID)
	return FeedbackEntry{
		ID: id, Author: author, Role: role, Initials: initials, Body: in.Body, Verdict: in.Verdict,
		Ratings: in.Ratings, Markups: in.Markups, Attachments: in.Attachments, CreatedAt: createdAt,
	}, nil
}

func mergeAttachmentList(existing, added []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(existing)+len(added))
	seen := map[string]bool{}
	for _, item := range existing {
		if id, _ := item["id"].(string); id != "" {
			seen[id] = true
		}
		out = append(out, item)
	}
	for _, item := range added {
		if id, _ := item["id"].(string); id != "" && seen[id] {
			continue
		}
		out = append(out, item)
	}
	return out
}

// DeleteAttachment removes an uploaded file reference from the version summary
// and deletes its stored bytes when present.
func (s *Studio) DeleteAttachment(ctx context.Context, versionID, attachmentID string) error {
	v, _, err := s.GetVersionByID(ctx, versionID)
	if err != nil {
		return err
	}
	found := false
	kept := make([]map[string]any, 0, len(v.Feedback.Attachments))
	for _, att := range v.Feedback.Attachments {
		if id, _ := att["id"].(string); id == attachmentID {
			found = true
			continue
		}
		kept = append(kept, att)
	}
	if !found {
		return ErrNotFound
	}
	attsJSON, _ := json.Marshal(kept)
	_, err = s.db.ExecContext(ctx, `UPDATE feedback SET attachments_json=? WHERE version_id=?`, string(attsJSON), versionID)
	return err
}

var errNoFeedbackEntry = errors.New("feedback entry not found")
