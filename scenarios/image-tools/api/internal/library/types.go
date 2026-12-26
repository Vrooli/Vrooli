package library

import (
	"context"
	"encoding/json"
	"time"
)

const timestampFormat = "2006-01-02T15:04:05.000000000Z07:00"
const maxSearchQueryRunes = 120

type Library struct {
	ID                    string    `json:"id"`
	Name                  string    `json:"name"`
	Timezone              string    `json:"timezone"`
	DefaultMetadataPolicy string    `json:"default_metadata_policy"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// AuditEvent records an owner-initiated policy or manual identity
// curation action. It intentionally contains only opaque IDs and action state.
type AuditEvent struct {
	ID         string    `json:"id"`
	LibraryID  string    `json:"library_id"`
	EventType  string    `json:"event_type"`
	TargetID   string    `json:"target_id,omitempty"`
	RelatedID  string    `json:"related_id,omitempty"`
	Quantity   int       `json:"quantity,omitempty"`
	Outcome    string    `json:"outcome,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

// FolderSettings describe browser-side selection behavior. They never contain
// an absolute host path or a server-side watch grant.
type FolderSettings struct {
	Recursive                 bool     `json:"recursive"`
	MaxDepth                  int      `json:"max_depth"`
	PreserveHierarchy         bool     `json:"preserve_hierarchy"`
	SuggestCategoriesOnImport bool     `json:"suggest_categories_on_import"`
	IncludePatterns           []string `json:"include_patterns,omitempty"`
	ExcludePatterns           []string `json:"exclude_patterns,omitempty"`
	AcceptedFormats           []string `json:"accepted_formats,omitempty"`
	DefaultTags               []string `json:"default_tags,omitempty"`
	DuplicateHandling         string   `json:"duplicate_handling"`
	// MetadataPolicy is none, basic (EXIF camera details), or descriptive
	// (basic plus allowlisted IPTC/XMP text). Empty remains equivalent to none
	// for older folder and import-run settings snapshots.
	MetadataPolicy string `json:"metadata_policy,omitempty"`
}

type SourceFolder struct {
	ID        string         `json:"id"`
	LibraryID string         `json:"library_id"`
	Label     string         `json:"label"`
	Settings  FolderSettings `json:"settings"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	RemovedAt *time.Time     `json:"removed_at,omitempty"`
}

// SavedSearch is a named collection view. It stores only a bounded query and
// order; assets and their source bytes remain in the shared catalog.
type SavedSearch struct {
	ID                string                `json:"id"`
	LibraryID         string                `json:"library_id"`
	Label             string                `json:"label"`
	Query             string                `json:"query"`
	Sort              string                `json:"sort"`
	SubjectID         string                `json:"subject_id,omitempty"`
	ReviewFilters     AssetReviewFilter     `json:"review_filters"`
	StructuralFilters StructuralAssetFilter `json:"structural_filters"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

// Album is a static, collection-scoped grouping of existing photo assets.
type Album struct {
	CoverAssetID string    `json:"cover_asset_id,omitempty"`
	ID           string    `json:"id"`
	LibraryID    string    `json:"library_id"`
	Label        string    `json:"label"`
	AssetCount   int       `json:"asset_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Asset struct {
	Preview         string    `json:"preview,omitempty"`
	Cover           bool      `json:"cover"`
	ResultRef       string    `json:"result_ref,omitempty"`
	Private         bool      `json:"private"`
	LifecycleState  string    `json:"lifecycle_state"`
	TrashedAt       string    `json:"trashed_at,omitempty"`
	ReplacesAssetID string    `json:"replaces_asset_id,omitempty"`
	Favorite        bool      `json:"favorite"`
	Origin          string    `json:"origin"`
	Words           string    `json:"words,omitempty"`
	Things          []string  `json:"things,omitempty"`
	VisualHash      string    `json:"visual_hash,omitempty"`
	Sharpness       *float64  `json:"sharpness,omitempty"`
	ID              string    `json:"id"`
	LibraryID       string    `json:"library_id"`
	SHA256          string    `json:"sha256"`
	MediaKind       string    `json:"media_kind"`
	MediaType       string    `json:"media_type"`
	Format          string    `json:"format"`
	Width           int       `json:"width"` // EXIF-oriented display dimensions.
	Height          int       `json:"height"`
	Orientation     int       `json:"orientation"`
	SizeBytes       int64     `json:"size_bytes"`
	BlobRef         string    `json:"blob_ref"`
	RelativePath    string    `json:"relative_path"`
	LocationCount   int       `json:"location_count"`
	MetadataJSON    string    `json:"metadata_json,omitempty"`
	CaptureTimeUTC  string    `json:"capture_time_utc,omitempty"`
	ImportedAt      time.Time `json:"imported_at"`
}

// AssetReview stores user-authored organization fields independently from
// model-derived tags and categories.
type AssetReview struct {
	LibraryID   string     `json:"library_id"`
	AssetID     string     `json:"asset_id"`
	Rating      int        `json:"rating"`
	Favorite    bool       `json:"favorite"`
	ReviewState string     `json:"review_state"`
	Note        string     `json:"note"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

type AssetReviewFilter struct {
	Favorite    *bool  `json:"favorite,omitempty"`
	ReviewState string `json:"review_state,omitempty"`
	MinRating   int    `json:"min_rating,omitempty"`
}

// StructuralAssetFilter restricts gallery results using facts already stored
// with each asset. OrientationState is "known", "unknown", or empty.
type StructuralAssetFilter struct {
	AlbumID          string `json:"album_id,omitempty"`
	SubjectID        string `json:"subject_id,omitempty"`
	MediaKind        string `json:"media_kind,omitempty"`
	Year             int    `json:"year,omitempty"`
	Month            int    `json:"month,omitempty"`
	MinWidth         int    `json:"min_width,omitempty"`
	MaxWidth         int    `json:"max_width,omitempty"`
	MinHeight        int    `json:"min_height,omitempty"`
	MaxHeight        int    `json:"max_height,omitempty"`
	Format           string `json:"format,omitempty"`
	MediaType        string `json:"media_type,omitempty"`
	OrientationState string `json:"orientation_state,omitempty"`
}

type Tag struct {
	ID               string     `json:"id"`
	LibraryID        string     `json:"library_id"`
	Label            string     `json:"label"`
	AssignmentSource string     `json:"assignment_source"`
	ReviewState      string     `json:"review_state"`
	Confidence       float64    `json:"confidence"`
	CreatedAt        time.Time  `json:"created_at"`
	RemovedAt        *time.Time `json:"removed_at,omitempty"`
}

// UserTagSummary provides collection-level, owner-visible counts for both
// active and recoverable user assignments plus model suggestion review state.
type UserTagSummary struct {
	ID                        string    `json:"id"`
	LibraryID                 string    `json:"library_id"`
	Label                     string    `json:"label"`
	CreatedAt                 time.Time `json:"created_at"`
	ActiveUserAssignments     int       `json:"active_user_assignments"`
	RemovedUserAssignments    int       `json:"removed_user_assignments"`
	SuggestedModelAssignments int       `json:"suggested_model_assignments"`
	AcceptedModelAssignments  int       `json:"accepted_model_assignments"`
	RejectedModelAssignments  int       `json:"rejected_model_assignments"`
}

// CategorySuggestion is a model-derived category candidate. A zero confidence
// means the model emitted a label without a calibrated score.
type CategorySuggestion struct {
	ID                     string    `json:"id"`
	LibraryID              string    `json:"library_id"`
	AssetID                string    `json:"asset_id"`
	Category               string    `json:"category"`
	EvidenceLabels         []string  `json:"evidence_labels"`
	Confidence             float64   `json:"confidence,omitempty"`
	ModelID                string    `json:"model_id"`
	ModelVersion           string    `json:"model_version,omitempty"`
	ArtifactIdentityStatus string    `json:"artifact_identity_status"`
	ArtifactID             string    `json:"artifact_id,omitempty"`
	ArtifactRevision       string    `json:"artifact_revision,omitempty"`
	ArtifactDigestKind     string    `json:"artifact_digest_kind,omitempty"`
	ArtifactDigest         string    `json:"artifact_digest,omitempty"`
	SourceJobID            string    `json:"source_job_id,omitempty"`
	ReviewState            string    `json:"review_state"`
	CreatedAt              time.Time `json:"created_at"`
}

// ImportedCategoryEvidence preserves a package's category record as an
// unverified source claim. It is kept separate from local model suggestions.
type ImportedCategoryEvidence struct {
	EvidenceStatus              string    `json:"evidence_status"`
	Category                    string    `json:"category"`
	EvidenceLabels              []string  `json:"evidence_labels"`
	SourceConfidence            float64   `json:"source_confidence"`
	SourceModelID               string    `json:"source_model_id"`
	SourceModelVersion          string    `json:"source_model_version,omitempty"`
	SourceArtifactIdentityClaim string    `json:"source_artifact_identity_claim,omitempty"`
	SourceArtifactID            string    `json:"source_artifact_id,omitempty"`
	SourceArtifactRevision      string    `json:"source_artifact_revision,omitempty"`
	SourceArtifactDigestKind    string    `json:"source_artifact_digest_kind,omitempty"`
	SourceArtifactDigest        string    `json:"source_artifact_digest,omitempty"`
	SourceReviewState           string    `json:"source_review_state"`
	SourceCreatedAt             string    `json:"source_created_at,omitempty"`
	SourcePackageFingerprint    string    `json:"source_package_fingerprint"`
	SourceRecordSequence        int       `json:"source_record_sequence"`
	ImportedAt                  time.Time `json:"imported_at"`
}

type ImportedTagEvidence struct {
	Label                    string    `json:"label"`
	NormalizedLabel          string    `json:"normalized_label"`
	AssignmentSource         string    `json:"source_assignment_source"`
	Confidence               float64   `json:"source_confidence"`
	ModelID                  string    `json:"source_model_id"`
	ReviewState              string    `json:"source_review_state"`
	CreatedAt                time.Time `json:"source_created_at"`
	RemovedAt                string    `json:"source_removed_at,omitempty"`
	EvidenceStatus           string    `json:"evidence_status"`
	SourcePackageFingerprint string    `json:"source_package_fingerprint"`
	SourceRecordSequence     int       `json:"source_record_sequence"`
	ImportedAt               time.Time `json:"imported_at"`
}

type ImportedRegionEvidence struct {
	RegionKind               string   `json:"region_kind"`
	EvidenceStatus           string   `json:"evidence_status"`
	Index                    int      `json:"source_index"`
	X                        float64  `json:"x"`
	Y                        float64  `json:"y"`
	Width                    float64  `json:"width"`
	Height                   float64  `json:"height"`
	Confidence               *float64 `json:"source_confidence"`
	DetectorID               string   `json:"source_detector_id,omitempty"`
	DetectorRevision         string   `json:"source_detector_revision,omitempty"`
	Label                    string   `json:"source_label,omitempty"`
	ModelID                  string   `json:"source_model_id,omitempty"`
	ModelVersion             string   `json:"source_model_version,omitempty"`
	SubjectKind              string   `json:"source_subject_kind,omitempty"`
	SubjectLabel             string   `json:"source_subject_label,omitempty"`
	SubjectNormalizedLabel   string   `json:"source_subject_normalized_label,omitempty"`
	SourceCreatedAt          string   `json:"source_created_at"`
	SourcePackageFingerprint string   `json:"source_package_fingerprint"`
	SourceRecordSequence     int      `json:"source_record_sequence"`
}

type ImportedAssetStateEvidence struct {
	EvidenceStatus           string          `json:"evidence_status"`
	SourceMediaKind          string          `json:"source_media_kind"`
	SourceMediaType          string          `json:"source_media_type"`
	SourceFormat             string          `json:"source_format"`
	SourceWidth              int             `json:"source_width"`
	SourceHeight             int             `json:"source_height"`
	SourceOrientation        int             `json:"source_orientation"`
	SourceMetadata           json.RawMessage `json:"source_metadata"`
	SourceCaptureTimeUTC     string          `json:"source_capture_time_utc,omitempty"`
	SourceImportedAt         time.Time       `json:"source_imported_at"`
	SourceLifecycleState     string          `json:"source_lifecycle_state"`
	SourcePackageFingerprint string          `json:"source_package_fingerprint"`
	SourceRecordSequence     int             `json:"source_record_sequence"`
	ImportedAt               time.Time       `json:"imported_at"`
}

// CategoryReviewAggregate contains raw human-review counts for one category
// and exact model artifact identity within a single library.
type CategoryReviewAggregate struct {
	Category               string `json:"category"`
	ModelID                string `json:"model_id"`
	ModelVersion           string `json:"model_version,omitempty"`
	ArtifactIdentityStatus string `json:"artifact_identity_status"`
	ArtifactID             string `json:"artifact_id,omitempty"`
	ArtifactRevision       string `json:"artifact_revision,omitempty"`
	ArtifactDigestKind     string `json:"artifact_digest_kind,omitempty"`
	ArtifactDigest         string `json:"artifact_digest,omitempty"`
	SuggestedCount         int    `json:"suggested_count"`
	AcceptedCount          int    `json:"accepted_count"`
	RejectedCount          int    `json:"rejected_count"`
	TotalCount             int    `json:"total_count"`
}

// CategoryOverride is a user-authored effective category list. When present,
// it takes precedence over model suggestions, including when the list is empty.
type CategoryOverride struct {
	LibraryID   string     `json:"library_id"`
	AssetID     string     `json:"asset_id"`
	OverrideSet bool       `json:"override_set"`
	Categories  []string   `json:"categories"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// Subject is a user-named person or pet within one private collection.
type Subject struct {
	CoverRegion  *PortraitRegion `json:"cover_region,omitempty"`
	CoverAssetID string          `json:"cover_asset_id,omitempty"`
	AssetCount   int             `json:"asset_count"`
	ID           string          `json:"id"`
	LibraryID    string          `json:"library_id"`
	Kind         string          `json:"kind"`
	Label        string          `json:"label"`
	CreatedAt    time.Time       `json:"created_at"`
}

type SubjectSplitResult struct {
	Subject          Subject `json:"subject"`
	MovedPhotoCount  int     `json:"moved_photo_count"`
	MovedRegionCount int     `json:"moved_region_count"`
}

type FacePolicy struct {
	Enabled   bool       `json:"face_detection_enabled"`
	Revision  int64      `json:"revision"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// FaceGeometry is a normalized, anonymous detection in display-oriented image
// coordinates. It has no identity embedding and is stored only after collection opt-in.
type FaceGeometry struct {
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
	Confidence float64 `json:"confidence"`
}

type FaceDetection struct {
	ID           string    `json:"id"`
	LibraryID    string    `json:"library_id"`
	AssetID      string    `json:"asset_id"`
	Index        int       `json:"index"`
	X            float64   `json:"x"`
	Y            float64   `json:"y"`
	Width        float64   `json:"width"`
	Height       float64   `json:"height"`
	Confidence   float64   `json:"confidence"`
	DetectorID   string    `json:"detector_id"`
	DetectorRev  string    `json:"detector_revision"`
	SubjectID    string    `json:"subject_id,omitempty"`
	SubjectLabel string    `json:"subject_label,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type FaceDetector interface {
	DetectFaces(context.Context, []byte) (FaceDetectionOutput, error)
}

type FaceDetectionOutput struct {
	ImageWidth  int
	ImageHeight int
	DetectorID  string
	DetectorRev string
	Faces       []FaceGeometry
}

type PetDetectionPolicy struct {
	Enabled                  bool       `json:"pet_detection_enabled"`
	Revision                 int64      `json:"revision"`
	PendingJobCount          int        `json:"pending_job_count"`
	CancellationFailureCount int        `json:"cancellation_failure_count,omitempty"`
	UpdatedAt                *time.Time `json:"updated_at,omitempty"`
}

// PetDetectionGeometry is a normalized box from a reviewable object detector.
// Labels and scores are model suggestions; neither establishes an animal's identity.
type PetDetectionGeometry struct {
	X          float64  `json:"x"`
	Y          float64  `json:"y"`
	Width      float64  `json:"width"`
	Height     float64  `json:"height"`
	Label      string   `json:"label"`
	Confidence *float64 `json:"confidence,omitempty"`
}

type PetDetection struct {
	ID           string    `json:"id"`
	LibraryID    string    `json:"library_id"`
	AssetID      string    `json:"asset_id"`
	Index        int       `json:"index"`
	X            float64   `json:"x"`
	Y            float64   `json:"y"`
	Width        float64   `json:"width"`
	Height       float64   `json:"height"`
	Label        string    `json:"label"`
	Confidence   *float64  `json:"confidence,omitempty"`
	ModelID      string    `json:"model_id"`
	ModelVersion string    `json:"model_version"`
	SourceJobID  string    `json:"source_job_id"`
	SubjectID    string    `json:"subject_id,omitempty"`
	SubjectLabel string    `json:"subject_label,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}
