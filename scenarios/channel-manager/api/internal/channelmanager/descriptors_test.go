package channelmanager

import (
	"path/filepath"
	"reflect"
	"testing"
)

// [REQ:CHANMGR-P0-003] Shipped declarative descriptors load as one valid,
// structurally varied set rather than accepting ad-hoc platform state.
func TestShippedDescriptorsAreValidAndStructurallyDifferent(t *testing.T) {
	p, w, e := LoadDescriptors(filepath.Join("..", "..", "..", "data"))
	if e != nil {
		t.Fatal(e)
	}
	if len(p) < 2 || len(w) < 2 {
		t.Fatalf("want at least two platform/two warming program descriptors, got %d/%d", len(p), len(w))
	}
	if _, e = New(p, w); e != nil {
		t.Fatal(e)
	}
	for _, platform := range p {
		if len(platform.Formats) == 0 {
			t.Fatalf("platform %q has no format constraints", platform.ID)
		}
		if len(platform.PostTypes) == 0 {
			t.Fatalf("platform %q has no explicit post-type contract", platform.ID)
		}
		if !platform.Provenance.Valid() {
			t.Fatalf("platform %q has no complete source provenance", platform.ID)
		}
	}
	structurallyDifferent := false
	for i := range p {
		for j := i + 1; j < len(p); j++ {
			if !reflect.DeepEqual(p[i].ActionKinds, p[j].ActionKinds) {
				structurallyDifferent = true
				break
			}
		}
		if structurallyDifferent {
			break
		}
	}
	if !structurallyDifferent {
		t.Fatal("descriptors must exercise different shapes")
	}
}

func TestRedditSimpleTextPostIsManualHandoff(t *testing.T) {
	platforms, _, err := LoadDescriptors(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range platforms {
		if platform.ID != "reddit" {
			continue
		}
		if !platform.ManualHandoffOnly {
			t.Fatal("Reddit must remain manual-handoff only")
		}
		for _, postType := range platform.PostTypes {
			if postType.ID == "text_post" && postType.FormatKind == "text" {
				return
			}
		}
		t.Fatal("Reddit descriptor lacks its simple text_post → text contract")
	}
	t.Fatal("Reddit descriptor is missing")
}
