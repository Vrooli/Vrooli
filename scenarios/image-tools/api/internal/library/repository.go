package library

import (
	"context"
	"encoding/json"
	"time"
)

type CategoryJobVerifier interface {
	VerifyCategoryJob(ctx context.Context, jobID, inputBlobRef, modelID string) (CategoryJobProvenance, error)
}

type CategoryJobProvenance struct {
	ModelVersion           string
	ResultRef              string
	ArtifactIdentityStatus string
	ArtifactID             string
	ArtifactRevision       string
	ArtifactDigestKind     string
	ArtifactDigest         string
}

type StoredAIJob struct {
	JobID            string `json:"job_id"`
	ModelID          string `json:"model_id"`
	Tier             string `json:"tier"`
	EstimatedSeconds int32  `json:"estimated_seconds"`
}

type StoredAIJobSubmitter interface {
	SubmitStoredAIJob(ctx context.Context, inputBlobRef, operationID, operation, modelID string) (StoredAIJob, error)
}

type JobCanceler interface {
	Cancel(id string) error
}

type ObjectDetectionJobVerifier interface {
	VerifyObjectDetectionJob(ctx context.Context, jobID, inputBlobRef, modelID string) (modelVersion, resultRef string, err error)
}

type DerivedJobVerifier interface {
	CategoryJobVerifier
	ObjectDetectionJobVerifier
}

