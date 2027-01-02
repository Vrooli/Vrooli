package sharing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	"google.golang.org/protobuf/proto"
)

var (
	ErrUnavailable    = errors.New("this share is unavailable")
	ErrPreviewChanged = errors.New("preview the current share before granting access")
)

type Repository interface {
	Preview(context.Context, string, string, *v.ShareDraft) (*v.ViewerProjection, string, error)
	Create(context.Context, string, string, *v.ShareDraft, string) (*v.ShareGrant, error)
	List(context.Context, string) ([]*v.ShareGrant, error)
	Revoke(context.Context, string, string) (*v.ShareGrant, error)
	View(context.Context, string, string) (*v.ViewerProjection, error)
}

type sqliteRepository struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

func NewRepository(db database.SQLTxExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock}
}

func (r *sqliteRepository) Preview(ctx context.Context, owner, ownerSubject string, input *v.ShareDraft) (*v.ViewerProjection, string, error) {
	draft, err := normalizeDraft(owner, input)
	if err != nil {
		return nil, "", err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	projection, fingerprint, err := prepare(ctx, tx, owner, ownerSubject, draft, r.clock, r.clock.Now())
	if err != nil {
		return nil, "", err
	}
	return projection, uuid.NewString() + "." + fingerprint, nil
}

func prepare(ctx context.Context, tx *sql.Tx, owner, ownerSubject string, draft *v.ShareDraft, clock schedule.Clock, now time.Time) (*v.ViewerProjection, string, error) {
	if draft.ExpiresAtUnixSeconds <= now.Unix() {
		return nil, "", InvalidDraft("choose an expiration in the future")
	}
	projection, err := project(ctx, tx, ownerSubject, draft, clock, now, false)
	if err != nil {
		return nil, "", err
	}
	marshal := proto.MarshalOptions{Deterministic: true}
	spec, err := marshal.Marshal(draft)
	if err != nil {
		return nil, "", err
	}
	payload, err := marshal.Marshal(projection)
	if err != nil {
		return nil, "", err
	}
	hash := sha256.New()
	hash.Write([]byte(owner))
	specHash, payloadHash := sha256.Sum256(spec), sha256.Sum256(payload)
	hash.Write(specHash[:])
	hash.Write(payloadHash[:])
	return projection, hex.EncodeToString(hash.Sum(nil)), nil
}

const selectGrant = `SELECT id,draft,created_at,revoked_at,version FROM share_grants`

type scanner interface{ Scan(...any) error }

func readGrant(row scanner, owner string) (*v.ShareGrant, error) {
	grant := &v.ShareGrant{OwnerCode: owner, Draft: &v.ShareDraft{}}
	var raw []byte
	var revoked sql.NullInt64
	err := row.Scan(&grant.GrantId, &raw, &grant.CreatedAtUnixSeconds, &revoked, &grant.Version)
	if err != nil {
		return nil, err
	}
	if revoked.Valid {
		grant.RevokedAtUnixSeconds = proto.Int64(revoked.Int64)
	}
	return grant, proto.Unmarshal(raw, grant.Draft)
}

func (r *sqliteRepository) Create(ctx context.Context, owner, ownerSubject string, input *v.ShareDraft, expected string) (*v.ShareGrant, error) {
	draft, err := normalizeDraft(owner, input)
	if err != nil {
		return nil, err
	}
	previewID, fingerprint, ok := strings.Cut(expected, ".")
	nonce, err := uuid.Parse(previewID)
	if !ok || err != nil || nonce.Version() != 4 || nonce.String() != previewID || !IsCode(fingerprint) {
		return nil, ErrPreviewChanged
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	grant, err := readGrant(tx.QueryRowContext(ctx, selectGrant+` WHERE preview_digest=?`, expected), owner)
	if err == nil {
		if !proto.Equal(grant.Draft, draft) {
			return nil, ErrPreviewChanged
		}
		return grant, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	now := r.clock.Now()
	_, actual, err := prepare(ctx, tx, owner, ownerSubject, draft, r.clock, now)
	if err != nil {
		return nil, err
	}
	if fingerprint != actual {
		return nil, ErrPreviewChanged
	}
	encoded, err := proto.Marshal(draft)
	if err != nil {
		return nil, err
	}
	grant = &v.ShareGrant{GrantId: uuid.NewString(), OwnerCode: owner, Draft: draft, CreatedAtUnixSeconds: now.Unix(), Version: 1}
	_, err = tx.ExecContext(ctx, `INSERT INTO share_grants (id,owner_subject,recipient_code,expires_at,created_at,version,draft,preview_digest)
		VALUES (?,?,?,?,?,?,?,?)`, grant.GrantId, ownerSubject, draft.RecipientCode, draft.ExpiresAtUnixSeconds, grant.CreatedAtUnixSeconds, grant.Version, encoded, expected)
	if err != nil {
		return nil, err
	}
	return grant, tx.Commit()
}

func (r *sqliteRepository) List(ctx context.Context, owner string) ([]*v.ShareGrant, error) {
	rows, err := r.db.QueryContext(ctx, selectGrant+` ORDER BY created_at DESC,id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var grants []*v.ShareGrant
	for rows.Next() {
		grant, err := readGrant(rows, owner)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

func (r *sqliteRepository) Revoke(ctx context.Context, owner, id string) (*v.ShareGrant, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE share_grants SET revoked_at=?,version=version+1 WHERE id=? AND revoked_at IS NULL`, r.clock.Now().Unix(), id); err != nil {
		return nil, err
	}
	grant, err := readGrant(tx.QueryRowContext(ctx, selectGrant+` WHERE id=?`, id), owner)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	return grant, tx.Commit()
}

func (r *sqliteRepository) View(ctx context.Context, recipient, id string) (*v.ViewerProjection, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var raw []byte
	var ownerSubject string
	now := r.clock.Now()
	err = tx.QueryRowContext(ctx, `SELECT draft,owner_subject FROM share_grants WHERE id=? AND recipient_code=? AND revoked_at IS NULL AND expires_at>?`,
		id, recipient, now.Unix()).Scan(&raw, &ownerSubject)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	draft := &v.ShareDraft{}
	if err := proto.Unmarshal(raw, draft); err != nil {
		return nil, err
	}
	projection, err := project(ctx, tx, ownerSubject, draft, r.clock, now, true)
	if err != nil {
		return nil, err
	}
	if len(projection.Commitments) == 0 || r.clock.Now().Unix() >= draft.ExpiresAtUnixSeconds {
		return nil, ErrUnavailable
	}
	return projection, nil
}
