package library

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"golang.org/x/text/unicode/norm"
)

const photoDataImportApplyBatchBytes = 2 << 20

type dataImportApplyCreateRequest struct {
	RunID                  string                         `json:"run_id"`
	FormatVersion          int                            `json:"format_version"`
	PackageFingerprint     string                         `json:"package_fingerprint"`
	DestinationFolderID    string                         `json:"destination_folder_id"`
	ExpectedAssetCount     int                            `json:"expected_asset_count"`
	ExpectedRecordCount    int                            `json:"expected_record_count"`
	ReviewConflictPolicy   string                         `json:"review_conflict_policy"`
	OverrideConflictPolicy string                         `json:"override_conflict_policy"`
	FolderMappings         []dataImportApplyFolderMapping `json:"folder_mappings,omitempty"`
}

type dataImportApplyFolderMapping struct {
	SourceFolderLabel   string `json:"source_folder_label"`
	DestinationFolderID string `json:"destination_folder_id"`
}

type dataImportApplyFolderMappingsFile struct {
	Version  int                            `json:"version"`
	Mappings []dataImportApplyFolderMapping `json:"mappings"`
}

type dataImportApplyRun struct {
	ID                     string `json:"id"`
	LibraryID              string `json:"library_id"`
	FormatVersion          int    `json:"format_version"`
	PackageFingerprint     string `json:"package_fingerprint"`
	DestinationFolderID    string `json:"destination_folder_id"`
	ExpectedAssetCount     int    `json:"expected_asset_count"`
	ExpectedRecordCount    int    `json:"expected_record_count"`
	ReviewConflictPolicy   string `json:"review_conflict_policy"`
	OverrideConflictPolicy string `json:"override_conflict_policy"`
	Status                 string `json:"status"`
}

type dataImportApplyLease struct {
	Run            dataImportApplyRun `json:"run"`
	LeaseToken     string             `json:"lease_token"`
	LeaseExpiresAt string             `json:"lease_expires_at"`
}

type dataImportApplyRunResponse struct {
	Run dataImportApplyRun `json:"run"`
}

type dataImportApplyRecordResult struct {
	RecordSequence int    `json:"record_sequence"`
	AssetKey       string `json:"asset_key"`
	Kind           string `json:"kind"`
	Outcome        string `json:"outcome"`
	FailureCode    string `json:"failure_code,omitempty"`
}

type dataImportApplyRecordBatch struct {
	LeaseToken         string                  `json:"lease_token"`
	PackageFingerprint string                  `json:"package_fingerprint"`
	Records            []dataImportApplyRecord `json:"records"`
}

type dataImportApplyAssetBatch struct {
	LeaseToken         string                             `json:"lease_token"`
	PackageFingerprint string                             `json:"package_fingerprint"`
	Items              []dataImportApplyAssetManifestItem `json:"items"`
}

type dataImportApplyAssetManifestItem struct {
	AssetSequence int    `json:"asset_sequence"`
	AssetKey      string `json:"asset_key"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"size_bytes"`
	Format        string `json:"format"`
}

type dataImportApplyAssetState struct {
	AssetSequence      int    `json:"asset_sequence"`
	AssetKey           string `json:"asset_key"`
	SHA256             string `json:"sha256"`
	SizeBytes          int64  `json:"size_bytes"`
	Format             string `json:"format"`
	State              string `json:"state"`
	OutcomeCode        string `json:"outcome_code"`
	DestinationAssetID string `json:"destination_asset_id"`
}

type dataImportApplyAssetResponse struct {
	Items []dataImportApplyAssetState `json:"items"`
}

