package library

import (
	"errors"
	"slices"
	"testing"
)

func TestConfigurationExportRetainsUnassignedTagsAndCanonicalDefaults(t *testing.T) {
	f := newGalleryFixture(t)
	ctx, r, lib, owner := f.ctx, f.repo, f.library, f.owner
	doc, err := r.ExportConfiguration(ctx, owner, lib)
	if err != nil {
		t.Fatal(err)
	}
	doc.Tags = []string{"Coast", "Unassigned"}
	doc.Folders[0].Settings.DefaultTags = []string{"coast", "Summer"}
	if _, err = r.ImportConfiguration(ctx, owner, lib, doc, false); err != nil {
		t.Fatal(err)
	}
	restored, err := r.ExportConfiguration(ctx, owner, lib)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(restored.Tags, []string{"Coast", "Summer", "Unassigned"}) {
		t.Fatal(restored.Tags)
	}
	if _, err = normalizePortableConfiguration(restored); err != nil {
		t.Fatalf("unreadable exported settings: %v", err)
	}
	if _, err = r.ExportConfiguration(ctx, "other", lib); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestConfigurationExportExcludesModelOnlyTags(t *testing.T) {
	f := newGalleryFixture(t)
	asset := f.upload("one.png", solid(t, 7), 201, nil)
	if _, err := f.db.Exec(`INSERT INTO photo_tag(id,library_id,label,normalized_label,created_at)
 VALUES ('model-tag',?,'Inferred','inferred',?)`, f.library, folderTimestamp(asset.ImportedAt)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO photo_asset_tag(library_id,asset_id,tag_id,assignment_source,review_state,created_at)
 VALUES (?,?,'model-tag','model','suggested',?)`, f.library, asset.ID, folderTimestamp(asset.ImportedAt)); err != nil {
		t.Fatal(err)
	}
	doc, err := f.repo.ExportConfiguration(f.ctx, f.owner, f.library)
	if err != nil || len(doc.Tags) != 0 || doc.Tags == nil {
		t.Fatal(doc.Tags, err)
	}
}
