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

// PortableConfiguration is a path-free snapshot of collection configuration.
// It intentionally omits database IDs, timestamps, asset memberships, source
// paths, blob references, audit history, and authentication data.
type PortableConfiguration struct {
	Format        string                        `json:"format"`
	SchemaVersion int                           `json:"schema_version"`
	ExportedAt    time.Time                     `json:"exported_at"`
	Collection    PortableCollectionSettings    `json:"collection"`
	Folders       []PortableFolderConfiguration `json:"folders"`
	Tags          []string                      `json:"tags"`
	Albums        []string                      `json:"albums"`
	Subjects      []PortableSubjectReference    `json:"subjects"`
	SavedViews    []PortableSavedView           `json:"saved_views"`
}

type PortableConfigurationImportRequest struct {
	Configuration          PortableConfiguration `json:"configuration"`
	ApplyDetectionPolicies bool                  `json:"apply_detection_policies"`
}

type PortableCollectionSettings struct {
	Name                  string `json:"name"`
	Timezone              string `json:"timezone"`
	DefaultMetadataPolicy string `json:"default_metadata_policy"`
	FaceDetectionEnabled  bool   `json:"face_detection_enabled"`
	PetDetectionEnabled   bool   `json:"pet_detection_enabled"`
}

type PortableFolderConfiguration struct {
	Label    string         `json:"label"`
	Archived bool           `json:"archived"`
	Settings FolderSettings `json:"settings"`
}

type PortableSubjectReference struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type PortableSavedView struct {
	Label             string                    `json:"label"`
	Query             string                    `json:"query"`
	Sort              string                    `json:"sort"`
	Subject           *PortableSubjectReference `json:"subject,omitempty"`
	ReviewFilters     AssetReviewFilter         `json:"review_filters"`
	StructuralFilters StructuralAssetFilter     `json:"structural_filters"`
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
	ID         string    `json:"id"`
	LibraryID  string    `json:"library_id"`
	Label      string    `json:"label"`
	AssetCount int       `json:"asset_count"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type AssetInput struct {
	LibraryID               string
	SourceFolderID          string
	RelativePath            string
	SHA256                  string
	MediaType               string
	Format                  string
	Width                   int
	Height                  int
	Orientation             int
	SizeBytes               int64
	BlobRef                 string
	MetadataJSON            string
	SourceModifiedAt        time.Time
	ImportRunID             string
	ImportRunToken          string
	DataImportRunID         string
	DataImportRunToken      string
	DataImportFingerprint   string
	DataImportAssetSequence int
	DataImportAssetKey      string
}

// ImportCandidate is browser-supplied metadata used to skip a successfully
// imported path after the user reselects a folder. It never grants server path
// access; the user must still provide each file's bytes through import.
type ImportCandidate struct {
	RelativePath     string    `json:"relative_path"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
	SHA256           string    `json:"sha256,omitempty"`
}

// SourceFolderLocation is the retained fingerprint for one imported relative
// path. It reports library state only; it never implies source-folder access.
type SourceFolderLocation struct {
	RelativePath     string `json:"relative_path"`
	SizeBytes        int64  `json:"size_bytes"`
	SourceModifiedAt string `json:"source_modified_at,omitempty"`
	SHA256           string `json:"sha256"`
}

type FolderReconciliationScanItem struct {
	RelativePath     string    `json:"relative_path"`
	Disposition      string    `json:"disposition"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
	SHA256           string    `json:"sha256,omitempty"`
	OutcomeCode      string    `json:"outcome_code,omitempty"`
}

type FolderReconciliationRun struct {
	ID                 string     `json:"id"`
	LibraryID          string     `json:"library_id"`
	SourceFolderID     string     `json:"source_folder_id"`
	SourceFolderLabel  string     `json:"source_folder_label"`
	Status             string     `json:"status"`
	FailureCode        string     `json:"failure_code,omitempty"`
	ExpectedItemCount  int        `json:"expected_item_count"`
	AddedCount         int        `json:"added_count"`
	ChangedCount       int        `json:"changed_count"`
	UnchangedCount     int        `json:"unchanged_count"`
	ExcludedCount      int        `json:"excluded_count"`
	UnsupportedCount   int        `json:"unsupported_count"`
	MissingCount       int        `json:"missing_count"`
	MoveCandidateCount int        `json:"move_candidate_count"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	CompletedAt        *time.Time `json:"completed_at,omitempty"`
	LeaseToken         string     `json:"lease_token,omitempty"`
	LeaseExpiresAt     *time.Time `json:"lease_expires_at,omitempty"`
}

