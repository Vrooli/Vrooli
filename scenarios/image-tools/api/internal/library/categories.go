package library

import (
	"strings"

	"image-tools/internal/photocategories"
)

// CategoriesFromLabels maps model tags to the controlled photo-library taxonomy.
func CategoriesFromLabels(labels []string) []string {
	return photocategories.FromLabels(labels)
}

// A verified artifact needs all four identity fields. An unavailable one
// must carry none of them. ResultRef is used only to read the verified job.
func (p CategoryJobProvenance) validProvenance() bool {
	verified := p.ArtifactIdentityStatus == "verified"
	if len(p.ModelVersion) > 1024 || (!verified && p.ArtifactIdentityStatus != "unavailable") {
		return false
	}
	for _, field := range []struct {
		value string
		limit int
	}{
		{p.ArtifactID, 512}, {p.ArtifactRevision, 512}, {p.ArtifactDigestKind, 128}, {p.ArtifactDigest, 256},
	} {
		if len(field.value) > field.limit || verified && strings.TrimSpace(field.value) == "" || !verified && field.value != "" {
			return false
		}
	}
	return true
}

const maxCategoryEvidenceLabels = 100

func validCategoryEvidence(evidence map[string][]string) bool {
	if len(evidence) == 0 || len(evidence) > photocategories.Count() {
		return false
	}
	for category, labels := range evidence {
		if !photocategories.IsKnown(category) || len(labels) == 0 || len(labels) > maxCategoryEvidenceLabels {
			return false
		}
		for _, label := range labels {
			if len(label) > 200 || !validTransferLabel(label, 200) {
				return false
			}
		}
	}
	return true
}
