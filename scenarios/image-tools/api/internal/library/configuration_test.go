package library

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestImportSavedViewsWithAndWithoutPeople(t *testing.T) {
	f := newGalleryFixture(t)
	r, ctx, owner, lib := f.repo, f.ctx, f.owner, f.library
	doc, err := r.ExportConfiguration(ctx, owner, lib)
	if err != nil {
		t.Fatal(err)
	}
	doc.Albums = []string{"Trip"}
	doc.Tags = []string{"plum"}
	subject := &PortableSubjectReference{Kind: "person", Label: "José"}
	doc.SavedViews = []PortableSavedView{{Label: "On the coast", Query: "beach"}, {Label: "With José", Query: "wave", Subject: subject}}
	for range 2 {
		if _, err = r.ImportConfiguration(ctx, owner, lib, doc, false); err != nil {
			t.Fatalf("import: %v", err)
		}
	}
	roundTrip, err := r.ExportConfiguration(ctx, owner, lib)
	if err != nil {
		t.Fatal(err)
	}
	if len(roundTrip.SavedViews) != 2 || len(roundTrip.Subjects) != 1 || !slices.Equal(roundTrip.Albums, doc.Albums) {
		t.Fatalf("lost view or person: %+v", roundTrip)
	}
	if roundTrip.SavedViews[0].Subject != nil || roundTrip.SavedViews[1].Subject == nil || *roundTrip.SavedViews[1].Subject != *subject {
		t.Fatalf("wrong associations: %+v", roundTrip.SavedViews)
	}
	if _, err = r.ImportConfiguration(ctx, "stranger", lib, doc, false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	doc.Collection.Name = "Should roll back"
	doc.Albums = []string{"Cafe\u0301", "CAFÉ"}
	if _, err = r.ImportConfiguration(ctx, owner, lib, doc, false); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	doc.Albums = nil
	doc.SavedViews[1].Query = strings.Repeat("b", maxSearchQueryRunes+1)
	if _, err = r.ImportConfiguration(ctx, owner, lib, doc, false); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	current, err := r.GetLibrary(ctx, owner, lib)
	if err != nil || current.Name != "Photos" {
		t.Fatalf("partial import: %+v %v", current, err)
	}
}
