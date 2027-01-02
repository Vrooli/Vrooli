// Package contentaccess owns object-level authorization for original document
// bytes. Legacy documents receive no implicit owner or content grant.
package contentaccess

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

var ErrUnavailable = errors.New("document content unavailable")

type Metadata struct{ ID, Hash, MediaType string }
type DocumentLookup interface {
	GetContentMetadata(context.Context, string) (Metadata, error)
}
type OriginalReader interface {
	ReadOriginal(context.Context, Metadata) ([]byte, error)
}
type Grants interface {
	CanRead(context.Context, identity.Principal, string) (bool, error)
}
type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type SQLGrants struct {
	DB  DB
	Now func() time.Time
}

func (g SQLGrants) CanRead(ctx context.Context, p identity.Principal, id string) (bool, error) {
	if g.DB == nil || g.Now == nil || !p.IsVerified() || strings.TrimSpace(p.OwnerSubject()) == "" || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(id) == "" {
		return false, nil
	}
	var n int
	var err error
	if p.Kind == identity.ActorAgent && p.Source == identity.SourceAgentProvenance && p.Issuer == "" {
		err = g.DB.QueryRowContext(ctx, `SELECT 1 FROM document_content_delegations d JOIN document_content_grants g ON g.document_id=d.document_id AND g.owner_subject=d.owner_subject AND g.actor_kind=d.grantor_kind AND g.actor_source=d.grantor_source AND g.actor_issuer=d.grantor_issuer AND g.actor_subject=d.grantor_subject WHERE d.document_id=? AND d.owner_subject=? AND d.agent_run_id=? AND d.expires_at_unix>? AND g.expires_at_unix>? LIMIT 1`, id, p.OwnerSubject(), p.Subject, g.Now().Unix(), g.Now().Unix()).Scan(&n)
	} else {
		err = g.DB.QueryRowContext(ctx, `SELECT 1 FROM document_content_grants WHERE document_id=? AND owner_subject=? AND actor_kind=? AND actor_source=? AND actor_issuer=? AND actor_subject=? AND expires_at_unix>?`, id, p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, g.Now().Unix()).Scan(&n)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

type Service struct {
	Documents DocumentLookup
	Originals OriginalReader
	Grants    Grants
	Now       func() time.Time
}
type Original struct {
	DocumentID, Hash, MediaType string
	Content                     []byte
}

// Read checks object authority before lookup and again after reading. It hashes
// the returned bytes against immutable metadata and never discloses whether a
// denied document exists. Caller must use the original authenticated context.
func (s Service) Read(ctx context.Context, id string) (Original, error) {
	if s.Documents == nil || s.Originals == nil || s.Grants == nil || s.Now == nil || strings.TrimSpace(id) == "" || len(id) > 256 {
		return Original{}, ErrUnavailable
	}
	p, err := authn.RequireCapability(ctx, "document-manager:read")
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return Original{}, ErrUnavailable
	}
	ok, err := s.Grants.CanRead(ctx, p, id)
	if err != nil || !ok {
		return Original{}, ErrUnavailable
	}
	meta, err := s.Documents.GetContentMetadata(ctx, id)
	if err != nil || meta.ID != id || len(meta.Hash) != 64 {
		return Original{}, ErrUnavailable
	}
	data, err := s.Originals.ReadOriginal(ctx, meta)
	if err != nil || len(data) > 64<<20 {
		return Original{}, ErrUnavailable
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != meta.Hash {
		return Original{}, ErrUnavailable
	}
	current, err := s.Documents.GetContentMetadata(ctx, id)
	if err != nil || current != meta {
		return Original{}, ErrUnavailable
	}
	currentPrincipal, authErr := authn.RequireCapability(ctx, "document-manager:read")
	if authErr != nil || currentPrincipal.Kind != p.Kind || currentPrincipal.Subject != p.Subject || currentPrincipal.Source != p.Source || currentPrincipal.Issuer != p.Issuer || currentPrincipal.OwnerSubject() != p.OwnerSubject() {
		return Original{}, ErrUnavailable
	}
	ok, err = s.Grants.CanRead(ctx, p, id)
	if err != nil || !ok || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return Original{}, ErrUnavailable
	}
	return Original{DocumentID: id, Hash: meta.Hash, MediaType: meta.MediaType, Content: data}, nil
}
