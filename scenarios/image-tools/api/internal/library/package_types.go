package library

import (
	"encoding/json"
	"time"
)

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
	sequence int64           // Run-owned page position. Package records keep their own order.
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
	Private        bool            `json:"private,omitempty"`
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
	Private       bool   `json:"private,omitempty"`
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
	Private            bool      `json:"private,omitempty"`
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