type Repository interface {
	ListAuditEvents(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]AuditEvent, string, error)
	RecordExportRequest(ctx context.Context, ownerKey, libraryID string, assetCount int) error
	CreateLibrary(ctx context.Context, ownerKey, name, timezone string) (Library, error)
	UpdateLibrary(ctx context.Context, ownerKey, libraryID, name, timezone, defaultMetadataPolicy string) (Library, error)
	ImportConfiguration(ctx context.Context, ownerKey, libraryID string, config PortableConfiguration, applyDetectionPolicies bool) ([]string, error)
	ListLibraries(ctx context.Context, ownerKey string) ([]Library, error)
	GetLibrary(ctx context.Context, ownerKey, libraryID string) (Library, error)
	ExportConfiguration(ctx context.Context, ownerKey, libraryID string) (PortableConfiguration, error)
	CreatePhotoDataExport(ctx context.Context, ownerKey, libraryID string) (PhotoDataExportRun, error)
	GetPhotoDataExport(ctx context.Context, ownerKey, libraryID, runID string) (PhotoDataExportRun, error)
	GetPhotoDataExportConfiguration(ctx context.Context, ownerKey, libraryID, runID string) (json.RawMessage, error)
	ListPhotoDataExports(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]PhotoDataExportRun, string, error)
	ListPhotoDataExportItems(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor string) ([]PhotoDataExportItem, string, error)
	ListPhotoDataExportRecords(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor string) ([]PhotoDataExportRecord, string, error)
	GetPhotoDataExportItem(ctx context.Context, ownerKey, libraryID, runID, assetID string) (PhotoDataExportItem, error)
	DeletePhotoDataExport(ctx context.Context, ownerKey, libraryID, runID string) error
	PreviewPhotoDataImport(ctx context.Context, ownerKey, libraryID string, items []PhotoDataImportPreviewItem) ([]PhotoDataImportPreviewResult, error)
	PreviewPhotoDataImportReferences(ctx context.Context, ownerKey, libraryID string, references []PhotoDataImportReference) ([]PhotoDataImportReferenceResult, error)
	PreviewPhotoDataImportConfiguration(ctx context.Context, ownerKey, libraryID string, config PortableConfiguration, applyDetectionPolicies bool) ([]PhotoDataImportConfigurationConflict, error)
	PreviewPhotoDataImportAuthoredValues(ctx context.Context, ownerKey, libraryID string, values []PhotoDataImportAuthoredValue) ([]PhotoDataImportAuthoredValueResult, error)
	CreatePhotoDataImportRun(ctx context.Context, ownerKey, libraryID string, input PhotoDataImportRunCreateRequest) (PhotoDataImportRunLease, error)
	GetPhotoDataImportRun(ctx context.Context, ownerKey, libraryID, runID string) (PhotoDataImportRun, error)
	ListPhotoDataImportRuns(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]PhotoDataImportRun, string, error)
	ResumePhotoDataImportRun(ctx context.Context, ownerKey, libraryID, runID string) (PhotoDataImportRunLease, error)
	RegisterPhotoDataImportAssets(ctx context.Context, ownerKey, libraryID, runID string, batch PhotoDataImportAssetManifestBatch) ([]PhotoDataImportAsset, error)
	ListPhotoDataImportAssets(ctx context.Context, ownerKey, libraryID, runID string, limit, afterSequence int) ([]PhotoDataImportAsset, error)
	GetPhotoDataImportAsset(ctx context.Context, ownerKey, libraryID, runID string, assetSequence int) (PhotoDataImportAsset, error)
	GetPhotoDataImportAssetForUpload(ctx context.Context, ownerKey, libraryID, runID string, assetSequence int, leaseToken, packageFingerprint, assetKey string) (PhotoDataImportAsset, error)
	LinkExistingPhotoDataImportAsset(ctx context.Context, ownerKey, libraryID, runID string, assetSequence int, input PhotoDataImportAssetLinkRequest) (PhotoDataImportAsset, error)
	ApplyPhotoDataImportRecords(ctx context.Context, ownerKey, libraryID, runID string, batch PhotoDataImportRecordBatch) ([]PhotoDataImportRecordResult, error)
	ListPhotoDataImportRecords(ctx context.Context, ownerKey, libraryID, runID string, limit, afterSequence int) ([]PhotoDataImportRecordCheckpoint, error)
	CancelPhotoDataImportRun(ctx context.Context, ownerKey, libraryID, runID string) error
	FinishPhotoDataImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken string) error
	ListSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error)
	ListRemovedSourceFolders(ctx context.Context, ownerKey, libraryID string) ([]SourceFolder, error)
	GetSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) (SourceFolder, error)
	RemoveSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) error
	RestoreSourceFolder(ctx context.Context, ownerKey, libraryID, folderID string) error
	ListSavedSearches(ctx context.Context, ownerKey, libraryID string) ([]SavedSearch, error)
	CreateSavedSearch(ctx context.Context, ownerKey, libraryID, label, query, sort, subjectID string, reviewFilters AssetReviewFilter, structuralFilters StructuralAssetFilter) (SavedSearch, error)
	DeleteSavedSearch(ctx context.Context, ownerKey, libraryID, savedSearchID string) error
	ListAlbums(ctx context.Context, ownerKey, libraryID string) ([]Album, error)
	CreateAlbum(ctx context.Context, ownerKey, libraryID, label string) (Album, error)
	DeleteAlbum(ctx context.Context, ownerKey, libraryID, albumID string) error
	AddAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error)
	RemoveAlbumAssets(ctx context.Context, ownerKey, libraryID, albumID string, assetIDs []string) (int, error)
	ListAlbumAssetsSorted(ctx context.Context, ownerKey, libraryID, albumID, search, sort string, filter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error)
	FindUnimportedPaths(ctx context.Context, ownerKey, libraryID, folderID string, candidates []ImportCandidate) ([]string, error)
	ListSourceFolderLocations(ctx context.Context, ownerKey, libraryID, folderID string, limit int, cursor string) ([]SourceFolderLocation, string, error)
	StartFolderReconciliation(ctx context.Context, ownerKey, libraryID, folderID string, expectedCount int) (FolderReconciliationRun, error)
	RecordFolderReconciliationUnavailable(ctx context.Context, ownerKey, libraryID, folderID, failureCode string) (FolderReconciliationRun, error)
	AppendFolderReconciliationItems(ctx context.Context, ownerKey, libraryID, folderID, runID, leaseToken string, items []FolderReconciliationScanItem) error
	CompleteFolderReconciliation(ctx context.Context, ownerKey, libraryID, folderID, runID, leaseToken string) (FolderReconciliationRun, error)
	ListFolderReconciliations(ctx context.Context, ownerKey, libraryID, folderID string, limit int, cursor string) ([]FolderReconciliationRun, string, error)
	ListFolderReconciliationItems(ctx context.Context, ownerKey, libraryID, folderID, runID string, limit int, cursor string) ([]FolderReconciliationItem, string, error)
	RelinkSourceFolderLocation(ctx context.Context, ownerKey, libraryID, folderID string, input RelinkSourceFolderLocationRequest) error
	CreateMetadataReindex(ctx context.Context, ownerKey, libraryID, policy string) (MetadataReindexRun, error)
	GetMetadataReindex(ctx context.Context, ownerKey, libraryID, runID string) (MetadataReindexRun, error)
	ListMetadataReindexes(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]MetadataReindexRun, string, error)
	ListMetadataReindexItems(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor, state string) ([]MetadataReindexItem, string, error)
	ClaimMetadataReindexPage(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor string) ([]MetadataReindexClaim, string, error)
	FinishMetadataReindexItem(ctx context.Context, claim MetadataReindexClaim, success bool, extractedJSON, failureCode string) error
	RetryMetadataReindexFailures(ctx context.Context, ownerKey, libraryID, runID string) error
	CancelMetadataReindex(ctx context.Context, ownerKey, libraryID, runID string) error
	GetAsset(ctx context.Context, ownerKey, libraryID, assetID string) (Asset, error)
	ListUnknownOrientationAssets(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]Asset, string, error)
	UpdateUnknownAssetOrientation(ctx context.Context, ownerKey, libraryID, assetID, expectedSHA256 string, width, height, orientation int) (bool, error)
	SetAssetTrash(ctx context.Context, ownerKey, libraryID, assetID string, trashed bool) error
	SetAssetsTrash(ctx context.Context, ownerKey, libraryID string, assetIDs []string, trashed bool) (int, error)
	GetAssetReview(ctx context.Context, ownerKey, libraryID, assetID string) (AssetReview, error)
	SaveAssetReview(ctx context.Context, ownerKey, libraryID, assetID string, review AssetReview) (AssetReview, error)
	BatchSaveAssetReview(ctx context.Context, ownerKey, libraryID string, assetIDs []string, review AssetReview) (int, error)
	ListAssetLocations(ctx context.Context, ownerKey, libraryID, assetID string, limit int, cursor string) ([]AssetLocation, string, error)
	ListAssetTags(ctx context.Context, ownerKey, libraryID, assetID string) ([]Tag, error)
	ListUserTagCatalog(ctx context.Context, ownerKey, libraryID, query string, limit int, cursor string) ([]UserTagSummary, string, error)
	AssignUserTag(ctx context.Context, ownerKey, libraryID, assetID, label string) (Tag, error)
	BatchAssignUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error)
	BatchRemoveUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error)
	BatchRestoreUserTag(ctx context.Context, ownerKey, libraryID string, assetIDs []string, label string) (int, error)
	RemoveUserTagAcrossLibrary(ctx context.Context, ownerKey, libraryID, label string) (int, error)
	RestoreUserTagAcrossLibrary(ctx context.Context, ownerKey, libraryID, label string) (int, error)
	RenameUserTag(ctx context.Context, ownerKey, libraryID, oldLabel, newLabel string) (int, error)
	RemoveUserTag(ctx context.Context, ownerKey, libraryID, assetID, tagID string) error
	RestoreUserTag(ctx context.Context, ownerKey, libraryID, assetID, tagID string) error
	ListCategorySuggestions(ctx context.Context, ownerKey, libraryID, assetID string) ([]CategorySuggestion, error)
	ListImportedCategoryEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedCategoryEvidence, bool, error)
	ListImportedTagEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedTagEvidence, bool, error)
	ListImportedRegionEvidence(ctx context.Context, ownerKey, libraryID, assetID, regionKind string, limit int) ([]ImportedRegionEvidence, bool, error)
	ListImportedAssetStateEvidence(ctx context.Context, ownerKey, libraryID, assetID string, limit int) ([]ImportedAssetStateEvidence, bool, error)
	ListCategoryReviewAggregates(ctx context.Context, ownerKey, libraryID string, limit int) ([]CategoryReviewAggregate, error)
	SaveCategorySuggestions(ctx context.Context, ownerKey, libraryID, assetID, modelID, sourceJobID string, provenance CategoryJobProvenance, evidence map[string][]string) ([]CategorySuggestion, error)
	ReviewCategorySuggestion(ctx context.Context, ownerKey, libraryID, assetID, suggestionID, reviewState string) (CategorySuggestion, error)
	GetCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string) (CategoryOverride, error)
	SetCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string, categories []string) (CategoryOverride, error)
	ClearCategoryOverride(ctx context.Context, ownerKey, libraryID, assetID string) error
	BatchSetCategoryOverrides(ctx context.Context, ownerKey, libraryID string, assetIDs, categories []string) (int, error)
	BatchClearCategoryOverrides(ctx context.Context, ownerKey, libraryID string, assetIDs []string) (int, error)
	ListSubjects(ctx context.Context, ownerKey, libraryID string) ([]Subject, error)
	CreateSubject(ctx context.Context, ownerKey, libraryID, kind, label string) (Subject, error)
	MergeSubjects(ctx context.Context, ownerKey, libraryID, sourceSubjectID, targetSubjectID string) (Subject, error)
	SplitSubject(ctx context.Context, ownerKey, libraryID, sourceSubjectID, label string, assetIDs []string) (SubjectSplitResult, error)
	DeleteSubject(ctx context.Context, ownerKey, libraryID, subjectID string) error
	ListAssetSubjects(ctx context.Context, ownerKey, libraryID, assetID string) ([]Subject, error)
	AssignSubject(ctx context.Context, ownerKey, libraryID, subjectID, assetID string) error
	RemoveSubjectAssignment(ctx context.Context, ownerKey, libraryID, subjectID, assetID string) error
	BatchAssignSubject(ctx context.Context, ownerKey, libraryID, subjectID string, assetIDs []string) (int, error)
	BatchRemoveSubject(ctx context.Context, ownerKey, libraryID, subjectID string, assetIDs []string) (int, error)
	ListSubjectAssets(ctx context.Context, ownerKey, libraryID, subjectID, search string, limit int, cursor string) ([]Asset, string, error)
	ListSubjectAssetsSorted(ctx context.Context, ownerKey, libraryID, subjectID, search, sort string, filter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error)
	GetFacePolicy(ctx context.Context, ownerKey, libraryID string) (FacePolicy, error)
	SetFaceDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (FacePolicy, error)
	ReplaceFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, detectorID, detectorRev string, faces []FaceGeometry) ([]FaceDetection, error)
	ListFaceDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]FaceDetection, error)
	AssignFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID, subjectID string) error
	RemoveFaceSubject(ctx context.Context, ownerKey, libraryID, assetID, faceID string) error
	GetPetDetectionPolicy(ctx context.Context, ownerKey, libraryID string) (PetDetectionPolicy, error)
	SetPetDetectionEnabled(ctx context.Context, ownerKey, libraryID string, enabled bool) (PetDetectionPolicy, []string, error)
	ReservePetDetectionJob(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, operationID string) error
	BindPetDetectionJob(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, operationID, jobID string) error
	ClaimPetDetectionJob(ctx context.Context, operationID, jobID, inputBlobRef string) (bool, error)
	ReleasePetDetectionJobReservation(ctx context.Context, ownerKey, operationID string) error
	CompletePetDetectionJob(ctx context.Context, operationID, jobID string) error
	TrackPetDetectionJobForCancellation(ctx context.Context, ownerKey, libraryID, assetID string, revision int64, jobID string) error
	ClearPetDetectionJob(ctx context.Context, ownerKey, libraryID, jobID string) error
	ReplacePetDetections(ctx context.Context, ownerKey, libraryID, assetID string, expectedRevision int64, modelID, modelVersion, sourceJobID string, detections []PetDetectionGeometry) ([]PetDetection, error)
	ListPetDetections(ctx context.Context, ownerKey, libraryID, assetID string) ([]PetDetection, error)
	AssignPetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID, subjectID string) error
	RemovePetSubject(ctx context.Context, ownerKey, libraryID, assetID, detectionID string) error
	CreateSourceFolder(ctx context.Context, ownerKey, libraryID, label string, settings FolderSettings) (SourceFolder, error)
	UpdateSourceFolder(ctx context.Context, ownerKey, libraryID, folderID, label string, settings FolderSettings) (SourceFolder, error)
	ImportAsset(ctx context.Context, ownerKey string, input AssetInput) (Asset, bool, error)
	ListAssets(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]Asset, string, error)
	SearchAssets(ctx context.Context, ownerKey, libraryID, query string, limit int, cursor string) ([]Asset, string, error)
	SearchAssetsSorted(ctx context.Context, ownerKey, libraryID, query, sort string, filter AssetReviewFilter, structural StructuralAssetFilter, state string, limit int, cursor string) ([]Asset, string, error)
	CreateImportRun(ctx context.Context, ownerKey, libraryID, folderID string) (ImportRun, error)
	StartImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken string) (ImportRunLease, error)
	ResumeImportRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRunLease, error)
	ResumeImportRunItem(ctx context.Context, ownerKey, libraryID, runID, relativePath string) (ImportRunLease, error)
	ClaimImportCategoryRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRunLease, error)
	HeartbeatImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken string) (time.Time, error)
	VerifyImportRunCandidates(ctx context.Context, ownerKey, libraryID, runID string, total int, candidates []ImportCandidate) error
	ListImportRuns(ctx context.Context, ownerKey, libraryID string) ([]ImportRun, error)
	ListImportRunItems(ctx context.Context, ownerKey, libraryID, runID string, limit int, cursor string) ([]ImportRunItem, string, error)
	ListImportRepairQueue(ctx context.Context, ownerKey, libraryID string, limit int, cursor string) ([]ImportRepairItem, string, error)
	UpdateImportCategoryTasks(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, updates []ImportCategoryTaskUpdate) error
	AppendImportRunCandidates(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, candidates []ImportCandidate) error
	UpdateImportRunItem(ctx context.Context, ownerKey, libraryID, runID, leaseToken, relativePath, state, errorText string) error
	UpdateImportRunItems(ctx context.Context, ownerKey, libraryID, runID, leaseToken string, updates []ImportRunItemUpdate) error
	FinishImportRun(ctx context.Context, ownerKey, libraryID, runID, leaseToken, state string) error
	GetImportRun(ctx context.Context, ownerKey, libraryID, runID string) (ImportRun, error)
}
