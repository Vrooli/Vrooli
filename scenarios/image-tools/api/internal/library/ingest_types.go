package library

import (
	"time"
)

type AssetInput struct {
	source                  *sourceCheckpoint
	Album                   string
	Facts                   map[string]string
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
