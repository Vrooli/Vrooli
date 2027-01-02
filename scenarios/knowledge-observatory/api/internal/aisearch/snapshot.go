package aisearch

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"sort"
	"strconv"

	pkg "github.com/vrooli/ai-go/search"
)

// SnapshotReceipt is the body-free summary suitable for generation receipts.
// Source documents stay inside DocumentSnapshot and are only returned through
// bounded pages while a build is running.
type SnapshotReceipt struct {
	DocumentCount       int               `json:"document_count"`
	Digest              string            `json:"digest"`
	ExcludedSourceCount int               `json:"excluded_source_count"`
	ExclusionDigest     string            `json:"exclusion_digest"`
	Exclusions          []SourceExclusion `json:"exclusions,omitempty"`
}

// DocumentSnapshot is an immutable, deterministic in-memory view of a
// successfully loaded document source. Its private document slice is sorted
// by stable source ID and never returned directly to callers.
type DocumentSnapshot struct {
	docs            []pkg.SourceDoc
	exclusions      []SourceExclusion
	digest          string
	exclusionDigest string
}

var _ pkg.PagedSource = (*DocumentSnapshot)(nil)

// NewDocumentSnapshot loads a complete source and freezes the result for a
// single generation build. Any source error, cancellation, missing identity,
// or duplicate identity rejects the whole snapshot; partial data is never
// made available as a complete generation.
func NewDocumentSnapshot(ctx context.Context, source pkg.Source) (*DocumentSnapshot, error) {
	if source == nil {
		return nil, fmt.Errorf("aisearch snapshot: source is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var docs []pkg.SourceDoc
	var exclusions []SourceExclusion
	var err error
	if snapshotSource, ok := source.(SnapshotSource); ok {
		docs, exclusions, err = snapshotSource.LoadSnapshot(ctx)
	} else {
		docs, err = source.LoadAll(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("aisearch snapshot: load source: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return newDocumentSnapshot(ctx, docs, exclusions)
}

func newDocumentSnapshot(ctx context.Context, docs []pkg.SourceDoc, exclusions []SourceExclusion) (*DocumentSnapshot, error) {
	owned := make([]pkg.SourceDoc, len(docs))
	for i, doc := range docs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if doc.ID == "" {
			return nil, fmt.Errorf("aisearch snapshot: source document %d has an empty ID", i)
		}
		owned[i] = cloneSourceDoc(doc)
	}
	sort.Slice(owned, func(i, j int) bool { return owned[i].ID < owned[j].ID })
	for i := 1; i < len(owned); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if owned[i-1].ID == owned[i].ID {
			return nil, fmt.Errorf("aisearch snapshot: duplicate source ID %q", owned[i].ID)
		}
	}
	excluded := append([]SourceExclusion(nil), exclusions...)
	sort.Slice(excluded, func(i, j int) bool {
		if excluded[i].Scenario != excluded[j].Scenario {
			return excluded[i].Scenario < excluded[j].Scenario
		}
		return excluded[i].Path < excluded[j].Path
	})
	for i := range excluded {
		if excluded[i].Path == "" || excluded[i].Maturity == "" || excluded[i].Reason == "" {
			return nil, fmt.Errorf("aisearch snapshot: exclusion %d has incomplete identity", i)
		}
		if i > 0 && excluded[i-1].Scenario == excluded[i].Scenario && excluded[i-1].Path == excluded[i].Path {
			return nil, fmt.Errorf("aisearch snapshot: duplicate exclusion %q", excluded[i].Path)
		}
	}
	digest, err := snapshotDigest(ctx, owned)
	if err != nil {
		return nil, err
	}
	exclusionDigest := snapshotExclusionDigest(excluded)
	return &DocumentSnapshot{docs: owned, exclusions: excluded, digest: digest, exclusionDigest: exclusionDigest}, nil
}

// Receipt returns stable source and declared-exclusion digests without exposing
// document IDs, hashes, bodies, or metadata.
func (s *DocumentSnapshot) Receipt() SnapshotReceipt {
	if s == nil {
		return SnapshotReceipt{}
	}
	return SnapshotReceipt{
		DocumentCount:       len(s.docs),
		Digest:              s.digest,
		ExcludedSourceCount: len(s.exclusions),
		ExclusionDigest:     s.exclusionDigest,
		Exclusions:          cloneExclusions(s.exclusions),
	}
}

func cloneExclusions(exclusions []SourceExclusion) []SourceExclusion {
	return append([]SourceExclusion(nil), exclusions...)
}

func snapshotExclusionDigest(exclusions []SourceExclusion) string {
	h := sha256.New()
	_, _ = h.Write([]byte("knowledge-observatory/source-exclusions/v1\x00"))
	writeUint64(h, uint64(len(exclusions)))
	for _, exclusion := range exclusions {
		writeFramed(h, []byte(exclusion.Scenario))
		writeFramed(h, []byte(exclusion.Path))
		writeFramed(h, []byte(exclusion.Maturity))
		writeFramed(h, []byte(exclusion.Reason))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// LoadPage implements a bounded offset cursor over the frozen snapshot. The
// returned documents are defensive copies, so consumers cannot mutate later
// pages or the generation's source data.
func (s *DocumentSnapshot) LoadPage(ctx context.Context, request pkg.PageRequest) (pkg.SourcePage, error) {
	if s == nil {
		return pkg.SourcePage{}, fmt.Errorf("aisearch snapshot: snapshot is required")
	}
	if err := ctx.Err(); err != nil {
		return pkg.SourcePage{}, err
	}
	start, err := parseSnapshotCursor(request.Cursor)
	if err != nil {
		return pkg.SourcePage{}, err
	}
	if start > len(s.docs) {
		return pkg.SourcePage{}, fmt.Errorf("aisearch snapshot: cursor %d exceeds document count %d", start, len(s.docs))
	}
	limit := request.Limit
	if limit <= 0 {
		limit = pkg.DefaultSourcePageSize
	}
	if limit > pkg.MaxSourcePageSize {
		limit = pkg.MaxSourcePageSize
	}
	end := start + limit
	if end > len(s.docs) {
		end = len(s.docs)
	}
	page := pkg.SourcePage{Documents: make([]pkg.SourceDoc, end-start), Done: end == len(s.docs)}
	for i := start; i < end; i++ {
		if err := ctx.Err(); err != nil {
			return pkg.SourcePage{}, err
		}
		page.Documents[i-start] = cloneSourceDoc(s.docs[i])
	}
	if !page.Done {
		page.NextCursor = strconv.Itoa(end)
	}
	if err := ctx.Err(); err != nil {
		return pkg.SourcePage{}, err
	}
	return page, nil
}

func parseSnapshotCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	position, err := strconv.Atoi(cursor)
	if err != nil || position < 0 || strconv.Itoa(position) != cursor {
		return 0, fmt.Errorf("aisearch snapshot: invalid cursor %q", cursor)
	}
	return position, nil
}

func snapshotDigest(ctx context.Context, docs []pkg.SourceDoc) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	h := sha256.New()
	// Domain separation and a version tag make this digest's framing explicit.
	_, _ = h.Write([]byte("knowledge-observatory/source-snapshot/v1\x00"))
	writeUint64(h, uint64(len(docs)))
	for _, doc := range docs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		writeFramed(h, []byte(doc.ID))
		writeFramed(h, []byte(doc.ContentHash))
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeFramed(h hash.Hash, value []byte) {
	writeUint64(h, uint64(len(value)))
	_, _ = h.Write(value)
}

func writeUint64(h hash.Hash, value uint64) {
	var frame [8]byte
	binary.BigEndian.PutUint64(frame[:], value)
	_, _ = h.Write(frame[:])
}

func cloneSourceDoc(doc pkg.SourceDoc) pkg.SourceDoc {
	copy := doc
	copy.Meta = cloneMetaMap(doc.Meta)
	return copy
}

func cloneMetaMap(meta map[string]any) map[string]any {
	if meta == nil {
		return nil
	}
	copy := make(map[string]any, len(meta))
	for key, value := range meta {
		copy[key] = cloneMetaValue(value)
	}
	return copy
}

func cloneMetaValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMetaMap(typed)
	case []string:
		return append([]string(nil), typed...)
	case []any:
		copy := make([]any, len(typed))
		for i := range typed {
			copy[i] = cloneMetaValue(typed[i])
		}
		return copy
	case []byte:
		return append([]byte(nil), typed...)
	default:
		return value
	}
}

// sourceInventory returns a body-free defensive source ID/hash manifest for
// persistence beside a generation candidate.
func (s *DocumentSnapshot) sourceInventory() map[string]string {
	if s == nil {
		return nil
	}
	inventory := make(map[string]string, len(s.docs))
	for _, doc := range s.docs {
		inventory[doc.ID] = doc.ContentHash
	}
	return inventory
}
