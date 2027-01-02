package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"time"
)

// A standalone configuration and the configuration in a photo export must
// each describe the same SQLite snapshot as the rest of their contents.
func (r *SQLRepository) ExportConfiguration(ctx context.Context, owner, lib string) (PortableConfiguration, error) {
	return withLibraryTx(ctx, r, owner, lib, func(tx *sql.Tx) (PortableConfiguration, error) {
		return buildPortableConfiguration(ctx, NewSQLRepository(tx), owner, lib)
	})
}

func buildPortableConfiguration(ctx context.Context, r *SQLRepository, owner, lib string) (PortableConfiguration, error) {
	config := PortableConfiguration{Format: configurationFormat, SchemaVersion: 1, ExportedAt: time.Now().UTC(),
		Folders: []PortableFolderConfiguration{}, Subjects: []PortableSubjectReference{}, SavedViews: []PortableSavedView{}}
	collection, err := r.GetLibrary(ctx, owner, lib)
	if err != nil {
		return PortableConfiguration{}, err
	}
	config.Collection = PortableCollectionSettings{Name: collection.Name, Timezone: collection.Timezone, DefaultMetadataPolicy: collection.DefaultMetadataPolicy}
	err = r.db.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM photo_library_face_policy WHERE library_id=? AND enabled=1),
 EXISTS(SELECT 1 FROM photo_library_pet_policy WHERE library_id=? AND enabled=1)`, lib, lib).
		Scan(&config.Collection.FaceDetectionEnabled, &config.Collection.PetDetectionEnabled)
	if err != nil {
		return PortableConfiguration{}, err
	}
	if err = config.readFolders(ctx, r.db, lib); err != nil {
		return PortableConfiguration{}, err
	}
	if err = config.readViews(ctx, r, owner, lib); err != nil {
		return PortableConfiguration{}, err
	}
	config, err = normalizePortableConfiguration(config)
	if err != nil {
		return PortableConfiguration{}, ErrConfigurationExportInconsistent
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return PortableConfiguration{}, err
	}
	if len(encoded) > 8<<20 {
		return PortableConfiguration{}, ErrConfigurationExportLimit
	}
	return config, nil
}

func scanConfigurationLabel(row rowScanner) (label string, err error) {
	err = row.Scan(&label)
	return
}

// A catalog tag can be an unassigned label from an imported configuration.
// Exclude tags used solely for model suggestions. Prefer the catalog spelling
// over a folder default with the same normalized name.
func (c *PortableConfiguration) readFolders(ctx context.Context, db SQLReader, lib string) error {
	folders, err := libraryRows(ctx, db, scanSourceFolder, `SELECT `+folderColumns+` FROM photo_source_folder WHERE library_id=? ORDER BY label LIMIT 1001`, lib)
	if err != nil {
		return err
	}
	labels, err := libraryRows(ctx, db, scanConfigurationLabel, `SELECT t.label FROM photo_tag t
 LEFT JOIN photo_asset_tag a ON a.library_id=t.library_id AND a.tag_id=t.id
 WHERE t.library_id=? GROUP BY t.id HAVING COUNT(a.asset_id)=0 OR COUNT(*) FILTER(WHERE a.assignment_source='user')>0
 LIMIT 5001`, lib)
	if err != nil {
		return err
	}
	tags := make(map[string]string, len(labels))
	for _, f := range folders {
		c.Folders = append(c.Folders, PortableFolderConfiguration{Label: f.Label, Archived: f.RemovedAt != nil, Settings: f.Settings})
		for _, label := range f.Settings.DefaultTags {
			tags[transferLabelKey(label)] = label
		}
	}
	for _, label := range labels {
		tags[transferLabelKey(label)] = label
	}
	if len(folders) > 1000 || len(tags) > 5000 {
		return ErrConfigurationExportLimit
	}
	c.Tags = slices.Sorted(maps.Values(tags))
	if c.Tags == nil {
		c.Tags = []string{}
	}
	return nil
}

// Export names and saved associations directly. Gallery tile counts, cover
// images and portrait crops are unrelated to a portable collection.
func (c *PortableConfiguration) readViews(ctx context.Context, r *SQLRepository, owner, lib string) error {
	albums, err := libraryRows(ctx, r.db, scanConfigurationLabel, `SELECT label FROM photo_album WHERE library_id=? ORDER BY label LIMIT 1001`, lib)
	if err != nil {
		return err
	}
	c.Albums = albums
	byID := map[string]PortableSubjectReference{}
	scan := func(row rowScanner) (ref PortableSubjectReference, err error) {
		var id string
		err = row.Scan(&id, &ref.Kind, &ref.Label)
		byID[id] = ref
		return
	}
	c.Subjects, err = libraryRows(ctx, r.db, scan, `SELECT id,kind,label FROM photo_subject WHERE library_id=? ORDER BY kind,label LIMIT 1001`, lib)
	if err != nil {
		return err
	}
	views, err := r.ListSavedSearches(ctx, owner, lib)
	if err != nil {
		return err
	}
	if len(albums) > 1000 || len(c.Subjects) > 1000 || len(views) > 1000 {
		return ErrConfigurationExportLimit
	}
	for _, v := range views {
		view := PortableSavedView{Label: v.Label, Query: v.Query, Sort: v.Sort, ReviewFilters: v.ReviewFilters, StructuralFilters: v.StructuralFilters}
		if v.SubjectID != "" {
			ref, ok := byID[v.SubjectID]
			if !ok {
				return ErrConfigurationExportInconsistent
			}
			view.Subject = &ref
		}
		c.SavedViews = append(c.SavedViews, view)
	}
	return nil
}
