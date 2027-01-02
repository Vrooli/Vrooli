package aisearch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	pkg "github.com/vrooli/ai-go/search"
)

type snapshotSource struct {
	docs []pkg.SourceDoc
	err  error
}

func (s snapshotSource) LoadAll(ctx context.Context) ([]pkg.SourceDoc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.docs, nil
}

func TestDocumentSnapshotDigestIsDeterministicAndTracksEveryIdentityAndHash(t *testing.T) {
	input := []pkg.SourceDoc{
		{ID: "z", ContentHash: "hash-z"},
		{ID: "a", ContentHash: "hash-a"},
	}
	first, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: input})
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{input[1], input[0]}})
	if err != nil {
		t.Fatal(err)
	}
	if first.Receipt().Digest != second.Receipt().Digest {
		t.Fatalf("permutation changed digest: %s != %s", first.Receipt().Digest, second.Receipt().Digest)
	}
	if first.Receipt().DocumentCount != len(input) {
		t.Fatalf("count = %d, want %d", first.Receipt().DocumentCount, len(input))
	}

	for _, changed := range []pkg.SourceDoc{
		{ID: "a", ContentHash: "changed-a"},
		{ID: "b", ContentHash: "hash-a"},
	} {
		modified := []pkg.SourceDoc{{ID: "z", ContentHash: "hash-z"}, changed}
		snapshot, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: modified})
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Receipt().Digest == first.Receipt().Digest {
			t.Fatalf("change to ID/hash pair did not change digest: %+v", changed)
		}
	}

	// Length framing distinguishes the pair sequences ["a", "bc"] and
	// ["ab", "c"], which would collide under raw concatenation.
	left, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "a", ContentHash: "bc"}}})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "ab", ContentHash: "c"}}})
	if err != nil {
		t.Fatal(err)
	}
	if left.Receipt().Digest == right.Receipt().Digest {
		t.Fatal("ambiguous concatenation produced the same digest")
	}
}

func TestDocumentSnapshotPagesAreSortedBoundedAndDefensive(t *testing.T) {
	meta := map[string]any{"labels": []string{"one", "two"}}
	snapshot, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{
		{ID: "c", ContentHash: "c", Meta: map[string]any{"n": 3}},
		{ID: "a", ContentHash: "a", Meta: meta},
		{ID: "b", ContentHash: "b"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Mutating source-owned data after snapshot creation cannot alter its page.
	meta["labels"].([]string)[0] = "mutated"
	first, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{first.Documents[0].ID, first.Documents[1].ID}; !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("first IDs = %v", got)
	}
	if first.Done || first.NextCursor != "2" {
		t.Fatalf("first page = %+v, want next cursor 2", first)
	}
	first.Documents[0].Meta["labels"].([]string)[0] = "page-mutated"
	second, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Cursor: first.NextCursor, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Documents) != 1 || second.Documents[0].ID != "c" || !second.Done || second.NextCursor != "" {
		t.Fatalf("second page = %+v", second)
	}
	replay, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := replay.Documents[0].Meta["labels"].([]string)[0]; got != "one" {
		t.Fatalf("snapshot metadata was mutated through a page: %q", got)
	}
}

func TestDocumentSnapshotPageLimitAndEmptyCorpusBoundaries(t *testing.T) {
	large := make([]pkg.SourceDoc, pkg.MaxSourcePageSize+2)
	for i := range large {
		large[i] = pkg.SourceDoc{ID: fmt.Sprintf("doc-%05d", i), ContentHash: "h"}
	}
	snapshot, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: large})
	if err != nil {
		t.Fatal(err)
	}
	page, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Limit: pkg.MaxSourcePageSize + 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Documents) != pkg.MaxSourcePageSize || page.Done || page.NextCursor != fmt.Sprint(pkg.MaxSourcePageSize) {
		t.Fatalf("oversized request returned %d docs, done=%v cursor=%q", len(page.Documents), page.Done, page.NextCursor)
	}
	last, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Cursor: page.NextCursor, Limit: pkg.MaxSourcePageSize})
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Documents) != 2 || !last.Done {
		t.Fatalf("tail page returned %d docs, done=%v", len(last.Documents), last.Done)
	}

	empty, err := NewDocumentSnapshot(context.Background(), snapshotSource{})
	if err != nil {
		t.Fatal(err)
	}
	emptyPage, err := empty.LoadPage(context.Background(), pkg.PageRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyPage.Documents) != 0 || !emptyPage.Done || emptyPage.NextCursor != "" {
		t.Fatalf("empty corpus page = %+v", emptyPage)
	}
}

func TestDocumentSnapshotRejectsInvalidCursorsAndStrictLoadFailures(t *testing.T) {
	snapshot, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "a", ContentHash: "h"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{"-1", "+1", "01", "not-a-number"} {
		if _, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Cursor: cursor, Limit: 1}); err == nil {
			t.Errorf("cursor %q accepted", cursor)
		}
	}
	if _, err := snapshot.LoadPage(context.Background(), pkg.PageRequest{Cursor: "2", Limit: 1}); err == nil {
		t.Fatal("cursor past corpus accepted")
	}

	loadErr := errors.New("incomplete source")
	if partial, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "a"}}, err: loadErr}); err == nil || partial != nil || !errors.Is(err, loadErr) {
		t.Fatalf("failed LoadAll returned snapshot=%v err=%v", partial, err)
	}
	if partial, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ContentHash: "missing-id"}}}); err == nil || partial != nil {
		t.Fatalf("empty ID returned snapshot=%v err=%v", partial, err)
	}
	if partial, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "a"}, {ID: "a"}}}); err == nil || partial != nil {
		t.Fatalf("duplicate ID returned snapshot=%v err=%v", partial, err)
	}
}

func TestDocumentSnapshotHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if snapshot, err := NewDocumentSnapshot(ctx, snapshotSource{docs: []pkg.SourceDoc{{ID: "a"}}}); !errors.Is(err, context.Canceled) || snapshot != nil {
		t.Fatalf("canceled load returned snapshot=%v err=%v", snapshot, err)
	}

	snapshot, err := NewDocumentSnapshot(context.Background(), snapshotSource{docs: []pkg.SourceDoc{{ID: "a", ContentHash: "h"}}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := snapshot.LoadPage(ctx, pkg.PageRequest{Limit: 1})
	if !errors.Is(err, context.Canceled) || len(page.Documents) != 0 {
		t.Fatalf("canceled page = %+v, err=%v", page, err)
	}
}