type dataImportApplyRecord struct {
	RecordSequence int             `json:"record_sequence"`
	AssetKey       string          `json:"asset_key"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
}

type dataImportApplyResponse struct {
	Results []dataImportApplyRecordResult `json:"results"`
}

type dataImportApplyReportRow struct {
	Type                string         `json:"type"`
	DestinationID       string         `json:"destination_library_id,omitempty"`
	SourceRunID         string         `json:"source_run_id,omitempty"`
	RunID               string         `json:"run_id,omitempty"`
	PackageFingerprint  string         `json:"package_fingerprint,omitempty"`
	ReviewPolicy        string         `json:"review_conflict_policy,omitempty"`
	OverridePolicy      string         `json:"override_conflict_policy,omitempty"`
	DestinationFolderID string         `json:"destination_folder_id,omitempty"`
	RecordSequence      int            `json:"record_sequence,omitempty"`
	AssetSequence       int            `json:"asset_sequence,omitempty"`
	AssetKey            string         `json:"asset_key,omitempty"`
	DestinationAssetID  string         `json:"destination_asset_id,omitempty"`
	Kind                string         `json:"kind,omitempty"`
	Outcome             string         `json:"outcome,omitempty"`
	FailureCode         string         `json:"failure_code,omitempty"`
	Complete            bool           `json:"complete"`
	AssetCount          int            `json:"asset_count,omitempty"`
	RecordCount         int            `json:"record_count,omitempty"`
	FolderMappingCount  int            `json:"folder_mapping_count,omitempty"`
	OutcomeCounts       map[string]int `json:"outcome_counts,omitempty"`
}

type dataImportApplyHTTPError struct {
	Status int
	Body   string
}

func (e *dataImportApplyHTTPError) Error() string {
	return fmt.Sprintf("photo package apply API returned %d: %s", e.Status, e.Body)
}

func (h *handlers) dataImportApply(ctx cliapp.RunContext) error {
	packagePath := strings.TrimSpace(ctx.Flag("package"))
	folderMappingsPath := strings.TrimSpace(ctx.Flag("folder-mappings"))
	previewPath := strings.TrimSpace(ctx.Flag("preview-report"))
	reportPath := strings.TrimSpace(ctx.Flag("report"))
	destinationID := strings.TrimSpace(ctx.Positional("library-id"))
	destinationFolderID := strings.TrimSpace(ctx.Flag("destination-folder-id"))
	requestedRunID := strings.TrimSpace(ctx.Flag("run-id"))
	reviewPolicy := strings.TrimSpace(ctx.Flag("review-conflicts"))
	overridePolicy := strings.TrimSpace(ctx.Flag("override-conflicts"))
	if packagePath == "" || previewPath == "" || reportPath == "" || destinationID == "" || destinationFolderID == "" {
		return fmt.Errorf("library-id, --destination-folder-id, --package, --preview-report, and --report are required")
	}
	if (reviewPolicy != "" && reviewPolicy != "preserve" && reviewPolicy != "replace") || (overridePolicy != "" && overridePolicy != "preserve" && overridePolicy != "replace") {
		return fmt.Errorf("conflict policies must be preserve or replace")
	}
	if requestedRunID == "" && (reviewPolicy == "" || overridePolicy == "") {
		return fmt.Errorf("new runs require --review-conflicts and --override-conflicts choices")
	}
	if requestedRunID == "" {
		var err error
		requestedRunID, err = newPhotoDataImportRunID()
		if err != nil {
			return fmt.Errorf("create package apply run ID: %w", err)
		}
	}

	absolutePackage, err := filepath.Abs(packagePath)
	if err != nil {
		return fmt.Errorf("resolve package directory: %w", err)
	}
	absolutePreview, err := filepath.Abs(previewPath)
	if err != nil {
		return fmt.Errorf("resolve preview report: %w", err)
	}
	absoluteReport, err := filepath.Abs(reportPath)
	if err != nil {
		return fmt.Errorf("resolve apply report path: %w", err)
	}
	if pathIsInside(absolutePackage, absolutePreview) || pathIsInside(absolutePackage, absoluteReport) || absolutePreview == absoluteReport {
		return fmt.Errorf("preview and apply reports must be distinct files outside the package directory")
	}
	if folderMappingsPath != "" {
		absoluteMappings, err := filepath.Abs(folderMappingsPath)
		if err != nil || pathIsInside(absolutePackage, absoluteMappings) {
			return fmt.Errorf("--folder-mappings must be a separate file outside the exported package directory")
		}
	}
	root, err := os.OpenRoot(absolutePackage)
	if err != nil {
		return fmt.Errorf("open package directory: %w", err)
	}
	defer root.Close()
	manifest, err := readDataPackageManifest(root)
	if err != nil {
		return err
	}
	if manifest.Format != "image-tools-photo-data-export" || manifest.FormatVersion != 2 || !manifest.PackageComplete || manifest.RunID == "" || manifest.AssetCount < 0 || manifest.CatalogRecordCount < 0 || manifest.AssetsFile != "assets.jsonl" || manifest.CatalogRecordsFile != "catalog-records.jsonl" || manifest.ConfigurationFile != "collection-configuration.json" {
		return fmt.Errorf("package manifest is incomplete or unsupported")
	}
	folderMappings, err := readDataImportFolderMappings(folderMappingsPath)
	if err != nil {
		return err
	}
	folderMappingsFingerprint, err := dataImportFolderMappingsFingerprint(folderMappings)
	if err != nil {
		return err
	}
	if err := validatePhotoDataImportPreviewReport(absolutePreview, destinationID, manifest.RunID, folderMappingsFingerprint); err != nil {
		return err
	}
	configuration, err := validateDataPackageParts(root, manifest)
	if err != nil {
		return err
	}
	fingerprint, err := photoDataImportPackageFingerprint(root, manifest)
	if err != nil {
		return err
	}
	assetDigests := make(map[string]struct{}, manifest.AssetCount)
	assetCount := 0
	if err := scanDataPackageAssets(root, manifest, func(asset dataPackageAsset) error {
		assetCount++
		if !validDataPackageAssetFormat(asset.Format) {
			return fmt.Errorf("package asset %s has unsupported format %q", asset.AssetKey, asset.Format)
		}
		if _, exists := assetDigests[asset.SHA256]; exists {
			return fmt.Errorf("duplicate package asset key %s", asset.AssetKey)
		}
		localStatus, err := verifyPackageOriginal(root, asset)
		if err != nil {
			return err
		}
		if localStatus != "verified" {
			return fmt.Errorf("package original %s is %s; no apply run was started", asset.AssetKey, localStatus)
		}
		assetDigests[asset.SHA256] = struct{}{}
		return nil
	}); err != nil {
		return err
	}
	if assetCount != manifest.AssetCount {
		return fmt.Errorf("package manifest declares %d assets but inventory contains %d", manifest.AssetCount, assetCount)
	}
	recordCount := 0
	if err := scanDataPackageRelationships(root, manifest, assetDigests, func(row dataImportRelationshipReport, _ []dataImportReference, _ *dataImportAuthoredValue) error {
		recordCount++
		if row.Outcome == "invalid_record" || row.Outcome == "missing_asset" {
			return fmt.Errorf("package relationship %d is %s (%s); no apply run was started", row.RecordSequence, row.Outcome, row.FailureCode)
		}
		return nil
	}); err != nil {
		return err
	}
	if recordCount != manifest.CatalogRecordCount {
		return fmt.Errorf("package manifest declares %d records but validated %d", manifest.CatalogRecordCount, recordCount)
	}
	if err := scanPackageRecordsForApply(root, manifest, func(record dataImportApplyRecord) error {
		if record.Kind == "" || len(record.Kind) > 64 || len(record.Payload) == 0 || len(record.Payload) > 1<<20 {
			return fmt.Errorf("record %d has fields outside the apply API bounds", record.RecordSequence)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := validateDataImportFolderMappingCoverage(root, manifest, folderMappings); err != nil {
		return err
	}

	applyReport, err := os.OpenFile(absoluteReport, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create apply report (existing files are not overwritten): %w", err)
	}
	writer := bufio.NewWriter(applyReport)
	closed := false
	defer func() {
		if !closed {
			_ = writer.Flush()
			_ = applyReport.Sync()
			_ = applyReport.Close()
		}
	}()
	if err := writeImportPreviewLine(writer, dataImportApplyReportRow{Type: "apply", DestinationID: destinationID, DestinationFolderID: destinationFolderID, SourceRunID: manifest.RunID, RunID: requestedRunID, PackageFingerprint: fingerprint, ReviewPolicy: reviewPolicy, OverridePolicy: overridePolicy, AssetCount: assetCount, RecordCount: recordCount, FolderMappingCount: len(folderMappings)}); err != nil {
		return err
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("write apply run receipt: %w", err)
	}
	if err := applyReport.Sync(); err != nil {
		return fmt.Errorf("sync apply run receipt: %w", err)
	}

	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	collectionURL := strings.TrimRight(baseURL, "/") + "/api/v1/library/libraries/" + url.PathEscape(destinationID)
	var configurationCheck dataImportPreviewResponse
	if err := dataImportPreviewPost(client, collectionURL+"/data-import-preview", nil, nil, configuration, nil, &configurationCheck); err != nil {
		return fmt.Errorf("revalidate package configuration before apply: %w", err)
	}
	if configurationCheck.ApplySupported || configurationCheck.LocalVerification != "client_reported" || configurationCheck.DestinationObservation != "best_effort_during_preview" || len(configurationCheck.Items) != 0 || len(configurationCheck.References) != 0 {
		return fmt.Errorf("configuration preflight API returned an invalid apply contract")
	}
	createRequest := dataImportApplyCreateRequest{RunID: requestedRunID, FormatVersion: 2, PackageFingerprint: fingerprint, DestinationFolderID: destinationFolderID, ExpectedAssetCount: assetCount, ExpectedRecordCount: recordCount, ReviewConflictPolicy: reviewPolicy, OverrideConflictPolicy: overridePolicy, FolderMappings: folderMappings}
	lease, err := h.startOrResumePhotoDataImport(client, collectionURL, createRequest, strings.TrimSpace(ctx.Flag("run-id")) != "", requestedRunID, fingerprint, assetCount, recordCount, destinationFolderID, reviewPolicy, overridePolicy)
	if err != nil {
		return fmt.Errorf("start or resume package apply run %s (run ID is recorded in %s): %w", requestedRunID, absoluteReport, err)
	}
	if lease.Run.ID != requestedRunID || lease.Run.PackageFingerprint != fingerprint || lease.Run.DestinationFolderID != destinationFolderID || lease.Run.ExpectedAssetCount != assetCount || lease.Run.ExpectedRecordCount != recordCount {
		return fmt.Errorf("package apply API returned a run that does not match the selected package")
	}
	if err := writeImportPreviewLine(writer, dataImportApplyReportRow{Type: "run", DestinationID: destinationID, DestinationFolderID: destinationFolderID, SourceRunID: manifest.RunID, RunID: lease.Run.ID, PackageFingerprint: fingerprint, ReviewPolicy: lease.Run.ReviewConflictPolicy, OverridePolicy: lease.Run.OverrideConflictPolicy}); err != nil {
		return err
	}
	if err := applyPhotoDataImportAssets(client, collectionURL, root, manifest, lease, fingerprint, assetCount, writer, applyReport); err != nil {
		return fmt.Errorf("apply package originals for run %s (run ID is recorded in %s): %w", lease.Run.ID, absoluteReport, err)
	}
	counts := make(map[string]int)
	var batch []dataImportApplyRecord
	batchBytes := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		input := dataImportApplyRecordBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: fingerprint, Records: batch}
		var response dataImportApplyResponse
		endpoint := collectionURL + "/data-import-runs/" + url.PathEscape(lease.Run.ID) + "/records"
		if err := dataImportApplyJSON(client, http.MethodPost, endpoint, input, &response); err != nil {
			return err
		}
		if len(response.Results) != len(batch) {
			return fmt.Errorf("package apply API returned %d outcomes for %d submitted records", len(response.Results), len(batch))
		}
		for i, result := range response.Results {
			source := batch[i]
			if result.RecordSequence != source.RecordSequence || result.AssetKey != source.AssetKey || result.Kind != source.Kind || result.Outcome == "" {
				return fmt.Errorf("package apply API result does not match record %d", source.RecordSequence)
			}
			counts[result.Outcome]++
			if err := writeImportPreviewLine(writer, dataImportApplyReportRow{Type: "record", RunID: lease.Run.ID, RecordSequence: result.RecordSequence, AssetKey: result.AssetKey, Kind: result.Kind, Outcome: result.Outcome, FailureCode: result.FailureCode}); err != nil {
				return err
			}
		}
		if err := writer.Flush(); err != nil {
			return fmt.Errorf("write package apply batch report: %w", err)
		}
		if err := applyReport.Sync(); err != nil {
			return fmt.Errorf("sync package apply batch report: %w", err)
		}
		batch = batch[:0]
		batchBytes = 0
		return nil
	}
	if err := scanPackageRecordsForApply(root, manifest, func(record dataImportApplyRecord) error {
		estimatedBytes := len(record.Payload) + len(record.AssetKey) + len(record.Kind) + 128
		if len(record.Payload) > 1<<20 {
			return fmt.Errorf("catalog record %d exceeds the 1 MiB apply payload limit", record.RecordSequence)
		}
		if len(batch) > 0 && (len(batch) >= photoImportPreviewBatchSize || batchBytes+estimatedBytes > photoDataImportApplyBatchBytes) {
			if err := flush(); err != nil {
				return err
			}
		}
		batch = append(batch, record)
		batchBytes += estimatedBytes
		if len(batch) == photoImportPreviewBatchSize || batchBytes >= photoDataImportApplyBatchBytes {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	finishEndpoint := collectionURL + "/data-import-runs/" + url.PathEscape(lease.Run.ID) + "/finish"
	if err := dataImportApplyJSON(client, http.MethodPost, finishEndpoint, map[string]string{"lease_token": lease.LeaseToken}, nil); err != nil {
		return fmt.Errorf("finish package apply run %s: %w", lease.Run.ID, err)
	}
	if err := writeImportPreviewLine(writer, dataImportApplyReportRow{Type: "summary", DestinationID: destinationID, SourceRunID: manifest.RunID, RunID: lease.Run.ID, PackageFingerprint: fingerprint, Complete: true, AssetCount: assetCount, RecordCount: recordCount, OutcomeCounts: counts}); err != nil {
		return err
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("write apply report: %w", err)
	}
	if err := applyReport.Sync(); err != nil {
		return fmt.Errorf("sync apply report: %w", err)
	}
	if err := applyReport.Close(); err != nil {
		return fmt.Errorf("close apply report: %w", err)
	}
	closed = true
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Applied and checkpointed %d package relationship records in run %s against collection %s; report: %s", recordCount, lease.Run.ID, destinationID, absoluteReport)}})
}

func applyPhotoDataImportAssets(client photoExportHTTPDoer, collectionURL string, root *os.Root, manifest dataPackageManifest, lease dataImportApplyLease, fingerprint string, expectedCount int, report *bufio.Writer, reportFile *os.File) error {
	var batch []dataImportApplyAssetManifestItem
	assetSequence := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		input := dataImportApplyAssetBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: fingerprint, Items: batch}
		endpoint := collectionURL + "/data-import-runs/" + url.PathEscape(lease.Run.ID) + "/assets"
		var response dataImportApplyAssetResponse
		if err := dataImportApplyJSON(client, http.MethodPost, endpoint, input, &response); err != nil {
			return err
		}
		if len(response.Items) != len(batch) {
			return fmt.Errorf("package apply API returned %d asset states for %d manifest entries", len(response.Items), len(batch))
		}
		completed := make([]dataImportApplyAssetState, 0, len(batch))
		for i, registered := range response.Items {
			source := batch[i]
			if registered.AssetSequence != source.AssetSequence || registered.AssetKey != source.AssetKey || registered.SHA256 != source.SHA256 || registered.SizeBytes != source.SizeBytes || registered.Format != source.Format {
				return fmt.Errorf("package apply API checkpoint does not match asset %d", source.AssetSequence)
			}
			switch registered.State {
			case "pending":
				asset := dataPackageAsset{AssetKey: source.AssetKey, SHA256: source.SHA256, SizeBytes: source.SizeBytes, Format: source.Format}
				assetID, err := uploadPhotoDataImportOriginal(client, collectionURL, root, asset, source.AssetSequence, lease, fingerprint)
				if err != nil {
					return fmt.Errorf("upload package asset %s: %w", source.AssetKey, err)
				}
				registered.State = "imported"
				registered.DestinationAssetID = assetID
			case "already_present":
				assetID, err := linkPhotoDataImportAsset(client, endpoint, registered, lease, fingerprint)
				if err != nil {
					return fmt.Errorf("link existing package asset %s: %w", source.AssetKey, err)
				}
				registered.DestinationAssetID = assetID
			case "imported", "destination_conflict":
			default:
				return fmt.Errorf("package apply API returned unknown asset state %q", registered.State)
			}
			completed = append(completed, registered)
		}
		for _, item := range completed {
			if err := writeImportPreviewLine(report, dataImportApplyReportRow{Type: "asset", RunID: lease.Run.ID, AssetSequence: item.AssetSequence, AssetKey: item.AssetKey, DestinationAssetID: item.DestinationAssetID, Outcome: item.State, FailureCode: item.OutcomeCode}); err != nil {
				return err
			}
		}
		if err := report.Flush(); err != nil {
			return fmt.Errorf("write package asset checkpoint report: %w", err)
		}
		if err := reportFile.Sync(); err != nil {
			return fmt.Errorf("sync package asset checkpoint report: %w", err)
		}
		batch = batch[:0]
		return nil
	}
	if err := scanDataPackageAssets(root, manifest, func(asset dataPackageAsset) error {
		assetSequence++
		batch = append(batch, dataImportApplyAssetManifestItem{AssetSequence: assetSequence, AssetKey: asset.AssetKey, SHA256: asset.SHA256, SizeBytes: asset.SizeBytes, Format: asset.Format})
		if len(batch) == photoImportPreviewBatchSize {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	if assetSequence != expectedCount || assetSequence != manifest.AssetCount {
		return fmt.Errorf("package asset inventory count changed during apply: found %d, expected %d", assetSequence, expectedCount)
	}
	return flush()
}

func readDataImportFolderMappings(filePath string) ([]dataImportApplyFolderMapping, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, nil
	}
	info, err := os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 1<<20 {
		return nil, fmt.Errorf("--folder-mappings must be a regular JSON file no larger than 1 MiB")
	}
	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open folder mappings: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, (1<<20)+1))
	decoder.DisallowUnknownFields()
	var input dataImportApplyFolderMappingsFile
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("decode folder mappings: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("folder mappings contain trailing JSON or exceed the size limit")
	}
	if input.Version != 1 || len(input.Mappings) > 500 {
		return nil, fmt.Errorf("folder mappings must use version 1 and contain at most 500 rows")
	}
	seen := make(map[string]struct{}, len(input.Mappings))
	for _, mapping := range input.Mappings {
		if !validPortableLabel(mapping.SourceFolderLabel, 200) || mapping.DestinationFolderID == "" || strings.TrimSpace(mapping.DestinationFolderID) != mapping.DestinationFolderID {
			return nil, fmt.Errorf("folder mapping has an invalid source label or destination folder ID")
		}
		if norm.NFC.String(mapping.SourceFolderLabel) != mapping.SourceFolderLabel {
			return nil, fmt.Errorf("folder mapping source labels must use NFC normalization")
		}
		if _, duplicate := seen[mapping.SourceFolderLabel]; duplicate {
			return nil, fmt.Errorf("folder mapping repeats source label %q", mapping.SourceFolderLabel)
		}
		seen[mapping.SourceFolderLabel] = struct{}{}
	}
	return input.Mappings, nil
}

func dataImportFolderMappingsFingerprint(mappings []dataImportApplyFolderMapping) (string, error) {
	canonical := append([]dataImportApplyFolderMapping(nil), mappings...)
	sort.Slice(canonical, func(i, j int) bool {
		if canonical[i].SourceFolderLabel == canonical[j].SourceFolderLabel {
			return canonical[i].DestinationFolderID < canonical[j].DestinationFolderID
		}
		return canonical[i].SourceFolderLabel < canonical[j].SourceFolderLabel
	})
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("encode canonical folder mappings: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func validateDataImportFolderMappingCoverage(root *os.Root, manifest dataPackageManifest, mappings []dataImportApplyFolderMapping) error {
	packageLabels := make(map[string]struct{})
	if err := scanPackageRecordsForApply(root, manifest, func(record dataImportApplyRecord) error {
		if record.Kind != "location" {
			return nil
		}
		var location struct {
			FolderLabel string `json:"folder_label"`
		}
		if err := json.Unmarshal(record.Payload, &location); err != nil || !validPortableLabel(location.FolderLabel, 200) {
			return fmt.Errorf("location record %d has an invalid folder label", record.RecordSequence)
		}
		packageLabels[location.FolderLabel] = struct{}{}
		return nil
	}); err != nil {
		return err
	}
	provided := make(map[string]struct{}, len(mappings))
	for _, mapping := range mappings {
		if _, exists := packageLabels[mapping.SourceFolderLabel]; !exists {
			return fmt.Errorf("folder mapping source label %q does not appear in package locations", mapping.SourceFolderLabel)
		}
		provided[mapping.SourceFolderLabel] = struct{}{}
	}
	for label := range packageLabels {
		if _, exists := provided[label]; !exists {
			return fmt.Errorf("package source folder %q needs an explicit destination in --folder-mappings", label)
		}
	}
	return nil
}

func linkPhotoDataImportAsset(client photoExportHTTPDoer, endpoint string, item dataImportApplyAssetState, lease dataImportApplyLease, fingerprint string) (string, error) {
	linkEndpoint := endpoint + "/" + url.PathEscape(fmt.Sprintf("%d", item.AssetSequence)) + "/link"
	input := map[string]string{"lease_token": lease.LeaseToken, "package_fingerprint": fingerprint}
	var response struct {
		Item dataImportApplyAssetState `json:"item"`
	}
	if err := dataImportApplyJSON(client, http.MethodPost, linkEndpoint, input, &response); err != nil {
		return "", err
	}
	if response.Item.AssetSequence != item.AssetSequence || response.Item.AssetKey != item.AssetKey || response.Item.State != "already_present" || response.Item.DestinationAssetID == "" {
		return "", fmt.Errorf("package apply API returned an invalid existing-asset link")
	}
	return response.Item.DestinationAssetID, nil
}

func uploadPhotoDataImportOriginal(client photoExportHTTPDoer, collectionURL string, root *os.Root, asset dataPackageAsset, sequence int, lease dataImportApplyLease, fingerprint string) (string, error) {
	localPath := "photos/" + asset.SHA256 + "." + photoExportExtension(asset.Format)
	info, err := root.Lstat(localPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != asset.SizeBytes {
		return "", fmt.Errorf("package original changed or is not a regular file: %s", localPath)
	}
	file, err := root.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("open package original: %w", err)
	}
	defer file.Close()
	digest := sha256.New()
	read, err := io.Copy(digest, io.LimitReader(file, asset.SizeBytes+1))
	if err != nil || read != asset.SizeBytes || hex.EncodeToString(digest.Sum(nil)) != asset.SHA256 {
		return "", fmt.Errorf("package original failed immediate size/SHA-256 verification")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("rewind package original: %w", err)
	}
	reader, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	go func() {
		defer writer.Close()
		defer multipartWriter.Close()
		for name, value := range map[string]string{
			"data_import_run_id":  lease.Run.ID,
			"package_fingerprint": fingerprint,
			"asset_sequence":      fmt.Sprintf("%d", sequence),
			"asset_key":           asset.AssetKey,
			"lease_token":         lease.LeaseToken,
		} {
			if err := multipartWriter.WriteField(name, value); err != nil {
				_ = writer.CloseWithError(err)
				return
			}
		}
		part, err := multipartWriter.CreateFormFile("file", filepath.Base(localPath))
		if err != nil {
			_ = writer.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = writer.CloseWithError(err)
		}
	}()
	endpoint := strings.TrimRight(collectionURL, "/") + "/import"
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, reader)
	if err != nil {
		_ = reader.CloseWithError(err)
		return "", err
	}
	request.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	response, err := client.Do(request)
	if err != nil {
		_ = reader.CloseWithError(err)
		return "", fmt.Errorf("send package original: %w", err)
	}
	defer response.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if readErr != nil {
		return "", readErr
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", &dataImportApplyHTTPError{Status: response.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	var result struct {
		Asset struct {
			ID        string `json:"id"`
			SHA256    string `json:"sha256"`
			SizeBytes int64  `json:"size_bytes"`
		} `json:"asset"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Asset.ID == "" || result.Asset.SHA256 != asset.SHA256 || result.Asset.SizeBytes != asset.SizeBytes {
		return "", fmt.Errorf("photo import endpoint returned an asset that does not match the package identity")
	}
	return result.Asset.ID, nil
}

