package recall

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"slices"
	"time"

	"github.com/vrooli/api-core/database"

	"source-ledger/internal/policy"
)

//go:embed schema.sql
var projectionSchema string

func Schema() string { return projectionSchema }

const maxTextSnapshotBytes = 96 << 20

type textSnapshotVersion struct {
	scope, nextPinReview   string
	version, trustRevision int64
}

// Bind the release check to the projection actually used for ranking.
// A later read must never stamp an old result with a newer revision.
func (v textSnapshotVersion) token() string {
	if v.scope == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("recall-v1/%q/%d/%d/%q", v.scope, v.version, v.trustRevision, v.nextPinReview))))
}

func (s TextSnapshotStats) RecallRevision() string { return s.visibility.token() }

func (s *SQLiteSource) RecallRevision(ctx context.Context, scope string) (string, error) {
	v, err := s.recallVisibility(policy.WithScope(ctx, scope))
	if err != nil {
		return "", err
	}
	return v.token(), nil
}

// TextSnapshotStats exposes bounded projection-cache diagnostics without
// exposing projected memory content.
type TextSnapshotStats struct {
	visibility       textSnapshotVersion
	Cache            string
	NodeCount        int
	Bytes            int64
	LoadTime         time.Duration
	VersionReadTime  time.Duration
	Revision         int64
	TrustRevision    int64
	VersionStable    bool
	VersionAfterRead bool
}

func (s *SQLiteSource) readTextSnapshotVersion(ctx context.Context, scope string, now string) (textSnapshotVersion, error) {
	// Pin writes advance the same scope revision as projection writes.
	// Until the first scheduled review, a warm read only needs the two
	// owner revision counters. Never hold the cache lock across SQL.
	previous := s.text.cachedVersion(scope)
	key := textSnapshotVersion{scope: scope}
	const revisions = `SELECT COALESCE((SELECT version FROM recall_projection_revision WHERE scope=?),0),
 COALESCE((SELECT MAX(revision) FROM source_trust_decisions WHERE scope=?),0)`
	if previous.scope != "" && (previous.nextPinReview == "" || now < previous.nextPinReview) {
		err := s.db.QueryRowContext(ctx, revisions, scope, scope).Scan(&key.version, &key.trustRevision)
		if err != nil {
			return key, err
		}
		if key.version == previous.version {
			key.nextPinReview = previous.nextPinReview
			return key, nil
		}
	}
	err := s.db.QueryRowContext(ctx, revisions+`, COALESCE((
    SELECT MIN(p.review_at) FROM pins p JOIN entries e ON e.id=p.entry_id
    WHERE e.scope=? AND p.review_at>?
), '')`, scope, scope, scope, now).Scan(&key.version, &key.trustRevision, &key.nextPinReview)
	return key, err
}

// Category listings bypass the projection cache but use the same
// visibility revisions when the owner has installed the projection schema.
func (s *SQLiteSource) recallVisibility(ctx context.Context) (textSnapshotVersion, error) {
	if s.text == nil || database.IsTestMode(ctx) {
		return textSnapshotVersion{}, nil
	}
	return s.readTextSnapshotVersion(ctx, string(policy.ScopeFromContext(ctx)), time.Now().UTC().Format(time.RFC3339Nano))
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

func (s *SQLiteSource) projectedTextWithStats(ctx context.Context, scope string) ([]Node, TextSnapshotStats, error) {
	// Read the clock again after an expensive load. Pin expiry can change
	// the projection even if the ledger had no writes.
	readVersion := func() (textSnapshotVersion, error) {
		return s.readTextSnapshotVersion(ctx, scope, time.Now().UTC().Format(time.RFC3339Nano))
	}
	nodes, observed, err := s.text.getObserved(ctx, scope, readVersion, func() ([]Node, error) {
		return s.loadTextNodes(ctx, time.Now().UTC().Format(time.RFC3339Nano))
	}, textSnapshotSize, maxTextSnapshotBytes)
	stats := TextSnapshotStats{
		Cache: observed.cache, NodeCount: len(nodes), Bytes: observed.bytes,
		LoadTime: observed.loadTime, VersionReadTime: observed.versionReadTime,
		VersionStable: observed.versionStable, VersionAfterRead: observed.versionAfterRead,
	}
	stats.visibility = observed.versionBefore
	stats.Revision = observed.versionBefore.version
	stats.TrustRevision = observed.versionBefore.trustRevision
	// Recall attaches vectors to the node structs. The stored population
	// stays immutable and can be read simultaneously by other calls.
	return slices.Clone(nodes), stats, err
}

func (s *SQLiteSource) TextNodesWithStats(ctx context.Context) ([]Node, TextSnapshotStats, error) {
	scope := string(policy.ScopeFromContext(ctx))
	if s.text != nil && !database.IsTestMode(ctx) {
		return s.projectedTextWithStats(ctx, scope)
	}
	started := time.Now()
	nodes, err := s.loadTextNodes(ctx, time.Now().UTC().Format(time.RFC3339Nano))
	stats := TextSnapshotStats{Cache: "bypass", NodeCount: len(nodes), LoadTime: time.Since(started)}
	if err == nil {
		stats.Bytes = textSnapshotSize(nodes)
	}
	return nodes, stats, err
}
