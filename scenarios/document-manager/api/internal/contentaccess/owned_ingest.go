package contentaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"document-manager/internal/intake"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

type IntakeWriter interface {
	Ingest(context.Context, intake.IngestInput) (intake.Document, bool, error)
}
type OwnedIngest struct {
	Intake IntakeWriter
	Grants SQLGrants
	Now    func() time.Time
}

// Ingest establishes a self-only, bounded original-content grant after an
// independently authenticated human supplies the complete bytes. Knowing a
// document ID or hash alone cannot claim an existing document. Duplicate bytes
// may reuse storage, but ownership is granted only to the submitting actor.
// A failed grant can leave an inaccessible ingested document; retrying the same
// bytes safely reuses it and attempts the grant again.
func (s OwnedIngest) Ingest(ctx context.Context, content []byte, name, privacy string, expires time.Time) (Metadata, error) {
	if s.Intake == nil || s.Grants.DB == nil || s.Grants.Now == nil || s.Now == nil || len(content) == 0 || len(content) > 64<<20 || strings.TrimSpace(name) == "" || len(name) > 512 || strings.ContainsAny(name, "\x00\r\n") {
		return Metadata{}, ErrUnavailable
	}
	switch privacy {
	case "", "public", "internal", "confidential", "secret":
	default:
		return Metadata{}, ErrUnavailable
	}
	now := s.Now()
	if expires.IsZero() || !expires.After(now) || expires.After(now.Add(366*24*time.Hour)) {
		return Metadata{}, ErrUnavailable
	}
	human, err := authorizedIngestHuman(ctx, now)
	if err != nil {
		return Metadata{}, ErrUnavailable
	}
	doc, _, err := s.Intake.Ingest(ctx, intake.IngestInput{Content: content, SourceName: name, PrivacyClass: privacy})
	if err != nil {
		return Metadata{}, ErrUnavailable
	}
	digest := sha256.Sum256(content)
	if strings.TrimSpace(doc.ID) == "" || len(doc.ID) > 256 || doc.ContentSHA256 != hex.EncodeToString(digest[:]) {
		return Metadata{}, ErrUnavailable
	}
	current, err := authorizedIngestHuman(ctx, s.Now())
	if err != nil || current.Subject != human.Subject || current.Issuer != human.Issuer || current.Source != human.Source || current.OwnerSubject() != human.OwnerSubject() || !expires.After(s.Now()) {
		return Metadata{}, ErrUnavailable
	}
	_, err = s.Grants.DB.ExecContext(ctx, `INSERT INTO document_content_grants (document_id,owner_subject,actor_kind,actor_source,actor_issuer,actor_subject,expires_at_unix) VALUES (?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, doc.ID, human.OwnerSubject(), string(human.Kind), string(human.Source), human.Issuer, human.Subject, expires.Unix())
	if err != nil {
		return Metadata{}, ErrUnavailable
	}
	return Metadata{ID: doc.ID, Hash: doc.ContentSHA256, MediaType: doc.DetectedMIME}, nil
}
func authorizedIngestHuman(ctx context.Context, now time.Time) (identity.Principal, error) {
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) {
		return identity.Principal{}, ErrUnavailable
	}
	actual, err := authn.RequireOperation(ctx, "document-manager:write", "document.original.ingest", "document-manager:ingest")
	if err != nil || !actual.IsHuman() || actual.Subject != p.Subject || actual.Issuer != p.Issuer || actual.Source != p.Source || actual.OwnerSubject() != p.OwnerSubject() {
		return identity.Principal{}, ErrUnavailable
	}
	return p, nil
}
