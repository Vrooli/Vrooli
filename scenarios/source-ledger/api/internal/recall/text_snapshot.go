package recall

import (
	"context"
	_ "embed"
	"slices"
	"time"
)

//go:embed schema.sql
var projectionSchema string

func Schema() string { return projectionSchema }

const maxTextSnapshotBytes = 96 << 20

type textSnapshotVersion struct {
	scope, lastElapsedPinReview string
	version, trustRevision      int64
}

func (s *SQLiteSource) readTextSnapshotVersion(ctx context.Context, scope string, now string) (textSnapshotVersion, error) {
	key := textSnapshotVersion{scope: scope}
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE((SELECT version FROM recall_projection_revision WHERE scope=?),0), COALESCE((
    SELECT MAX(p.review_at) FROM pins p JOIN entries e ON e.id=p.entry_id
    WHERE e.scope=? AND p.review_at<=?
), ''), COALESCE((SELECT MAX(revision) FROM source_trust_decisions WHERE scope=?),0)`, scope, scope, now, scope).Scan(&key.version, &key.lastElapsedPinReview, &key.trustRevision)
	return key, err
}

func textSnapshotSize(nodes []Node) int64 {
	var size int64
	for _, n := range nodes {
		size += int64(320 + len(n.Text) + len(n.ID) + len(n.ParentID) + len(n.EntryID) + len(n.FacetID) + len(n.Source.SourceID) + len(n.Source.Author) + len(n.Source.ArtifactURI) + len(n.Source.ArtifactVersion) + len(n.Source.EvidenceChainID) + len(n.Source.ArtifactSHA256))
		for _, ids := range [][]string{n.EvidenceIDs, n.ReconciledIDs, n.CitationIDs} {
			for _, id := range ids {
				size += int64(16 + len(id))
			}
		}
	}
	return size
}

func (s *SQLiteSource) projectedText(ctx context.Context, scope string) ([]Node, error) {
	// Read the clock again after an expensive load. Pin expiry can change
	// the projection even if the ledger had no writes.
	readVersion := func() (textSnapshotVersion, error) {
		return s.readTextSnapshotVersion(ctx, scope, time.Now().UTC().Format(time.RFC3339Nano))
	}
	nodes, err := s.text.get(ctx, scope, readVersion, func() ([]Node, error) {
		return s.loadTextNodes(ctx, time.Now().UTC().Format(time.RFC3339Nano))
	}, textSnapshotSize, maxTextSnapshotBytes)
	// Recall attaches vectors to the node structs. The stored population
	// stays immutable and can be read simultaneously by other calls.
	return slices.Clone(nodes), err
}
