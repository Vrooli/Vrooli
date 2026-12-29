package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	artifacts "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
)

type contentClient interface {
	GetDraftCurrentRevision(context.Context, *connect.Request[artifacts.GetDraftCurrentRevisionRequest]) (*connect.Response[artifacts.GetDraftCurrentRevisionResponse], error)
	UpdateDraftBody(context.Context, *connect.Request[artifacts.UpdateDraftBodyRequest]) (*connect.Response[artifacts.UpdateDraftBodyResponse], error)
}

var ErrReturnChanged = errors.New("the original draft changed or is no longer editable. Open its current version or download an independent copy")
var errContentOffline = errors.New("Content Desk could not confirm this operation. Check the integration and retry, or download an independent copy")

func resolveContentDesk(ctx context.Context) (contentClient, error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "content-desk")
	if err != nil {
		return nil, errContentOffline
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return artifactsconnect.NewArtifactsServiceClient(client, base), nil
}

type DeskTarget struct {
	Kind       string `json:"kind"`
	SourceID   string `json:"sourceId"`
	DocumentID string `json:"documentId,omitempty"`
	BaseID     string `json:"baseId"`
	Digest     string `json:"digest"`
}

type ReturnApproval struct {
	Target  DeskTarget `json:"target"`
	Consent bool       `json:"consent"`
}

type ContentPreview struct {
	Target DeskTarget `json:"target"`
	Text   string     `json:"text"`
}

