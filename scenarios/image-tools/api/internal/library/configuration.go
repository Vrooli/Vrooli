package library

import (
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func normalizePortableConfiguration(config PortableConfiguration) (PortableConfiguration, error) {
	if config.Format != "image-tools-photo-library-configuration" || config.SchemaVersion != 1 {
		return PortableConfiguration{}, ErrInvalid
	}
	config.Collection.Name = norm.NFC.String(strings.TrimSpace(config.Collection.Name))
	config.Collection.Timezone = strings.TrimSpace(config.Collection.Timezone)
	if config.Collection.Name == "" || strings.ContainsRune(config.Collection.Name, 0) || !utf8.ValidString(config.Collection.Name) || utf8.RuneCountInString(config.Collection.Name) > 120 || !validPhotoMetadataPolicy(config.Collection.DefaultMetadataPolicy) {
		return PortableConfiguration{}, ErrInvalid
	}
	if _, err := time.LoadLocation(config.Collection.Timezone); err != nil {
		return PortableConfiguration{}, ErrInvalid
	}
	if len(config.Folders) > 1000 || len(config.Tags) > 5000 || len(config.Albums) > 1000 || len(config.Subjects) > 1000 || len(config.SavedViews) > 1000 {
		return PortableConfiguration{}, ErrInvalid
	}
	folderLabels := make(map[string]struct{}, len(config.Folders))
	for i := range config.Folders {
		folder := &config.Folders[i]
		folder.Label = norm.NFC.String(strings.TrimSpace(folder.Label))
		key := norm.NFC.String(strings.ToLower(folder.Label))
		if folder.Label == "" || strings.ContainsRune(folder.Label, 0) || !utf8.ValidString(folder.Label) || utf8.RuneCountInString(folder.Label) > maxFolderLabel {
			return PortableConfiguration{}, ErrInvalid
		}
		if _, exists := folderLabels[key]; exists {
			return PortableConfiguration{}, ErrInvalid
		}
		folderLabels[key] = struct{}{}
		var valid bool
		folder.Settings, valid = normalizeFolderSettings(folder.Settings)
		if !valid {
			return PortableConfiguration{}, ErrInvalid
		}
	}
	tagLabels := make(map[string]struct{}, len(config.Tags))
	for i, label := range config.Tags {
		label = norm.NFC.String(strings.TrimSpace(label))
		if label == "" || strings.ContainsRune(label, 0) || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
			return PortableConfiguration{}, ErrInvalid
		}
		key := norm.NFC.String(strings.ToLower(label))
		if _, exists := tagLabels[key]; exists {
			return PortableConfiguration{}, ErrInvalid
		}
		tagLabels[key] = struct{}{}
		config.Tags[i] = label
	}
	albumLabels := make(map[string]struct{}, len(config.Albums))
	for i, label := range config.Albums {
		label = norm.NFC.String(strings.TrimSpace(label))
		if label == "" || strings.ContainsRune(label, 0) || !utf8.ValidString(label) || utf8.RuneCountInString(label) > 64 {
			return PortableConfiguration{}, ErrInvalid
		}
		key := norm.NFC.String(strings.ToLower(label))
		if _, exists := albumLabels[key]; exists {
			return PortableConfiguration{}, ErrInvalid
		}
		albumLabels[key] = struct{}{}
		config.Albums[i] = label
	}
	viewLabels := make(map[string]struct{}, len(config.SavedViews))
	subjectLabels := make(map[string]struct{}, len(config.Subjects))
	normalizeSubject := func(subject *PortableSubjectReference) error {
		subject.Kind = strings.TrimSpace(subject.Kind)
		subject.Label = norm.NFC.String(strings.TrimSpace(subject.Label))
		if (subject.Kind != "person" && subject.Kind != "pet") || subject.Label == "" || strings.ContainsRune(subject.Label, 0) || !utf8.ValidString(subject.Label) || utf8.RuneCountInString(subject.Label) > 64 {
			return ErrInvalid
		}
		key := subject.Kind + "\x00" + norm.NFC.String(strings.ToLower(subject.Label))
		if _, exists := subjectLabels[key]; exists {
			return ErrInvalid
		}
		subjectLabels[key] = struct{}{}
		return nil
	}
	for i := range config.Subjects {
		if err := normalizeSubject(&config.Subjects[i]); err != nil {
			return PortableConfiguration{}, err
		}
	}
	for i := range config.SavedViews {
		view := &config.SavedViews[i]
		view.Label = norm.NFC.String(strings.TrimSpace(view.Label))
		view.Query = norm.NFC.String(strings.TrimSpace(view.Query))
		if view.Label == "" || strings.ContainsRune(view.Label, 0) || !utf8.ValidString(view.Label) || !utf8.ValidString(view.Query) || strings.ContainsRune(view.Query, 0) || utf8.RuneCountInString(view.Label) > 64 || utf8.RuneCountInString(view.Query) > maxSearchQueryRunes {
			return PortableConfiguration{}, ErrInvalid
		}
		key := norm.NFC.String(strings.ToLower(view.Label))
		if _, exists := viewLabels[key]; exists {
			return PortableConfiguration{}, ErrInvalid
		}
		viewLabels[key] = struct{}{}
		var err error
		view.Sort, err = normalizeAssetSort(view.Sort)
		if err != nil || validateAssetReviewFilter(view.ReviewFilters) != nil {
			return PortableConfiguration{}, ErrInvalid
		}
		view.StructuralFilters, err = normalizeStructuralAssetFilter(view.StructuralFilters)
		if err != nil {
			return PortableConfiguration{}, ErrInvalid
		}
		if view.Subject != nil {
			subject := *view.Subject
			subject.Kind = strings.TrimSpace(subject.Kind)
			subject.Label = norm.NFC.String(strings.TrimSpace(subject.Label))
			subjectKey := subject.Kind + "\x00" + norm.NFC.String(strings.ToLower(subject.Label))
			if _, exists := subjectLabels[subjectKey]; !exists {
				if err := normalizeSubject(&subject); err != nil {
					return PortableConfiguration{}, err
				}
				config.Subjects = append(config.Subjects, subject)
			}
			view.Subject = &subject
		}
	}
	if len(config.Subjects) > 1000 {
		return PortableConfiguration{}, ErrInvalid
	}
	return config, nil
}
