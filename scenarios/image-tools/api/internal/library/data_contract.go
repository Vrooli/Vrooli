package library

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"image-tools/internal/photocategories"
)

// The catalog line is the unit of preview, application and replay. Each
// supported kind has one strict payload shape. The optional evidence origin
// travels with the line, outside the content identity of the observation.
type portableRecord struct {
	PhotoDataImportRecordInput
	value      recordPayload
	origin     string
	sequence   int
	failure    string
	checkpoint string
	evidence   string
}

type recordPayload interface{ valid() bool }

type recordShape struct {
	newValue func() recordPayload
	fields   map[string]bool
	evidence bool
}

var recordShapes = map[string]recordShape{
	"album":                shape[albumLine](false),
	"subject":              shape[subjectLine](false),
	"tag":                  shape[tagLine](true),
	"review":               shape[reviewLine](false),
	"category_override":    shape[overrideLine](false),
	"location":             shape[locationLine](false),
	"asset_state_evidence": shape[stateLine](true),
	"category_suggestion":  shape[categoryLine](true, "artifact_identity_status", "artifact_id", "artifact_revision", "artifact_digest_kind", "artifact_digest"),
	"face_region":          shape[faceLine](true),
	"pet_region":           shape[petLine](true),
}

// Obtain the field names from the wire type once. A missing false, zero or
// empty string must not silently become an instruction to clear a value.
func shape[T any, P interface {
	*T
	recordPayload
}](evidence bool, optional ...string) recordShape {
	raw, err := json.Marshal(new(T))
	if err != nil {
		panic(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		panic(err)
	}
	s := recordShape{func() recordPayload { return P(new(T)) }, make(map[string]bool, len(fields)), evidence}
	for key := range fields {
		s.fields[key] = true
	}
	for _, key := range optional {
		s.fields[key] = false
	}
	return s
}

func parseRecord(input PhotoDataImportRecordInput) portableRecord {
	p := portableRecord{PhotoDataImportRecordInput: input, checkpoint: digestOf(input.Payload)}
	shape, supported := recordShapes[p.Kind]
	if !supported {
		return p
	}
	p.value = shape.newValue()
	var fields map[string]json.RawMessage
	if !utf8.Valid(input.Payload) || json.Unmarshal(input.Payload, &fields) != nil || fields == nil {
		p.failure = "payload_invalid"
		return p
	}
	if shape.evidence && !p.extractOrigin(fields) {
		p.failure = "payload_invalid"
		return p
	}
	if !shape.matches(p.Kind, fields) || json.Unmarshal(input.Payload, p.value) != nil {
		p.failure = "payload_invalid"
		return p
	}
	p.failure = validateRecord(p.value)
	if shape.evidence && p.failure == "" {
		p.identifyEvidence(fields)
	}
	return p
}

func (s recordShape) matches(kind string, fields map[string]json.RawMessage) bool {
	for key, required := range s.fields {
		if required && fields[key] == nil {
			return false
		}
	}
	for key, value := range fields {
		if _, ok := s.fields[key]; !ok {
			return false
		}
		if string(value) == "null" && !(kind == "tag" && key == "removed_at" || kind == "pet_region" && key == "confidence") {
			return false
		}
	}
	return true
}

func (p *portableRecord) extractOrigin(fields map[string]json.RawMessage) bool {
	const fingerprint = "source_evidence_package_fingerprint"
	const sequence = "source_evidence_record_sequence"
	if fields[fingerprint] == nil && fields[sequence] == nil {
		return true
	}
	if json.Unmarshal(fields[fingerprint], &p.origin) != nil || json.Unmarshal(fields[sequence], &p.sequence) != nil {
		return false
	}
	delete(fields, fingerprint)
	delete(fields, sequence)
	return validDataImportFingerprint(p.origin) && p.sequence >= 1 && p.sequence <= maxPhotoDataImportRecordCount
}

// Preserve the v2 digest order. State checkpoints used sorted fields, while
// the stored observation used wire order and the portable spelling of trash.
func (p *portableRecord) identifyEvidence(fields map[string]json.RawMessage) {
	if state, ok := p.value.(*stateLine); ok {
		raw, _ := json.Marshal(fields)
		p.checkpoint = digestOf(raw)
		if state.LifecycleState == "trashed" {
			state.LifecycleState = "trash"
		}
	}
	// All fields are finite primitives or JSON read by the decoder above.
	raw, _ := json.Marshal(p.value)
	p.evidence = digestOf(raw)
	if p.Kind != "asset_state_evidence" {
		p.checkpoint = p.evidence
	}
}

type labelLine struct {
	Label           string `json:"label"`
	NormalizedLabel string `json:"normalized_label"`
}
type albumLine struct {
	labelLine
	AddedAt string `json:"added_at"`
}
type subjectLine struct {
	Kind string `json:"kind"`
	labelLine
	AssignedAt string `json:"assigned_at"`
}
type reviewLine struct {
	PhotoDataImportReviewValue
	UpdatedAt string `json:"updated_at"`
}
type overrideLine struct {
	PhotoDataImportOverrideValue
	UpdatedAt string `json:"updated_at"`
}
type locationLine struct {
	FolderLabel      string `json:"folder_label"`
	FolderArchived   bool   `json:"folder_archived"`
	RelativePath     string `json:"relative_path"`
	SourceModifiedAt string `json:"source_modified_at"`
	ImportedAt       string `json:"imported_at"`
}
type tagLine struct {
	labelLine
	AssignmentSource string  `json:"assignment_source"`
	Confidence       float64 `json:"confidence"`
	ModelID          string  `json:"model_id"`
	ReviewState      string  `json:"review_state"`
	CreatedAt        string  `json:"created_at"`
	RemovedAt        *string `json:"removed_at"`
}
type categoryLine struct {
	Category               string   `json:"category"`
	EvidenceLabels         []string `json:"evidence_labels"`
	Confidence             float64  `json:"confidence"`
	ModelID                string   `json:"model_id"`
	ModelVersion           string   `json:"model_version"`
	ArtifactIdentityStatus string   `json:"artifact_identity_status"`
	ArtifactID             string   `json:"artifact_id"`
	ArtifactRevision       string   `json:"artifact_revision"`
	ArtifactDigestKind     string   `json:"artifact_digest_kind"`
	ArtifactDigest         string   `json:"artifact_digest"`
	ReviewState            string   `json:"review_state"`
	CreatedAt              string   `json:"created_at"`
}
type stateLine struct {
	MediaKind      string          `json:"media_kind"`
	MediaType      string          `json:"media_type"`
	Format         string          `json:"format"`
	Width          int             `json:"width"`
	Height         int             `json:"height"`
	Orientation    int             `json:"orientation"`
	Metadata       json.RawMessage `json:"metadata"`
	CaptureTimeUTC string          `json:"capture_time_utc"`
	ImportedAt     string          `json:"imported_at"`
	LifecycleState string          `json:"lifecycle_state"`
}
type regionBox struct {
	Index  int     `json:"index"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}
type regionAssignment struct {
	CreatedAt              string `json:"created_at"`
	SubjectKind            string `json:"subject_kind"`
	SubjectLabel           string `json:"subject_label"`
	SubjectNormalizedLabel string `json:"subject_normalized_label"`
}
type faceLine struct {
	regionBox
	Confidence       float64 `json:"confidence"`
	DetectorID       string  `json:"detector_id"`
	DetectorRevision string  `json:"detector_revision"`
	regionAssignment
}
type petLine struct {
	regionBox
	Label        string   `json:"label"`
	Confidence   *float64 `json:"confidence"`
	ModelID      string   `json:"model_id"`
	ModelVersion string   `json:"model_version"`
	regionAssignment
}

func validateRecord(value recordPayload) string {
	if override, ok := value.(*overrideLine); ok {
		if _, _, err := normalizeCategoryOverride(override.Categories); err != nil {
			return "unsupported_category"
		}
	}
	if category, ok := value.(*categoryLine); ok && category.Category != "" && !photocategories.IsKnown(category.Category) {
		return "unsupported_category"
	}
	if !value.valid() {
		return "payload_invalid"
	}
	return ""
}

func (v *locationLine) valid() bool {
	path, err := NormalizeRelativePath(v.RelativePath)
	return err == nil && path == v.RelativePath && validTransferLabel(v.FolderLabel, 200) && validPhotoDataImportTimestamp(v.SourceModifiedAt) && validPhotoDataImportTimestamp(v.ImportedAt)
}

func (v *subjectLine) valid() bool {
	return v.labelLine.valid() && (v.Kind == "person" || v.Kind == "pet") && v.AssignedAt != "" && validPhotoDataImportTimestamp(v.AssignedAt)
}

func (v *albumLine) valid() bool {
	return v.labelLine.valid() && validPhotoDataImportTimestamp(v.AddedAt)
}

func (v *reviewLine) valid() bool {
	return validTransferReview(v.PhotoDataImportReviewValue) && validPhotoDataImportTimestamp(v.UpdatedAt)
}

func (v *overrideLine) valid() bool {
	return v.OverrideSet && validPhotoDataImportTimestamp(v.UpdatedAt)
}

func validTransferReview(v PhotoDataImportReviewValue) bool {
	return validateAssetReview(AssetReview{Rating: v.Rating, Favorite: v.Favorite, ReviewState: v.ReviewState, Note: v.Note}) == nil
}
func validTransferLabel(label string, limit int) bool {
	return label != "" && strings.TrimSpace(label) == label && !strings.ContainsRune(label, 0) && utf8.ValidString(label) && utf8.RuneCountInString(label) <= limit
}
func transferLabelKey(s string) string {
	return norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(s))))
}
func (v labelLine) valid() bool {
	return validTransferLabel(v.Label, 64) && transferLabelKey(v.Label) == v.NormalizedLabel
}
func validTransferSuggestion(state string) bool {
	return state == "suggested" || state == "accepted" || state == "rejected"
}
func (v *tagLine) valid() bool {
	return v.labelLine.valid() && (v.AssignmentSource == "user" || v.AssignmentSource == "model") &&
		validTransferSuggestion(v.ReviewState) && validScore(v.Confidence) && len(v.ModelID) <= 120 &&
		v.CreatedAt != "" && validPhotoDataImportTimestamp(v.CreatedAt) && (v.RemovedAt == nil || validPhotoDataImportTimestamp(*v.RemovedAt))
}
func (v *tagLine) userTag() bool {
	return v.AssignmentSource == "user" && v.Confidence == 1 && v.ModelID == "" && v.ReviewState == "accepted" && v.RemovedAt == nil
}
func (v *categoryLine) valid() bool {
	if v.Category == "" || len(v.EvidenceLabels) > maxCategoryEvidenceLabels || !validScore(v.Confidence) || strings.TrimSpace(v.ModelID) == "" || len(v.ModelID) > 120 || len(v.ModelVersion) > 1024 {
		return false
	}
	for _, label := range v.EvidenceLabels {
		if !validTransferLabel(label, 200) {
			return false
		}
	}
	return validTransferSuggestion(v.ReviewState) && validPhotoDataImportTimestamp(v.CreatedAt) && v.validArtifact()
}
func (v *categoryLine) validArtifact() bool {
	verified := v.ArtifactIdentityStatus == "verified"
	if !verified && v.ArtifactIdentityStatus != "" && v.ArtifactIdentityStatus != "unavailable" {
		return false
	}
	for _, id := range []string{v.ArtifactID, v.ArtifactRevision, v.ArtifactDigestKind, v.ArtifactDigest} {
		if len(id) > 512 || (verified && strings.TrimSpace(id) == "") || (!verified && id != "") {
			return false
		}
	}
	return true
}
func (v *stateLine) validMedia() bool {
	return strings.TrimSpace(v.MediaKind) != "" && len(v.MediaKind) <= 64 && len(v.MediaType) <= 128 &&
		v.Format != "" && len(v.Format) <= 16
}
func (v *stateLine) validDimensions() bool {
	return v.Width >= 0 && v.Height >= 0 && v.Width <= 100000 && v.Height <= 100000 &&
		v.Orientation >= 0 && v.Orientation <= 8
}
func (v *stateLine) valid() bool {
	return v.validMedia() && v.validDimensions() && validPhotoDataImportObject(v.Metadata) &&
		validPhotoDataImportTimestamp(v.CaptureTimeUTC) && v.ImportedAt != "" && validPhotoDataImportTimestamp(v.ImportedAt) &&
		(v.LifecycleState == "active" || v.LifecycleState == "trash" || v.LifecycleState == "trashed")
}
func (v regionBox) validBox() bool {
	return v.Index >= 0 && validSpan(v.X, v.Width) && validSpan(v.Y, v.Height)
}
func (v regionAssignment) validAssignment() bool {
	if !validPhotoDataImportTimestamp(v.CreatedAt) {
		return false
	}
	if v.SubjectKind == "" {
		return v.SubjectLabel == "" && v.SubjectNormalizedLabel == ""
	}
	return (v.SubjectKind == "person" || v.SubjectKind == "pet") && (labelLine{v.SubjectLabel, v.SubjectNormalizedLabel}).valid()
}
func (v *faceLine) valid() bool {
	return v.validBox() && v.validAssignment() && validScore(v.Confidence) && len(v.DetectorID) <= 256 && len(v.DetectorRevision) <= 256
}
func (v *petLine) valid() bool {
	return v.validBox() && v.validAssignment() && (v.Confidence == nil || validScore(*v.Confidence)) && len(v.Label) <= 256 && len(v.ModelID) <= 256 && len(v.ModelVersion) <= 1024
}