func bodyDigest(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

func (s *Studio) PreviewContent(ctx context.Context, id string) (ContentPreview, error) {
	var out ContentPreview
	if id == "" || len(id) > 200 {
		return out, errors.New("provide a Content Desk draft ID")
	}
	client, err := s.contentDesk(ctx)
	if err != nil {
		return out, err
	}
	res, err := client.GetDraftCurrentRevision(ctx, connect.NewRequest(&artifacts.GetDraftCurrentRevisionRequest{Id: id}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return out, sql.ErrNoRows
		}
		return out, errContentOffline
	}
	return verifiedPreview(id, res.Msg.CurrentRevision)
}

func verifiedPreview(id string, current *artifacts.DraftCurrentRevision) (ContentPreview, error) {
	var out ContentPreview
	if current == nil || current.DraftId != id || current.RevisionId == "" || !current.HasStoredRevision || current.BodySha256 != bodyDigest(current.Body) {
		return out, ErrReturnChanged
	}
	out.Target = DeskTarget{Kind: "content-desk", SourceID: id, BaseID: current.RevisionId, Digest: current.BodySha256}
	out.Text = current.Body
	return out, nil
}

// Read the immutable version again on import. A pasted file or URL is never
// sufficient to authorize replacing somebody else's draft.
func (s *Studio) OpenContent(ctx context.Context, id string, target DeskTarget) (DeskPiece, error) {
	var p DeskPiece
	preview, err := s.PreviewContent(ctx, id)
	if err != nil {
		return p, err
	}
	if preview.Target != target {
		return p, ErrReturnChanged
	}
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	var known string
	err = tx.QueryRowContext(ctx, `SELECT piece_id FROM desk_origins WHERE owner=? AND kind='content-desk' AND source_id=? AND part=?`, deskOwner, id, target.BaseID).Scan(&known)
	if err == nil {
		return deskPiece(ctx, tx, known)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	title := projectedTitle(preview.Text)
	now := deskNow()
	project, err := createDeskProject(ctx, tx, DeskNewProject{Title: title, Format: "Article"}, now, false)
	if err != nil {
		return p, err
	}
	p, err = insertDeskPiece(ctx, tx, project, DeskNewPiece{Title: title, Format: "Article", Text: preview.Text}, 0, now)
	if err != nil {
		return p, err
	}
	if err = bindTarget(ctx, tx, p.ID, target); err != nil {
		return p, err
	}
	p, err = deskPiece(ctx, tx, p.ID)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

func bindTarget(ctx context.Context, tx *sql.Tx, piece string, d DeskTarget) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_origins(owner,kind,source_id,part,piece_id) VALUES(?,?,?,?,?)`, deskOwner, d.Kind, d.SourceID, d.BaseID, piece)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_destinations(owner,piece_id,kind,source_id,document_id,base_id,digest) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(owner,piece_id) DO UPDATE SET base_id=excluded.base_id,digest=excluded.digest`, deskOwner, piece, d.Kind, d.SourceID, d.DocumentID, d.BaseID, d.Digest)
	return err
}

func readTarget(ctx context.Context, db editorialStore, piece string) (DeskTarget, error) {
	var d DeskTarget
	err := db.QueryRowContext(ctx, `SELECT kind,source_id,document_id,base_id,digest FROM desk_destinations WHERE owner=? AND piece_id=?`, deskOwner, piece).Scan(&d.Kind, &d.SourceID, &d.DocumentID, &d.BaseID, &d.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		// Older desks retained immutable origins before destination bindings
		// existed. Recover only the first imported version and its exact digest.
		var text string
		err = db.QueryRowContext(ctx, `SELECT o.kind,o.source_id,s.document_id,o.part,v.text
 FROM desk_origins o JOIN prose_sections s ON s.id=o.source_id
 JOIN desk_versions v ON v.owner=o.owner AND v.piece_id=o.piece_id AND v.parent_id=''
 WHERE o.owner=? AND o.piece_id=? AND o.kind='section' ORDER BY o.rowid,v.rowid LIMIT 1`, deskOwner, piece).Scan(&d.Kind, &d.SourceID, &d.DocumentID, &d.BaseID, &text)
		if errors.Is(err, sql.ErrNoRows) {
			return d, nil
		}
		d.Digest = bodyDigest(text)
	}
	return d, err
}

func (s *Studio) Destination(ctx context.Context, id string) (DeskTarget, error) {
	return readTarget(ctx, s.service.db, id)
}

func (in ReturnApproval) valid() bool {
	d := in.Target
	return in.Consent && d.BaseID != "" && d.SourceID != "" && (d.Kind == "section" || d.Kind == "content-desk")
}

type pieceReturn struct {
	target                        DeskTarget
	id, key, digest, text, result string
}

// A pending receipt binds the frozen text to one owner revision before any
// external write. A retry after a lost response uses the same operation key.
func (s *Studio) ReturnPiece(ctx context.Context, id string, generation int, in ReturnApproval) (DeskTarget, error) {
	d := in.Target
	if !in.valid() {
		return d, errors.New("review the destination and confirm the return")
	}
	if d.Kind == "section" {
		release, err := s.service.beginDocumentWrite(d.DocumentID)
		if err != nil {
			return d, err
		}
		defer release()
	}
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	op, err := prepareReturn(ctx, tx, id, generation, d)
	if err != nil {
		return d, err
	}
	if op.result != "" {
		return op.destination(), nil
	}
	if d.Kind == "section" {
		op.result, err = replaceSection(ctx, tx, d, op.text)
		if err != nil {
			return d, err
		}
		return op.acknowledge(ctx, tx)
	}
	if err = tx.Commit(); err != nil {
		return d, err
	}
	return s.returnContent(ctx, op)
}

func prepareReturn(ctx context.Context, tx *sql.Tx, id string, generation int, d DeskTarget) (pieceReturn, error) {
	op := pieceReturn{target: d, id: id}
	p, err := editorialPiece(ctx, tx, id, generation)
	if err != nil {
		return op, err
	}
	if strings.TrimSpace(p.Text) == "" {
		return op, errors.New("a blank draft cannot replace the original")
	}
	op.text = p.Text
	op.digest = bodyDigest(p.Text)
	op.key = editorialDigest("prose-studio-return", id, d, op.digest)
	var revision string
	err = tx.QueryRowContext(ctx, `SELECT revision_id,result_id FROM desk_returns WHERE owner=? AND operation_key=?`, deskOwner, op.key).Scan(&revision, &op.result)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return op, err
	}
	if op.result != "" {
		return op, nil
	}
	if err = op.validateBase(ctx, tx); err != nil {
		return op, err
	}
	if revision != "" {
		return op, nil
	}
	p, err = editorialSnapshot(ctx, tx, p, "Before return")
	if err != nil {
		return op, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_returns(owner,operation_key,piece_id,revision_id,base_id) VALUES(?,?,?,?,?)`, deskOwner, op.key, id, p.HeadID, d.BaseID)
	return op, err
}

func (op pieceReturn) validateBase(ctx context.Context, tx *sql.Tx) error {
	saved, err := readTarget(ctx, tx, op.id)
	if err != nil {
		return err
	}
	if saved != op.target {
		return ErrReturnChanged
	}
	if op.target.Digest == op.digest {
		return errors.New("the working text already matches the imported copy")
	}
	return nil
}

func (s *Studio) returnContent(ctx context.Context, op pieceReturn) (DeskTarget, error) {
	d := op.target
	client, err := s.contentDesk(ctx)
	if err != nil {
		return d, err
	}
	guard := &artifacts.DraftRevisionGuard{DraftId: d.SourceID, RevisionId: d.BaseID, BodySha256: d.Digest, IdempotencyKey: op.key}
	res, err := client.UpdateDraftBody(ctx, connect.NewRequest(&artifacts.UpdateDraftBodyRequest{Guard: guard, Body: op.text}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return d, ErrReturnChanged
		}
		return d, errContentOffline
	}
	if !op.confirms(res.Msg) {
		return d, errContentOffline
	}
	op.result = res.Msg.RevisionId
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	return op.acknowledge(ctx, tx)
}

func (op pieceReturn) confirms(res *artifacts.UpdateDraftBodyResponse) bool {
	return res.Draft != nil && res.Draft.Id == op.target.SourceID && res.Draft.Body == op.text && res.RevisionId != "" && res.RevisionId != op.target.BaseID
}

func (op pieceReturn) destination() DeskTarget {
	d := op.target
	d.BaseID, d.Digest = op.result, op.digest
	return d
}

func (op pieceReturn) acknowledge(ctx context.Context, tx *sql.Tx) (DeskTarget, error) {
	res, err := tx.ExecContext(ctx, `UPDATE desk_returns SET result_id=? WHERE owner=? AND operation_key=? AND result_id=''`, op.result, deskOwner, op.key)
	if err != nil {
		return op.target, err
	}
	d := op.destination()
	if n, _ := res.RowsAffected(); n == 1 {
		if err = bindTarget(ctx, tx, op.id, d); err != nil {
			return d, err
		}
	}
	return d, tx.Commit()
}