type FolderReconciliationItem struct {
	RunID            string    `json:"run_id"`
	RelativePath     string    `json:"relative_path"`
	Observed         bool      `json:"observed"`
	Disposition      string    `json:"disposition"`
	OutcomeState     string    `json:"outcome_state"`
	Relinked         bool      `json:"relinked"`
	RelatedPath      string    `json:"related_path,omitempty"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at,omitempty"`
	SHA256           string    `json:"sha256,omitempty"`
	OutcomeCode      string    `json:"outcome_code,omitempty"`
	AssetID          string    `json:"asset_id,omitempty"`
}

type RelinkSourceFolderLocationRequest struct {
	FromRelativePath string    `json:"from_relative_path"`
	ToRelativePath   string    `json:"to_relative_path"`
	SHA256           string    `json:"sha256"`
	SizeBytes        int64     `json:"size_bytes"`
	SourceModifiedAt time.Time `json:"source_modified_at"`
}

// AssetLocation is one retained source path for a content-addressed asset.
// A removed folder is still reported because removing its configuration does
// not remove the asset's provenance.
type AssetLocation struct {
	SourceFolderID      string    `json:"source_folder_id"`
	SourceFolderLabel   string    `json:"source_folder_label"`
	SourceFolderRemoved bool      `json:"source_folder_removed"`
	RelativePath        string    `json:"relative_path"`
	SourceModifiedAt    string    `json:"source_modified_at,omitempty"`
	ImportedAt          time.Time `json:"imported_at"`
}

