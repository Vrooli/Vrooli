// Package sourcepolicy owns immutable source attribution and the corpus trust
// decisions used by journal, compaction, and recall.
package sourcepolicy

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

var ErrInvalid = errors.New("invalid source provenance or trust decision")

type Reference struct {
	SourceID, Author, ArtifactURI, ArtifactVersion, EvidenceChainID, ArtifactSHA256 string
}

func ReferenceFromProto(p *sharedv1.SourceReference) Reference {
	return Reference{
		SourceID: p.GetSourceId(), Author: p.GetAuthor(),
		ArtifactURI: p.GetArtifactUri(), ArtifactVersion: p.GetArtifactVersion(),
		EvidenceChainID: p.GetEvidenceChainId(), ArtifactSHA256: p.GetArtifactSha256(),
	}
}

func (r Reference) Proto() *sharedv1.SourceReference {
	if r == (Reference{}) {
		return nil
	}
	return &sharedv1.SourceReference{
		SourceId: r.SourceID, Author: r.Author,
		ArtifactUri: r.ArtifactURI, ArtifactVersion: r.ArtifactVersion,
		EvidenceChainId: r.EvidenceChainID, ArtifactSha256: r.ArtifactSHA256,
	}
}

func (r Reference) Validate() error {
	if r == (Reference{}) {
		return nil
	}
	switch {
	case r.SourceID == "" && r.ArtifactURI == "" && r.EvidenceChainID == "" && r.Author == "":
		return fmt.Errorf("%w: source, artifact, chain, or author required", ErrInvalid)
	case !validField(r.SourceID, 256) || !validField(r.Author, 256) ||
		!validField(r.ArtifactURI, 2048) || !validField(r.ArtifactVersion, 256) ||
		!validField(r.EvidenceChainID, 256):
		return fmt.Errorf("%w: source reference has invalid fields", ErrInvalid)
	case r.ArtifactURI == "" && (r.ArtifactVersion != "" || r.ArtifactSHA256 != ""):
		return fmt.Errorf("%w: artifact version and digest require artifact_uri", ErrInvalid)
	}
	if r.ArtifactSHA256 != "" {
		decoded, err := hex.DecodeString(r.ArtifactSHA256)
		if err != nil || len(decoded) != 32 || strings.ToLower(r.ArtifactSHA256) != r.ArtifactSHA256 {
			return fmt.Errorf("%w: artifact digest must be a lowercase SHA-256", ErrInvalid)
		}
	}
	return nil
}

func validField(value string, limit int) bool {
	return len(value) <= limit && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n\x00")
}

func storeReference(ctx context.Context, tx *sql.Tx, id, scope string, r Reference) error {
	if r == (Reference{}) {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO journal_source_references
(entry_id,scope,source_id,author,artifact_uri,artifact_version,evidence_chain_id,artifact_sha256)
VALUES (?,?,?,?,?,?,?,?)`, id, scope, r.SourceID, r.Author, r.ArtifactURI, r.ArtifactVersion, r.EvidenceChainID, r.ArtifactSHA256)
	return err
}

const (
	// Use these projections with an entries alias e in bounded read queries.
	ReferenceFields = `COALESCE(sr.source_id,''),COALESCE(sr.author,''),COALESCE(sr.artifact_uri,''),COALESCE(sr.artifact_version,''),COALESCE(sr.evidence_chain_id,''),COALESCE(sr.artifact_sha256,'')`
	ReferenceJoin   = ` LEFT JOIN journal_source_references sr ON sr.entry_id=e.id `
	TrustJoin       = ` LEFT JOIN entry_source_trust st ON st.entry_id=e.id `
	TrustFields     = `MAX(COALESCE(st.state,1), COALESCE((
  SELECT MAX(r.state) FROM restricted_source_entries r WHERE r.scope=e.scope AND r.entry_id=e.id
),1))`
	SummaryTrust = `CASE WHEN EXISTS(
      SELECT 1 FROM disputed_source_summaries d WHERE d.scope=s.scope AND d.id=s.id
    ) THEN 3 ELSE 1 END`
	SummaryCitations = `(SELECT json_group_array(child_id) FROM (
    SELECT child.child_id FROM tree_edges child
    WHERE child.parent_id=s.id AND (
      (child.child_kind='entry' AND EXISTS(
        SELECT 1 FROM entries e WHERE e.id=child.child_id AND e.scope=s.scope AND ` + Visible + `
      )) OR (child.child_kind='summary' AND EXISTS(
        SELECT 1 FROM summaries nested WHERE nested.id=child.child_id AND nested.scope=s.scope
      ))
    ) ORDER BY child.child_id
  ))`

	Visible = `NOT EXISTS (SELECT 1 FROM quarantined_source_entries q WHERE q.scope=e.scope AND q.entry_id=e.id)`
)

func (r *Reference) Destinations() []any {
	return []any{&r.SourceID, &r.Author, &r.ArtifactURI, &r.ArtifactVersion, &r.EvidenceChainID, &r.ArtifactSHA256}
}