func validDataPackageAssetFormat(format string) bool {
	switch format {
	case "jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp":
		return true
	default:
		return false
	}
}

func validatePhotoDataImportPreviewReport(reportPath, destinationID, sourceRunID, folderMappingsFingerprint string) error {
	info, err := os.Lstat(reportPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("--preview-report must be an existing regular JSONL file")
	}
	file, err := os.Open(reportPath)
	if err != nil {
		return fmt.Errorf("open preflight report: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	line := 0
	headerOK, summaryOK := false, false
	for scanner.Scan() {
		line++
		if !json.Valid(scanner.Bytes()) {
			return fmt.Errorf("preflight report line %d is invalid", line)
		}
		var row dataImportPreviewReportRow
		if line == 1 {
			decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&row) != nil {
				return fmt.Errorf("preflight report header is invalid")
			}
			var trailing any
			if decoder.Decode(&trailing) != io.EOF {
				return fmt.Errorf("preflight report header has trailing data")
			}
			headerOK = row.Type == "preview" && row.FormatVersion == 1 && row.DestinationLibraryID == destinationID && row.SourceRunID == sourceRunID && row.FolderMappingsFingerprint == folderMappingsFingerprint
		}
		var kind struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(scanner.Bytes(), &kind)
		if kind.Type == "summary" {
			decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&row) != nil {
				return fmt.Errorf("preflight report summary is invalid")
			}
			if summaryOK || !row.Complete || row.DestinationLibraryID != "" {
				return fmt.Errorf("preflight report has an invalid or duplicate summary")
			}
			summaryOK = true
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read preflight report: %w", err)
	}
	if !headerOK || !summaryOK {
		return fmt.Errorf("preflight report is incomplete or does not target collection %s", destinationID)
	}
	return nil
}

func photoDataImportPackageFingerprint(root *os.Root, manifest dataPackageManifest) (string, error) {
	names := []string{"manifest.json", manifest.AssetsFile, manifest.CatalogRecordsFile, manifest.ConfigurationFile}
	hash := sha256.New()
	for _, name := range names {
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("package component %s is not a regular file", name)
		}
		file, err := root.Open(name)
		if err != nil {
			return "", fmt.Errorf("open package component %s: %w", name, err)
		}
		if _, err := io.WriteString(hash, name+"\x00"); err != nil {
			_ = file.Close()
			return "", err
		}
		if _, err := io.Copy(hash, file); err != nil {
			_ = file.Close()
			return "", fmt.Errorf("fingerprint package component %s: %w", name, err)
		}
		if err := file.Close(); err != nil {
			return "", fmt.Errorf("close package component %s: %w", name, err)
		}
		if _, err := hash.Write([]byte{0}); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func scanPackageRecordsForApply(root *os.Root, manifest dataPackageManifest, visit func(dataImportApplyRecord) error) error {
	file, err := root.Open(manifest.CatalogRecordsFile)
	if err != nil {
		return fmt.Errorf("open package catalog records: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	sequence := 0
	for scanner.Scan() {
		sequence++
		var record dataPackageRecord
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&record) != nil {
			return fmt.Errorf("decode package record %d for apply", sequence)
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			return fmt.Errorf("package record %d has trailing data", sequence)
		}
		if err := visit(dataImportApplyRecord{RecordSequence: sequence, AssetKey: record.AssetKey, Kind: record.Kind, Payload: record.Payload}); err != nil {
			return fmt.Errorf("apply package record %d: %w", sequence, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read package catalog records for apply: %w", err)
	}
	if sequence != manifest.CatalogRecordCount {
		return fmt.Errorf("package manifest declares %d records but apply scan found %d", manifest.CatalogRecordCount, sequence)
	}
	return nil
}

func (h *handlers) startOrResumePhotoDataImport(client photoExportHTTPDoer, collectionURL string, create dataImportApplyCreateRequest, resumeRequested bool, runID, fingerprint string, assetCount, recordCount int, destinationFolderID, reviewPolicy, overridePolicy string) (dataImportApplyLease, error) {
	runEndpoint := collectionURL + "/data-import-runs"
	if resumeRequested {
		getEndpoint := runEndpoint + "/" + url.PathEscape(runID)
		var existing dataImportApplyRunResponse
		getErr := dataImportApplyJSON(client, http.MethodGet, getEndpoint, nil, &existing)
		if getErr == nil {
			if err := validatePhotoDataImportApplyRun(existing.Run, runID, fingerprint, assetCount, recordCount, destinationFolderID); err != nil {
				return dataImportApplyLease{}, err
			}
			if existing.Run.Status != "running" {
				return dataImportApplyLease{}, fmt.Errorf("package apply run %s is %s", runID, existing.Run.Status)
			}
			if reviewPolicy != "" && reviewPolicy != existing.Run.ReviewConflictPolicy || overridePolicy != "" && overridePolicy != existing.Run.OverrideConflictPolicy {
				return dataImportApplyLease{}, fmt.Errorf("requested conflict choices do not match the stored run")
			}
			resumeEndpoint := getEndpoint + "/resume"
			var lease dataImportApplyLease
			if err := dataImportApplyJSON(client, http.MethodPost, resumeEndpoint, nil, &lease); err != nil {
				return dataImportApplyLease{}, fmt.Errorf("resume package apply run: %w", err)
			}
			return lease, nil
		}
		var httpErr *dataImportApplyHTTPError
		if !errors.As(getErr, &httpErr) || httpErr.Status != http.StatusNotFound {
			return dataImportApplyLease{}, getErr
		}
		if reviewPolicy == "" || overridePolicy == "" {
			return dataImportApplyLease{}, fmt.Errorf("new runs require --review-conflicts and --override-conflicts choices")
		}
	} else if reviewPolicy == "" || overridePolicy == "" {
		return dataImportApplyLease{}, fmt.Errorf("new runs require --review-conflicts and --override-conflicts choices")
	}
	var lease dataImportApplyLease
	if err := dataImportApplyJSON(client, http.MethodPost, runEndpoint, create, &lease); err != nil {
		return dataImportApplyLease{}, err
	}
	if err := validatePhotoDataImportApplyRun(lease.Run, runID, fingerprint, assetCount, recordCount, destinationFolderID); err != nil {
		return dataImportApplyLease{}, err
	}
	return lease, nil
}

func validatePhotoDataImportApplyRun(run dataImportApplyRun, runID, fingerprint string, assetCount, recordCount int, destinationFolderID string) error {
	if run.ID != runID || run.FormatVersion != 2 || run.PackageFingerprint != fingerprint || run.DestinationFolderID != destinationFolderID || run.ExpectedAssetCount != assetCount || run.ExpectedRecordCount != recordCount {
		return fmt.Errorf("stored package apply run does not match the selected package")
	}
	return nil
}

func dataImportApplyJSON(client photoExportHTTPDoer, method, endpoint string, input, target any) error {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(context.Background(), method, endpoint, body)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request package apply API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return &dataImportApplyHTTPError{Status: response.StatusCode, Body: strings.TrimSpace(string(message))}
	}
	if response.StatusCode == http.StatusNoContent || target == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode package apply API response: %w", err)
	}
	return nil
}

func pathIsInside(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func newPhotoDataImportRunID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}