type ImportRun struct {
	ID             string         `json:"id"`
	LibraryID      string         `json:"library_id"`
	FolderID       string         `json:"source_folder_id"`
	FolderLabel    string         `json:"source_folder_label"`
	Settings       FolderSettings `json:"settings"`
	Status         string         `json:"status"`
	Total          int            `json:"total_count"`
	Imported       int            `json:"imported_count"`
	Skipped        int            `json:"skipped_count"`
	Unsupported    int            `json:"unsupported_count"`
	Duplicates     int            `json:"duplicate_count"`
	Failed         int            `json:"failed_count"`
	Retryable      int            `json:"retryable_count"`
	Pending        int            `json:"pending_count"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	LeaseToken     string         `json:"lease_token,omitempty"`
	LeaseExpiresAt *time.Time     `json:"lease_expires_at,omitempty"`
}

// ImportRunLease is a short-lived fencing token for one browser-owned run
// attempt. The token is not identity evidence; every repository operation also
// checks the authenticated collection owner.
type ImportRunLease struct {
	RunID          string    `json:"run_id"`
	LeaseToken     string    `json:"lease_token"`
	LeaseExpiresAt time.Time `json:"lease_expires_at"`
}

type ImportRunLeaseRequest struct {
	LeaseToken string `json:"lease_token"`
}

type ImportRunItemUpdate struct {
	RelativePath string `json:"relative_path"`
	State        string `json:"state"`
	OutcomeCode  string `json:"outcome_code,omitempty"`
	Error        string `json:"error,omitempty"`
}

type ImportRunItemsUpdateRequest struct {
	LeaseToken string                `json:"lease_token"`
	Items      []ImportRunItemUpdate `json:"items"`
}

type ImportRunItem struct {
	RelativePath  string    `json:"relative_path"`
	SizeBytes     int64     `json:"size_bytes"`
	State         string    `json:"state"`
	OutcomeCode   string    `json:"outcome_code,omitempty"`
	Error         string    `json:"error,omitempty"`
	AssetID       string    `json:"asset_id,omitempty"`
	BlobRef       string    `json:"blob_ref,omitempty"`
	CategoryState string    `json:"category_state"`
	CategoryError string    `json:"category_error,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// ImportRepairItem is a collection-wide read model over failed import paths and
// incomplete category tasks. Import retries need browser folder reselection;
// category retries use the retained asset bytes.
type ImportRepairItem struct {
	Kind                string    `json:"kind"`
	RunID               string    `json:"run_id"`
	RunStatus           string    `json:"run_status"`
	SourceFolderID      string    `json:"source_folder_id"`
	SourceFolderLabel   string    `json:"source_folder_label"`
	SourceFolderRemoved bool      `json:"source_folder_removed"`
	RelativePath        string    `json:"relative_path"`
	SizeBytes           int64     `json:"size_bytes"`
	OutcomeCode         string    `json:"outcome_code,omitempty"`
	Error               string    `json:"error,omitempty"`
	CanRetry            bool      `json:"can_retry"`
	AssetID             string    `json:"asset_id,omitempty"`
	BlobRef             string    `json:"blob_ref,omitempty"`
	CategoryState       string    `json:"category_state,omitempty"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type ImportCategoryTaskUpdate struct {
	RelativePath string `json:"relative_path"`
	State        string `json:"state"`
	Error        string `json:"error,omitempty"`
}

type ImportCategoryTasksUpdateRequest struct {
	LeaseToken string                     `json:"lease_token"`
	Tasks      []ImportCategoryTaskUpdate `json:"tasks"`
}

type ImportRunResumeRequest struct {
	TotalCount int               `json:"total_count"`
	Candidates []ImportCandidate `json:"candidates"`
}

type Asset struct {
	ID             string    `json:"id"`
	LibraryID      string    `json:"library_id"`
	SHA256         string    `json:"sha256"`
	MediaKind      string    `json:"media_kind"`
	MediaType      string    `json:"media_type"`
	Format         string    `json:"format"`
	Width          int       `json:"width"` // EXIF-oriented display dimensions.
	Height         int       `json:"height"`
	Orientation    int       `json:"orientation"`
	SizeBytes      int64     `json:"size_bytes"`
	BlobRef        string    `json:"blob_ref"`
	RelativePath   string    `json:"relative_path"`
	LocationCount  int       `json:"location_count"`
	MetadataJSON   string    `json:"metadata_json,omitempty"`
	CaptureTimeUTC string    `json:"capture_time_utc,omitempty"`
	ImportedAt     time.Time `json:"imported_at"`
}

// PhotoDataExportRun is a durable, owner-scoped catalog snapshot. It records
// original identity, configuration, and portable relationships, never image
// bytes or blob references.
type PhotoDataExportRun struct {
	ID                     string    `json:"id"`
	LibraryID              string    `json:"library_id"`
	FormatVersion          int       `json:"format_version"`
	CatalogSnapshotVersion int       `json:"catalog_snapshot_version"`
	RecordCount            int       `json:"record_count"`
	Status                 string    `json:"status"`
	LibraryName            string    `json:"library_name"`
	Timezone               string    `json:"timezone"`
	Total                  int       `json:"total_count"`
	CreatedAt              time.Time `json:"created_at"`
}

// PhotoDataExportRecord is one immutable, portable catalog relationship row.
// AssetKey is content-addressed; payloads contain labels rather than source
// database IDs. Payload may include local relative paths as provenance.
type PhotoDataExportRecord struct {
	AssetKey string          `json:"asset_key"`
	Kind     string          `json:"kind"`
	Payload  json.RawMessage `json:"payload"`
}

// PhotoDataExportItem freezes the original digest, size, and basic asset facts
// at run creation. Portable relationships are stored in run-owned record rows.
type PhotoDataExportItem struct {
	AssetID        string          `json:"asset_id"`
	ExpectedSHA256 string          `json:"sha256"`
	SizeBytes      int64           `json:"size_bytes"`
	MediaKind      string          `json:"media_kind"`
	MediaType      string          `json:"media_type"`
	Format         string          `json:"format"`
	Width          int             `json:"width"`
	Height         int             `json:"height"`
	Orientation    int             `json:"orientation"`
	MetadataJSON   json.RawMessage `json:"metadata,omitempty"`
	CaptureTimeUTC string          `json:"capture_time_utc,omitempty"`
	ImportedAt     time.Time       `json:"imported_at"`
	RelativePath   string          `json:"relative_path"`
	LifecycleState string          `json:"lifecycle_state"`
}

// PhotoDataImportPreviewItem is a read-only reconciliation observation for a
// package asset. LocalVerified is a client claim backed by local hashing; the
// API can compare the identity with its destination catalog, not local bytes.
type PhotoDataImportPreviewItem struct {
	AssetKey    string `json:"asset_key"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	LocalStatus string `json:"local_status"` // verified, missing, unavailable, size_conflict, digest_conflict, or duplicate
}

type PhotoDataImportPreviewResult struct {
	AssetKey       string `json:"asset_key"`
	Outcome        string `json:"outcome"`
	DestinationID  string `json:"destination_asset_id,omitempty"`
	ExpectedSHA256 string `json:"sha256"`
	SizeBytes      int64  `json:"size_bytes"`
}

type PhotoDataImportReference struct {
	RecordSequence      int    `json:"record_sequence"`
	AssetKey            string `json:"asset_key"`
	RecordKind          string `json:"record_kind"`
	ReferenceKind       string `json:"reference_kind"`
	Label               string `json:"label"`
	SubjectKind         string `json:"subject_kind,omitempty"`
	SourceArchived      bool   `json:"source_archived,omitempty"`
	DestinationFolderID string `json:"destination_folder_id,omitempty"`
}

type PhotoDataImportReferenceResult struct {
	RecordSequence      int    `json:"record_sequence"`
	AssetKey            string `json:"asset_key"`
	RecordKind          string `json:"record_kind"`
	ReferenceKind       string `json:"reference_kind"`
	Label               string `json:"label"`
	Outcome             string `json:"outcome"`
	DestinationState    string `json:"destination_state,omitempty"`
	DestinationFolderID string `json:"destination_folder_id,omitempty"`
}

type PhotoDataImportConfigurationConflict struct {
	Section string `json:"section"`
	Key     string `json:"key"`
	Outcome string `json:"outcome"`
}

type PhotoDataImportAuthoredValue struct {
	RecordSequence   int                           `json:"record_sequence"`
	AssetKey         string                        `json:"asset_key"`
	Kind             string                        `json:"kind"`
	Review           *PhotoDataImportReviewValue   `json:"review,omitempty"`
	CategoryOverride *PhotoDataImportOverrideValue `json:"category_override,omitempty"`
}

type PhotoDataImportReviewValue struct {
	Rating      int    `json:"rating"`
	Favorite    bool   `json:"favorite"`
	ReviewState string `json:"review_state"`
	Note        string `json:"note"`
}

type PhotoDataImportOverrideValue struct {
	OverrideSet bool     `json:"override_set"`
	Categories  []string `json:"categories"`
}

type PhotoDataImportAuthoredValueResult struct {
	RecordSequence   int      `json:"record_sequence"`
	AssetKey         string   `json:"asset_key"`
	Kind             string   `json:"kind"`
	Outcome          string   `json:"outcome"`
	AvailableChoices []string `json:"available_choices,omitempty"`
}

type PhotoDataImportRunCreateRequest struct {
	RunID                  string                         `json:"run_id,omitempty"`
	FormatVersion          int                            `json:"format_version"`
	PackageFingerprint     string                         `json:"package_fingerprint"`
	DestinationFolderID    string                         `json:"destination_folder_id"`
	ExpectedAssetCount     int                            `json:"expected_asset_count"`
	ExpectedRecordCount    int                            `json:"expected_record_count"`
	ReviewConflictPolicy   string                         `json:"review_conflict_policy"`
	OverrideConflictPolicy string                         `json:"override_conflict_policy"`
	FolderMappings         []PhotoDataImportFolderMapping `json:"folder_mappings,omitempty"`
}

type PhotoDataImportFolderMapping struct {
	SourceFolderLabel   string `json:"source_folder_label"`
	DestinationFolderID string `json:"destination_folder_id"`
}

type PhotoDataImportRun struct {
	ID                     string                         `json:"id"`
	LibraryID              string                         `json:"library_id"`
	FormatVersion          int                            `json:"format_version"`
	PackageFingerprint     string                         `json:"package_fingerprint"`
	DestinationFolderID    string                         `json:"destination_folder_id"`
	ExpectedAssetCount     int                            `json:"expected_asset_count"`
	ExpectedRecordCount    int                            `json:"expected_record_count"`
	ReviewConflictPolicy   string                         `json:"review_conflict_policy"`
	OverrideConflictPolicy string                         `json:"override_conflict_policy"`
	Status                 string                         `json:"status"`
	ProcessedRecordCount   int                            `json:"processed_record_count"`
	ProcessedAssetCount    int                            `json:"processed_asset_count"`
	FolderMappings         []PhotoDataImportFolderMapping `json:"folder_mappings,omitempty"`
	CreatedAt              time.Time                      `json:"created_at"`
	UpdatedAt              time.Time                      `json:"updated_at"`
}

type PhotoDataImportRecordCheckpoint struct {
	RecordSequence     int       `json:"record_sequence"`
	AssetKey           string    `json:"asset_key"`
	Kind               string    `json:"kind"`
	DestinationAssetID string    `json:"destination_asset_id,omitempty"`
	Outcome            string    `json:"outcome"`
	FailureCode        string    `json:"failure_code,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type PhotoDataImportAssetManifestBatch struct {
	LeaseToken         string                              `json:"lease_token"`
	PackageFingerprint string                              `json:"package_fingerprint"`
	Items              []PhotoDataImportAssetManifestInput `json:"items"`
}

type PhotoDataImportAssetLinkRequest struct {
	LeaseToken         string `json:"lease_token"`
	PackageFingerprint string `json:"package_fingerprint"`
}

type PhotoDataImportAssetManifestInput struct {
	AssetSequence int    `json:"asset_sequence"`
	AssetKey      string `json:"asset_key"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"size_bytes"`
	Format        string `json:"format"`
}

type PhotoDataImportAsset struct {
	AssetSequence      int       `json:"asset_sequence"`
	AssetKey           string    `json:"asset_key"`
	SHA256             string    `json:"sha256"`
	SizeBytes          int64     `json:"size_bytes"`
	Format             string    `json:"format"`
	State              string    `json:"state"`
	OutcomeCode        string    `json:"outcome_code,omitempty"`
	DestinationAssetID string    `json:"destination_asset_id,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type PhotoDataImportRunLease struct {
	Run            PhotoDataImportRun `json:"run"`
	LeaseToken     string             `json:"lease_token"`
	LeaseExpiresAt time.Time          `json:"lease_expires_at"`
}

type PhotoDataImportRecordInput struct {
	RecordSequence int             `json:"record_sequence"`
	AssetKey       string          `json:"asset_key"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
}

type PhotoDataImportRecordBatch struct {
	LeaseToken         string                       `json:"lease_token"`
	PackageFingerprint string                       `json:"package_fingerprint"`
	Records            []PhotoDataImportRecordInput `json:"records"`
}

type PhotoDataImportRecordResult struct {
	RecordSequence int    `json:"record_sequence"`
	AssetKey       string `json:"asset_key"`
	Kind           string `json:"kind"`
	Outcome        string `json:"outcome"`
	FailureCode    string `json:"failure_code,omitempty"`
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
	ID        string    `json:"id"`
	LibraryID string    `json:"library_id"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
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
