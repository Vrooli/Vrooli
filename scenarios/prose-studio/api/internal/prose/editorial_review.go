package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

const reviewLedgerReviewer = "prose-studio"

// ReviewIssue is one open finding reported by the authoritative review ledger.
// The list is validated but never changed by opening or marking a private copy.
type ReviewIssue struct {
	Finding  string `json:"finding"`
	Severity string `json:"severity"`
	Owner    string `json:"owner"`
	Action   string `json:"action"`
	Aspect   string `json:"aspect"`
}

// ReviewCopy is the exact ledger view accepted by the private writing desk.
// Owner, reviewer, open issues, flags, dismissals and the ledger binding must
// all belong to the same verified copy before any private piece is associated.
type ReviewCopy struct {
	ID             string          `json:"deliverable_id"`
	Owner          string          `json:"owner"`
	Version        string          `json:"version"`
	Kind           string          `json:"kind"`
	Title          string          `json:"title"`
	Text           string          `json:"copy"`
	SHA256         string          `json:"sha256"`
	ManifestSHA256 string          `json:"manifest_sha256"`
	Reviewer       string          `json:"reviewer"`
	Open           []ReviewIssue   `json:"open"`
	Flags          json.RawMessage `json:"flags"`
	Dismissals     json.RawMessage `json:"dismissals"`
	Binding        string          `json:"review_binding"`
}

type ReviewLink struct {
	PieceID string `json:"pieceId"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Changed bool   `json:"changed"`
}

// Keep the original ledger authoritative. Opening its verified version again
// reuses the private working copy without overwriting any changes or verdicts.
// A changed ledger binding (flags, dismissals or manifest state) is a new
// association instead of reusing a stale copy.
func (s *Studio) OpenReviewCopy(ctx context.Context, owner string, copy ReviewCopy) (ReviewLink, error) {
	out := ReviewLink{Version: copy.Version, SHA256: copy.SHA256}
	if owner == "" || !copy.valid(owner) {
		return out, errors.New("the review source is unavailable or changed. Reopen the verified original")
	}
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	ownerPath := resolveOwnerPath(owner)
	source := editorialDigest(ownerPath, copy.ID)
	part := editorialDigest(copy.Version, copy.SHA256, copy.ManifestSHA256, copy.Binding)
	found, err := reviewPieceOrLegacy(ctx, tx, source, part, copy.Version, copy.SHA256, copy.Text)
	if err != nil {
		return out, err
	}
	if found.known {
		out.PieceID, out.Changed = found.piece, found.changed
		return out, tx.Commit()
	}
	pieceID, err := createReviewPiece(ctx, tx, copy, source, part)
	if err != nil {
		return out, err
	}
	out.PieceID = pieceID
	return out, tx.Commit()
}

// Older desks stored only the version and copy digest. Keep their private
// edits reachable, but record the verified ledger binding on reuse.
func reviewPieceOrLegacy(ctx context.Context, tx *sql.Tx, source, part, version, digest, text string) (reviewPieceLookup, error) {
	found, err := findReviewPiece(ctx, tx, source, part, text)
	if err != nil || found.known {
		return found, err
	}
	legacy := editorialDigest(version, digest)
	previous, err := findReviewPiece(ctx, tx, source, legacy, text)
	if err != nil || !previous.known {
		return previous, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE desk_origins SET part=? WHERE owner=? AND kind='review' AND source_id=? AND part=?`, part, deskOwner, source, legacy)
	if err != nil {
		return reviewPieceLookup{}, err
	}
	return previous, nil
}

func createReviewPiece(ctx context.Context, tx *sql.Tx, copy ReviewCopy, source, part string) (string, error) {
	if copy.Title == "" {
		copy.Title = copy.ID
	}
	project, err := createDeskProject(ctx, tx, DeskNewProject{Title: copy.Title, Format: "article"}, deskNow(), true)
	if err != nil {
		return "", err
	}
	piece, err := insertDeskPiece(ctx, tx, project, DeskNewPiece{Title: copy.Title, Text: copy.Text, Source: "review:" + copy.ID + "@" + copy.Version}, 0, deskNow())
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_origins(owner,kind,source_id,part,piece_id) VALUES(?,'review',?,?,?)`, deskOwner, source, part, piece.ID)
	return piece.ID, err
}

type reviewPieceLookup struct {
	piece   string
	changed bool
	known   bool
}

func findReviewPiece(ctx context.Context, tx *sql.Tx, source, part, text string) (reviewPieceLookup, error) {
	var found reviewPieceLookup
	err := tx.QueryRowContext(ctx, `SELECT p.id,p.text!=? FROM desk_origins o JOIN desk_pieces p ON o.owner=p.owner AND o.piece_id=p.id WHERE o.owner=? AND o.kind='review' AND o.source_id=? AND o.part=?`, text, deskOwner, source, part).Scan(&found.piece, &found.changed)
	if errors.Is(err, sql.ErrNoRows) {
		return found, nil
	}
	if err != nil {
		return found, err
	}
	found.known = true
	return found, nil
}

func (c ReviewCopy) valid(owner string) bool {
	return owner != "" && c.validIdentity(owner) && c.validContent() &&
		c.validIssues() && c.validLedgerBinding(owner)
}

func (c ReviewCopy) validIdentity(owner string) bool {
	return c.ID != "" && c.Version != "" && c.Kind == "copy" &&
		c.Owner != "" && sameOwner(c.Owner, owner) &&
		c.Reviewer == reviewLedgerReviewer &&
		validDigest(c.SHA256) && validDigest(c.ManifestSHA256) && validDigest(c.Binding)
}

func (c ReviewCopy) validContent() bool {
	if c.Text == "" || !validDigest(c.SHA256) {
		return false
	}
	sum := sha256.Sum256([]byte(c.Text))
	return hex.EncodeToString(sum[:]) == c.SHA256
}

func (c ReviewCopy) validIssues() bool {
	if c.Open == nil {
		return false
	}
	for _, issue := range c.Open {
		if strings.TrimSpace(issue.Finding) == "" || !validSeverity(issue.Severity) {
			return false
		}
	}
	return true
}

func validSeverity(severity string) bool {
	return severity == "low" || severity == "medium" || severity == "high"
}

func validDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func (c ReviewCopy) validLedgerBinding(owner string) bool {
	if !validDigest(c.Binding) {
		return false
	}
	expected, err := ledgerBinding(resolveOwnerPath(owner), c)
	if err != nil || expected == "" {
		return false
	}
	return expected == c.Binding
}

func resolveOwnerPath(owner string) string {
	abs, err := filepath.Abs(owner)
	if err != nil {
		return filepath.Clean(owner)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs
	}
	return resolved
}

func sameOwner(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right) ||
		resolveOwnerPath(left) == resolveOwnerPath(right)
}
