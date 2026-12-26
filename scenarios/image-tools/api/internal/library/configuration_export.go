package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// ExportConfiguration reads every section through one SQLite read transaction
// so concurrent collection edits cannot produce a mixed-version document.
func (r *SQLRepository) ExportConfiguration(ctx context.Context, ownerKey, libraryID string) (PortableConfiguration, error) {
	if ownerKey == "" || libraryID == "" {
		return PortableConfiguration{}, ErrInvalid
	}
	transactor, ok := r.db.(sqlTransactor)
	if !ok {
		return PortableConfiguration{}, errors.New("photo library: database does not support transactions")
	}
	tx, err := transactor.BeginTx(ctx, nil)
	if err != nil {
		return PortableConfiguration{}, fmt.Errorf("photo library: begin configuration export snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	snapshot := NewSQLRepository(tx)
	config, err := buildPortableConfiguration(ctx, snapshot, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	if err := tx.Commit(); err != nil {
		return PortableConfiguration{}, fmt.Errorf("photo library: commit configuration export snapshot: %w", err)
	}
	return config, nil
}

// buildPortableConfiguration reads through the supplied repository. Callers
// that already hold a transaction can reuse it to capture configuration with
// another snapshot in the same SQLite view.
func buildPortableConfiguration(ctx context.Context, snapshot *SQLRepository, ownerKey, libraryID string) (PortableConfiguration, error) {
	collection, err := snapshot.GetLibrary(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	facePolicy, err := snapshot.GetFacePolicy(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	petPolicy, err := snapshot.GetPetDetectionPolicy(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	config := PortableConfiguration{
		Format:        "image-tools-photo-library-configuration",
		SchemaVersion: 1,
		ExportedAt:    time.Now().UTC(),
		Collection: PortableCollectionSettings{
			Name: collection.Name, Timezone: collection.Timezone,
			DefaultMetadataPolicy: collection.DefaultMetadataPolicy,
			FaceDetectionEnabled:  facePolicy.Enabled, PetDetectionEnabled: petPolicy.Enabled,
		},
		Folders: []PortableFolderConfiguration{}, Tags: []string{}, Albums: []string{},
		Subjects: []PortableSubjectReference{}, SavedViews: []PortableSavedView{},
	}
	activeFolders, err := snapshot.ListSourceFolders(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	archivedFolders, err := snapshot.ListRemovedSourceFolders(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	if len(activeFolders)+len(archivedFolders) > 1000 {
		return PortableConfiguration{}, ErrConfigurationExportLimit
	}
	tagLabels := make(map[string]struct{})
	folders := append(activeFolders, archivedFolders...)
	for _, folder := range folders {
		config.Folders = append(config.Folders, PortableFolderConfiguration{Label: folder.Label, Archived: folder.RemovedAt != nil, Settings: folder.Settings})
		for _, tag := range folder.Settings.DefaultTags {
			tagLabels[tag] = struct{}{}
		}
	}
	cursor := ""
	for page := 0; page < 25; page++ {
		tags, next, listErr := snapshot.ListUserTagCatalog(ctx, ownerKey, libraryID, "", 200, cursor)
		if listErr != nil {
			return PortableConfiguration{}, listErr
		}
		for _, tag := range tags {
			if tag.ActiveUserAssignments > 0 || tag.RemovedUserAssignments > 0 {
				tagLabels[tag.Label] = struct{}{}
			}
		}
		if next == "" {
			break
		}
		if page == 24 {
			return PortableConfiguration{}, ErrConfigurationExportLimit
		}
		cursor = next
	}
	searches, err := snapshot.ListSavedSearches(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	albums, err := snapshot.ListAlbums(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	subjects, err := snapshot.ListSubjects(ctx, ownerKey, libraryID)
	if err != nil {
		return PortableConfiguration{}, err
	}
	if len(searches) > 1000 || len(albums) > 1000 || len(subjects) > 1000 {
		return PortableConfiguration{}, ErrConfigurationExportLimit
	}
	subjectByID := make(map[string]Subject, len(subjects))
	for _, subject := range subjects {
		subjectByID[subject.ID] = subject
		config.Subjects = append(config.Subjects, PortableSubjectReference{Kind: subject.Kind, Label: subject.Label})
	}
	for _, search := range searches {
		view := PortableSavedView{Label: search.Label, Query: search.Query, Sort: search.Sort, ReviewFilters: search.ReviewFilters, StructuralFilters: search.StructuralFilters}
		if search.SubjectID != "" {
			subject, found := subjectByID[search.SubjectID]
			if !found {
				return PortableConfiguration{}, ErrConfigurationExportInconsistent
			}
			view.Subject = &PortableSubjectReference{Kind: subject.Kind, Label: subject.Label}
		}
		config.SavedViews = append(config.SavedViews, view)
	}
	for _, album := range albums {
		config.Albums = append(config.Albums, album.Label)
	}
	for label := range tagLabels {
		config.Tags = append(config.Tags, label)
	}
	sort.Strings(config.Tags)
	sort.Slice(config.Folders, func(i, j int) bool { return config.Folders[i].Label < config.Folders[j].Label })
	sort.Strings(config.Albums)
	sort.Slice(config.Subjects, func(i, j int) bool {
		if config.Subjects[i].Kind != config.Subjects[j].Kind {
			return config.Subjects[i].Kind < config.Subjects[j].Kind
		}
		return config.Subjects[i].Label < config.Subjects[j].Label
	})
	sort.Slice(config.SavedViews, func(i, j int) bool { return config.SavedViews[i].Label < config.SavedViews[j].Label })
	encoded, err := json.Marshal(config)
	if err != nil {
		return PortableConfiguration{}, fmt.Errorf("photo library: encode configuration export: %w", err)
	}
	if len(encoded) > 8<<20 {
		return PortableConfiguration{}, ErrConfigurationExportLimit
	}
	return config, nil
}
