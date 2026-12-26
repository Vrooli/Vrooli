package library

import (
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const configurationFormat = "image-tools-photo-library-configuration"

func validCollection(c PortableCollectionSettings) bool {
	if !validTransferLabel(c.Name, 120) || !validPhotoMetadataPolicy(c.DefaultMetadataPolicy) {
		return false
	}
	_, err := time.LoadLocation(c.Timezone)
	return err == nil
}

// Distinct labels are checked in the same Unicode form as the lookup keys.
// A pet and a person can share a name. Two people with that name cannot.
type configNames map[string]bool

func (names configNames) add(label *string, kind string, limit int) bool {
	*label = norm.NFC.String(strings.TrimSpace(*label))
	key := kind + "\x00" + transferLabelKey(*label)
	if names[key] || !validTransferLabel(*label, limit) {
		return false
	}
	names[key] = true
	return true
}

func normalizeLabels(labels []string, max int) bool {
	if len(labels) > max {
		return false
	}
	seen := configNames{}
	for i := range labels {
		if !seen.add(&labels[i], "", 64) {
			return false
		}
	}
	return true
}

func normalizeFolders(folders []PortableFolderConfiguration) bool {
	if len(folders) > 1000 {
		return false
	}
	seen := configNames{}
	for i := range folders {
		folder := &folders[i]
		if !seen.add(&folder.Label, "", maxFolderLabel) {
			return false
		}
		var ok bool
		folder.Settings, ok = normalizeFolderSettings(folder.Settings)
		if !ok {
			return false
		}
	}
	return true
}

func normalizeSavedView(view *PortableSavedView) error {
	name, err := parseCatalogLabel(view.Label)
	if err != nil {
		return err
	}
	view.Label = name.text
	view.Query = norm.NFC.String(strings.TrimSpace(view.Query))
	if !utf8.ValidString(view.Query) || strings.ContainsRune(view.Query, 0) || utf8.RuneCountInString(view.Query) > maxSearchQueryRunes {
		return ErrInvalid
	}
	view.Sort, err = normalizeAssetSort(view.Sort)
	if err != nil || validateAssetReviewFilter(view.ReviewFilters) != nil {
		return ErrInvalid
	}
	view.StructuralFilters, err = normalizeStructuralAssetFilter(view.StructuralFilters)
	return err
}

func (names configNames) subject(s *PortableSubjectReference) bool {
	s.Kind = strings.TrimSpace(s.Kind)
	return (s.Kind == "person" || s.Kind == "pet") && names.add(&s.Label, s.Kind, 64)
}

func normalizeViews(c *PortableConfiguration) bool {
	if len(c.Subjects) > 1000 || len(c.SavedViews) > 1000 {
		return false
	}
	people, views := configNames{}, configNames{}
	for i := range c.Subjects {
		if !people.subject(&c.Subjects[i]) {
			return false
		}
	}
	for i := range c.SavedViews {
		v := &c.SavedViews[i]
		if normalizeSavedView(v) != nil || !views.add(&v.Label, "", 64) {
			return false
		}
		if v.Subject != nil && !resolveViewSubject(c, v, people) {
			return false
		}
	}
	return true
}

func resolveViewSubject(c *PortableConfiguration, v *PortableSavedView, people configNames) bool {
	subject := *v.Subject
	subject.Kind = strings.TrimSpace(subject.Kind)
	subject.Label = norm.NFC.String(strings.TrimSpace(subject.Label))
	if !people[subject.Kind+"\x00"+transferLabelKey(subject.Label)] {
		if len(c.Subjects) >= 1000 || !people.subject(&subject) {
			return false
		}
		c.Subjects = append(c.Subjects, subject)
	}
	v.Subject = &subject
	return true
}

func normalizePortableConfiguration(c PortableConfiguration) (PortableConfiguration, error) {
	c.Collection.Name = norm.NFC.String(strings.TrimSpace(c.Collection.Name))
	c.Collection.Timezone = strings.TrimSpace(c.Collection.Timezone)
	if c.Format != configurationFormat || c.SchemaVersion != 1 || !validCollection(c.Collection) ||
		!normalizeFolders(c.Folders) || !normalizeLabels(c.Tags, 5000) || !normalizeLabels(c.Albums, 1000) || !normalizeViews(&c) {
		return PortableConfiguration{}, ErrInvalid
	}
	return c, nil
}
