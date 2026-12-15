package library

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
	"golang.org/x/text/unicode/norm"
)

const photoImportPreviewBatchSize = 200

type dataPackageManifest struct {
	Format             string `json:"format"`
	FormatVersion      int    `json:"format_version"`
	RunID              string `json:"run_id"`
	AssetCount         int    `json:"asset_count"`
	AssetsFile         string `json:"assets_file"`
	CatalogRecordCount int    `json:"catalog_record_count"`
	CatalogRecordsFile string `json:"catalog_records_file"`
	ConfigurationFile  string `json:"configuration_file"`
	PackageComplete    bool   `json:"package_complete"`
}

type dataPackageAsset struct {
	AssetKey       string          `json:"asset_key"`
	SHA256         string          `json:"sha256"`
	SizeBytes      int64           `json:"size_bytes"`
	Format         string          `json:"format"`
	MediaKind      string          `json:"media_kind"`
	MediaType      string          `json:"media_type"`
	Width          int             `json:"width"`
	Height         int             `json:"height"`
	Orientation    int             `json:"orientation"`
	Metadata       json.RawMessage `json:"metadata"`
	CaptureTimeUTC string          `json:"capture_time_utc"`
	ImportedAt     time.Time       `json:"imported_at"`
	LifecycleState string          `json:"lifecycle_state"`
}

type dataImportPreviewItem struct {
	AssetKey    string `json:"asset_key"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	LocalStatus string `json:"local_status"`
}

type dataImportPreviewResult struct {
	AssetKey      string `json:"asset_key"`
	Outcome       string `json:"outcome"`
	DestinationID string `json:"destination_asset_id,omitempty"`
}

type dataImportPreviewResponse struct {
	DestinationObservation string                          `json:"destination_observation"`
	LocalVerification      string                          `json:"local_verification"`
	ApplySupported         bool                            `json:"apply_supported"`
	Items                  []dataImportPreviewResult       `json:"items"`
	References             []dataImportReferenceResult     `json:"references"`
	Configuration          []dataImportConfigurationResult `json:"configuration"`
	AuthoredValues         []dataImportAuthoredValueResult `json:"authored_values"`
}

type dataImportAuthoredValue struct {
	RecordSequence   int                      `json:"record_sequence"`
	AssetKey         string                   `json:"asset_key"`
	Kind             string                   `json:"kind"`
	Review           *dataImportReviewValue   `json:"review,omitempty"`
	CategoryOverride *dataImportOverrideValue `json:"category_override,omitempty"`
}

type dataImportReviewValue struct {
	Rating      int    `json:"rating"`
	Favorite    bool   `json:"favorite"`
	ReviewState string `json:"review_state"`
	Note        string `json:"note"`
}

type dataImportOverrideValue struct {
	OverrideSet bool     `json:"override_set"`
	Categories  []string `json:"categories"`
}

type dataImportAuthoredValueResult struct {
	RecordSequence   int      `json:"record_sequence"`
	AssetKey         string   `json:"asset_key"`
	Kind             string   `json:"kind"`
	Outcome          string   `json:"outcome"`
	AvailableChoices []string `json:"available_choices,omitempty"`
}

type dataImportConfigurationResult struct {
	Section string `json:"section"`
	Key     string `json:"key"`
	Outcome string `json:"outcome"`
}

type dataImportReference struct {
	RecordSequence      int    `json:"record_sequence"`
	AssetKey            string `json:"asset_key"`
	RecordKind          string `json:"record_kind"`
	ReferenceKind       string `json:"reference_kind"`
	Label               string `json:"label"`
	SubjectKind         string `json:"subject_kind,omitempty"`
	SourceArchived      bool   `json:"source_archived,omitempty"`
	DestinationFolderID string `json:"destination_folder_id,omitempty"`
}

type dataImportReferenceResult struct {
	RecordSequence      int    `json:"record_sequence"`
	AssetKey            string `json:"asset_key"`
	RecordKind          string `json:"record_kind"`
	ReferenceKind       string `json:"reference_kind"`
	Label               string `json:"label"`
	Outcome             string `json:"outcome"`
	DestinationState    string `json:"destination_state,omitempty"`
	DestinationFolderID string `json:"destination_folder_id,omitempty"`
}

type dataPackageRecord struct {
	AssetKey string          `json:"asset_key"`
	Kind     string          `json:"kind"`
	Payload  json.RawMessage `json:"payload"`
}

type dataImportRelationshipReport struct {
	Type                      string   `json:"type"`
	RecordSequence            int      `json:"record_sequence"`
	AssetKey                  string   `json:"asset_key"`
	RecordKind                string   `json:"record_kind"`
	Outcome                   string   `json:"outcome"`
	FailureCode               string   `json:"failure_code,omitempty"`
	ReferenceKind             string   `json:"reference_kind,omitempty"`
	ReferenceLabel            string   `json:"reference_label,omitempty"`
	ReferenceOutcome          string   `json:"reference_outcome,omitempty"`
	DestinationState          string   `json:"destination_state,omitempty"`
	MappedDestinationFolderID string   `json:"mapped_destination_folder_id,omitempty"`
	DestinationObservation    string   `json:"destination_observation,omitempty"`
	AvailableChoices          []string `json:"available_choices,omitempty"`
}

type dataImportPreviewReportRow struct {
	Type                      string         `json:"type"`
	FormatVersion             int            `json:"format_version,omitempty"`
	FolderMappingsFingerprint string         `json:"folder_mappings_fingerprint,omitempty"`
	DestinationLibraryID      string         `json:"destination_library_id,omitempty"`
	SourceRunID               string         `json:"source_run_id,omitempty"`
	AssetKey                  string         `json:"asset_key,omitempty"`
	LocalStatus               string         `json:"local_status,omitempty"`
	Outcome                   string         `json:"outcome,omitempty"`
	DestinationAssetID        string         `json:"destination_asset_id,omitempty"`
	Complete                  bool           `json:"complete,omitempty"`
	AssetCount                int            `json:"asset_count,omitempty"`
	RelationshipRecordCount   int            `json:"relationship_record_count,omitempty"`
	ReferenceCount            int            `json:"reference_count,omitempty"`
	OutcomeCounts             map[string]int `json:"outcome_counts,omitempty"`
	RelationshipCounts        map[string]int `json:"relationship_outcome_counts,omitempty"`
	DestinationObservation    string         `json:"destination_observation,omitempty"`
	Section                   string         `json:"section,omitempty"`
	Key                       string         `json:"key,omitempty"`
	AvailableChoices          []string       `json:"available_choices,omitempty"`
	ApplySupported            bool           `json:"apply_supported"`
}

func (h *handlers) dataImportPreview(ctx cliapp.RunContext) error {
	packagePath := strings.TrimSpace(ctx.Flag("package"))
	folderMappingsPath := strings.TrimSpace(ctx.Flag("folder-mappings"))
	reportPath := strings.TrimSpace(ctx.Flag("report"))
	destinationID := strings.TrimSpace(ctx.Positional("library-id"))
	if packagePath == "" || reportPath == "" || destinationID == "" {
		return fmt.Errorf("library-id, --package, and --report are required")
	}
	absolutePackage, err := filepath.Abs(packagePath)
	if err != nil {
		return fmt.Errorf("resolve package directory: %w", err)
	}
	absoluteReport, err := filepath.Abs(reportPath)
	if err != nil {
		return fmt.Errorf("resolve report path: %w", err)
	}
	if relative, err := filepath.Rel(absolutePackage, absoluteReport); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("--report must be outside the exported package directory")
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
	if err := validateDataImportFolderMappingCoverage(root, manifest, folderMappings); err != nil {
		return err
	}
	folderMappingsFingerprint, err := dataImportFolderMappingsFingerprint(folderMappings)
	if err != nil {
		return err
	}
	configuration, err := validateDataPackageParts(root, manifest)
	if err != nil {
		return err
	}

	report, err := os.OpenFile(absoluteReport, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create preview report (existing files are not overwritten): %w", err)
	}
	complete := false
	defer func() {
		_ = report.Close()
		if !complete {
			_ = os.Remove(absoluteReport)
		}
	}()
	writer := bufio.NewWriter(report)
	if err := writeImportPreviewLine(writer, dataImportPreviewReportRow{Type: "preview", FormatVersion: 1, DestinationLibraryID: destinationID, SourceRunID: manifest.RunID, FolderMappingsFingerprint: folderMappingsFingerprint, ApplySupported: false}); err != nil {
		return err
	}
	client, baseURL := cliapp.NewConnectHTTPClient(h.core)
	endpoint := strings.TrimRight(baseURL, "/") + "/api/v1/library/libraries/" + url.PathEscape(destinationID) + "/data-import-preview"
	var configResponse dataImportPreviewResponse
	if err := dataImportPreviewPost(client, endpoint, nil, nil, configuration, nil, &configResponse); err != nil {
		return err
	}
	if configResponse.ApplySupported || configResponse.LocalVerification != "client_reported" || configResponse.DestinationObservation != "best_effort_during_preview" {
		return fmt.Errorf("preview API returned an invalid configuration response contract")
	}
	for _, result := range configResponse.Configuration {
		if result.Section == "" || result.Key == "" || result.Outcome == "" {
			return fmt.Errorf("preview API returned an invalid configuration result")
		}
		if err := writeImportPreviewLine(writer, dataImportPreviewReportRow{Type: "configuration", Section: result.Section, Key: result.Key, Outcome: result.Outcome, DestinationObservation: configResponse.DestinationObservation, ApplySupported: false}); err != nil {
			return err
		}
	}
	counts := map[string]int{}
	relationshipCounts := map[string]int{}
	relationshipRecordCount := 0
	referenceCount := 0
	assetCount := 0
	seen := make(map[string]struct{})
	batch := make([]dataImportPreviewItem, 0, photoImportPreviewBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		var response dataImportPreviewResponse
		if err := dataImportPreviewPost(client, endpoint, batch, nil, nil, nil, &response); err != nil {
			return err
		}
		if response.ApplySupported || response.LocalVerification != "client_reported" || response.DestinationObservation != "best_effort_during_preview" || len(response.Items) != len(batch) {
			return fmt.Errorf("preview API returned an invalid response contract")
		}
		for i, result := range response.Items {
			if result.AssetKey != batch[i].AssetKey || result.Outcome == "" {
				return fmt.Errorf("preview API response does not match the submitted batch")
			}
			counts[result.Outcome]++
			if err := writeImportPreviewLine(writer, dataImportPreviewReportRow{Type: "asset", AssetKey: result.AssetKey, LocalStatus: batch[i].LocalStatus, Outcome: result.Outcome, DestinationAssetID: result.DestinationID, DestinationObservation: response.DestinationObservation, ApplySupported: false}); err != nil {
				return err
			}
		}
		batch = batch[:0]
		return nil
	}
	if err := scanDataPackageAssets(root, manifest, func(asset dataPackageAsset) error {
		if _, duplicate := seen[asset.SHA256]; duplicate {
			batch = append(batch, dataImportPreviewItem{AssetKey: asset.AssetKey, SHA256: asset.SHA256, SizeBytes: asset.SizeBytes, LocalStatus: "duplicate"})
		} else {
			seen[asset.SHA256] = struct{}{}
			localStatus, err := verifyPackageOriginal(root, asset)
			if err != nil {
				return err
			}
			batch = append(batch, dataImportPreviewItem{AssetKey: asset.AssetKey, SHA256: asset.SHA256, SizeBytes: asset.SizeBytes, LocalStatus: localStatus})
		}
		assetCount++
		if len(batch) == photoImportPreviewBatchSize {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	if assetCount != manifest.AssetCount {
		return fmt.Errorf("package manifest declares %d assets but assets.jsonl contains %d", manifest.AssetCount, assetCount)
	}
	if assetCount == 0 {
		var response dataImportPreviewResponse
		if err := dataImportPreviewPost(client, endpoint, []dataImportPreviewItem{}, nil, nil, nil, &response); err != nil {
			return err
		}
		if response.ApplySupported || response.LocalVerification != "client_reported" || response.DestinationObservation != "best_effort_during_preview" || len(response.Items) != 0 {
			return fmt.Errorf("preview API returned an invalid response contract")
		}
	}
	if err := flush(); err != nil {
		return err
	}
	type pendingRelationship struct {
		row           dataImportRelationshipReport
		reference     *dataImportReference
		authoredValue *dataImportAuthoredValue
	}
	var pending []pendingRelationship
	mappingBySourceLabel := make(map[string]string, len(folderMappings))
	for _, mapping := range folderMappings {
		mappingBySourceLabel[mapping.SourceFolderLabel] = mapping.DestinationFolderID
	}
	flushReferences := func() error {
		if len(pending) == 0 {
			return nil
		}
		references := make([]dataImportReference, 0, len(pending))
		authoredValues := make([]dataImportAuthoredValue, 0, len(pending))
		for i := range pending {
			if pending[i].reference != nil {
				references = append(references, *pending[i].reference)
			}
			if pending[i].authoredValue != nil {
				authoredValues = append(authoredValues, *pending[i].authoredValue)
			}
		}
		var response dataImportPreviewResponse
		if err := dataImportPreviewPost(client, endpoint, nil, references, nil, authoredValues, &response); err != nil {
			return err
		}
		if response.ApplySupported || response.LocalVerification != "client_reported" || response.DestinationObservation != "best_effort_during_preview" || len(response.Items) != 0 || len(response.References) != len(references) || len(response.AuthoredValues) != len(authoredValues) {
			return fmt.Errorf("preview API returned an invalid relationship response contract")
		}
		referenceIndex, authoredValueIndex := 0, 0
		for i := range pending {
			row := pending[i].row
			if pending[i].reference != nil {
				result := response.References[referenceIndex]
				reference := *pending[i].reference
				referenceIndex++
				if result.RecordSequence != reference.RecordSequence || result.AssetKey != reference.AssetKey || result.RecordKind != reference.RecordKind || result.ReferenceKind != reference.ReferenceKind || result.Label != reference.Label || result.DestinationFolderID != reference.DestinationFolderID || result.Outcome == "" {
					return fmt.Errorf("preview API relationship response does not match the submitted reference")
				}
				row.ReferenceKind, row.ReferenceLabel, row.ReferenceOutcome, row.DestinationState, row.DestinationObservation = result.ReferenceKind, result.Label, result.Outcome, result.DestinationState, response.DestinationObservation
				if result.DestinationFolderID != "" {
					row.MappedDestinationFolderID = result.DestinationFolderID
				}
				if row.Outcome == "preflight_valid" {
					switch result.Outcome {
					case "missing_reference":
						row.Outcome = "unresolved_reference"
					case "will_create_on_apply":
						row.Outcome = "will_create_reference"
					case "destination_conflict":
						row.Outcome = "destination_conflict"
					case "unsupported_reference":
						row.Outcome = "invalid_reference"
					}
				}
			} else if pending[i].authoredValue != nil {
				result := response.AuthoredValues[authoredValueIndex]
				value := *pending[i].authoredValue
				authoredValueIndex++
				if result.RecordSequence != value.RecordSequence || result.AssetKey != value.AssetKey || result.Kind != value.Kind || result.Outcome == "" {
					return fmt.Errorf("preview API authored-value response does not match the submitted record")
				}
				row.Outcome, row.AvailableChoices, row.DestinationObservation = result.Outcome, result.AvailableChoices, response.DestinationObservation
			}
			relationshipCounts[row.Outcome]++
			if err := writeImportPreviewLine(writer, row); err != nil {
				return err
			}
		}
		pending = pending[:0]
		return nil
	}
	if err := scanDataPackageRelationships(root, manifest, seen, func(row dataImportRelationshipReport, references []dataImportReference, authoredValue *dataImportAuthoredValue) error {
		relationshipRecordCount++
		referenceCount += len(references)
		if (len(references) == 0 && authoredValue == nil) || row.Outcome == "invalid_record" || row.Outcome == "missing_asset" || row.Outcome == "unsupported_kind" {
			relationshipCounts[row.Outcome]++
			return writeImportPreviewLine(writer, row)
		}
		for _, reference := range references {
			if len(pending) == photoImportPreviewBatchSize {
				if err := flushReferences(); err != nil {
					return err
				}
			}
			referenceCopy := reference
			if referenceCopy.ReferenceKind == "folder" {
				referenceCopy.DestinationFolderID = mappingBySourceLabel[referenceCopy.Label]
			}
			pending = append(pending, pendingRelationship{row: row, reference: &referenceCopy})
		}
		if authoredValue != nil {
			if len(pending) == photoImportPreviewBatchSize {
				if err := flushReferences(); err != nil {
					return err
				}
			}
			pending = append(pending, pendingRelationship{row: row, authoredValue: authoredValue})
		}
		if len(pending) == photoImportPreviewBatchSize {
			return flushReferences()
		}
		return nil
	}); err != nil {
		return err
	}
	if err := flushReferences(); err != nil {
		return err
	}
	if err := writeImportPreviewLine(writer, dataImportPreviewReportRow{Type: "summary", Complete: true, AssetCount: assetCount, RelationshipRecordCount: relationshipRecordCount, ReferenceCount: referenceCount, OutcomeCounts: counts, RelationshipCounts: relationshipCounts, ApplySupported: false}); err != nil {
		return err
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("write preview report: %w", err)
	}
	if err := report.Sync(); err != nil {
		return fmt.Errorf("sync preview report: %w", err)
	}
	if err := report.Close(); err != nil {
		return fmt.Errorf("close preview report: %w", err)
	}
	complete = true
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Reviewed %d package assets against collection %s; wrote owner-review report to %s (no import or relationship changes were applied)", assetCount, destinationID, absoluteReport)}})
}

func readDataPackageManifest(root *os.Root) (dataPackageManifest, error) {
	file, err := root.Open("manifest.json")
	if err != nil {
		return dataPackageManifest{}, fmt.Errorf("open package manifest: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= 0 || info.Size() > 1<<20 {
		return dataPackageManifest{}, fmt.Errorf("package manifest is missing or exceeds 1 MiB")
	}
	var manifest dataPackageManifest
	decoder := json.NewDecoder(io.LimitReader(file, (1<<20)+1))
	if err := decoder.Decode(&manifest); err != nil {
		return dataPackageManifest{}, fmt.Errorf("decode package manifest: %w", err)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return dataPackageManifest{}, fmt.Errorf("package manifest contains trailing data")
	}
	return manifest, nil
}

func validateDataPackageParts(root *os.Root, manifest dataPackageManifest) (json.RawMessage, error) {
	config, err := root.Open(manifest.ConfigurationFile)
	if err != nil {
		return nil, fmt.Errorf("open package configuration: %w", err)
	}
	configInfo, statErr := config.Stat()
	configBytes, readErr := io.ReadAll(io.LimitReader(config, (8<<20)+1))
	_ = config.Close()
	if statErr != nil || readErr != nil || configInfo.Size() <= 0 || configInfo.Size() > 8<<20 || !json.Valid(configBytes) {
		return nil, fmt.Errorf("package configuration is unreadable or invalid")
	}
	file, err := root.Open(manifest.CatalogRecordsFile)
	if err != nil {
		return nil, fmt.Errorf("open package catalog records: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	count := 0
	for scanner.Scan() {
		if !json.Valid(scanner.Bytes()) {
			return nil, fmt.Errorf("catalog record line %d is invalid JSON", count+1)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read package catalog records: %w", err)
	}
	if count != manifest.CatalogRecordCount {
		return nil, fmt.Errorf("package manifest declares %d catalog records but file contains %d", manifest.CatalogRecordCount, count)
	}
	return json.RawMessage(configBytes), nil
}

func scanDataPackageAssets(root *os.Root, manifest dataPackageManifest, visit func(dataPackageAsset) error) error {
	file, err := root.Open(manifest.AssetsFile)
	if err != nil {
		return fmt.Errorf("open package asset inventory: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	line := 0
	for scanner.Scan() {
		line++
		var asset dataPackageAsset
		if err := json.Unmarshal(scanner.Bytes(), &asset); err != nil {
			return fmt.Errorf("decode package asset line %d: %w", line, err)
		}
		digest, err := hex.DecodeString(asset.SHA256)
		if err != nil || len(digest) != sha256.Size || asset.SHA256 != strings.ToLower(asset.SHA256) || asset.AssetKey != "sha256:"+asset.SHA256 || asset.SizeBytes <= 0 || asset.SizeBytes > 64<<20 || !validPackageAssetState(asset) {
			return fmt.Errorf("package asset line %d has an invalid identity or size", line)
		}
		if err := visit(asset); err != nil {
			return fmt.Errorf("review package asset line %d: %w", line, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read package asset inventory: %w", err)
	}
	return nil
}

func validPackageAssetState(asset dataPackageAsset) bool {
	metadata := bytes.TrimSpace(asset.Metadata)
	var object map[string]json.RawMessage
	if json.Unmarshal(metadata, &object) != nil || object == nil {
		return false
	}
	return asset.MediaKind != "" && len(asset.MediaKind) <= 64 && len(asset.MediaType) <= 128 && asset.Width >= 0 && asset.Height >= 0 && asset.Width <= 100000 && asset.Height <= 100000 && asset.Orientation >= 0 && asset.Orientation <= 8 && validOptionalTimestamp(asset.CaptureTimeUTC) && !asset.ImportedAt.IsZero() && (asset.LifecycleState == "active" || asset.LifecycleState == "trash")
}

func scanDataPackageRelationships(root *os.Root, manifest dataPackageManifest, assets map[string]struct{}, visit func(dataImportRelationshipReport, []dataImportReference, *dataImportAuthoredValue) error) error {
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
		decodeErr := decoder.Decode(&record)
		var trailing any
		if decodeErr != nil || decoder.Decode(&trailing) != io.EOF {
			if err := visit(dataImportRelationshipReport{Type: "relationship", RecordSequence: sequence, Outcome: "invalid_record", FailureCode: "invalid_record_json"}, nil, nil); err != nil {
				return err
			}
			continue
		}
		row := dataImportRelationshipReport{Type: "relationship", RecordSequence: sequence, AssetKey: record.AssetKey, RecordKind: record.Kind, Outcome: "preflight_valid"}
		if !validPackageAssetKey(record.AssetKey) {
			row.Outcome, row.FailureCode = "invalid_record", "invalid_asset_key"
		} else if _, ok := assets[strings.TrimPrefix(record.AssetKey, "sha256:")]; !ok {
			row.Outcome, row.FailureCode = "missing_asset", "asset_key_not_in_manifest"
		} else {
			references, recognized, supported, failure := validatePortableRecord(record, sequence)
			switch {
			case !recognized:
				row.Outcome, row.FailureCode = "unsupported_kind", "unknown_record_kind"
			case failure != "":
				row.Outcome, row.FailureCode = "invalid_record", failure
			case !supported:
				row.Outcome = "unsupported_apply"
			default:
				row.Outcome = "preflight_valid"
			}
			var authoredValue *dataImportAuthoredValue
			if row.Outcome == "preflight_valid" {
				authoredValue = portableAuthoredValue(record, sequence)
			}
			if err := visit(row, references, authoredValue); err != nil {
				return err
			}
			continue
		}
		if err := visit(row, nil, nil); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read package catalog records: %w", err)
	}
	if sequence != manifest.CatalogRecordCount {
		return fmt.Errorf("package manifest declares %d catalog records but file contains %d", manifest.CatalogRecordCount, sequence)
	}
	return nil
}

func portableAuthoredValue(record dataPackageRecord, sequence int) *dataImportAuthoredValue {
	value := &dataImportAuthoredValue{RecordSequence: sequence, AssetKey: record.AssetKey, Kind: record.Kind}
	switch record.Kind {
	case "review":
		var review dataImportReviewValue
		if json.Unmarshal(record.Payload, &review) != nil {
			return nil
		}
		value.Review = &review
	case "category_override":
		var override dataImportOverrideValue
		if json.Unmarshal(record.Payload, &override) != nil {
			return nil
		}
		value.CategoryOverride = &override
	default:
		return nil
	}
	return value
}

func validPackageAssetKey(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	digest := strings.TrimPrefix(value, "sha256:")
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == sha256.Size && digest == strings.ToLower(digest)
}

func validatePortableRecord(record dataPackageRecord, sequence int) ([]dataImportReference, bool, bool, string) {
	fieldTypes := map[string]map[string]string{
		"location":             {"folder_label": "string", "folder_archived": "bool", "relative_path": "string", "source_modified_at": "string", "imported_at": "string"},
		"tag":                  {"label": "string", "normalized_label": "string", "assignment_source": "string", "confidence": "number", "model_id": "string", "review_state": "string", "created_at": "string", "removed_at": "nullable_string", "source_evidence_package_fingerprint": "string", "source_evidence_record_sequence": "integer"},
		"review":               {"rating": "integer", "favorite": "bool", "review_state": "string", "note": "string", "updated_at": "string"},
		"category_suggestion":  {"category": "string", "evidence_labels": "strings", "confidence": "number", "model_id": "string", "model_version": "string", "artifact_identity_status": "string", "artifact_id": "string", "artifact_revision": "string", "artifact_digest_kind": "string", "artifact_digest": "string", "review_state": "string", "created_at": "string", "source_evidence_package_fingerprint": "string", "source_evidence_record_sequence": "integer"},
		"category_override":    {"override_set": "bool", "categories": "strings", "updated_at": "string"},
		"subject":              {"kind": "string", "label": "string", "normalized_label": "string", "assigned_at": "string"},
		"face_region":          {"index": "integer", "x": "number", "y": "number", "width": "number", "height": "number", "confidence": "number", "detector_id": "string", "detector_revision": "string", "created_at": "string", "subject_kind": "string", "subject_label": "string", "subject_normalized_label": "string", "source_evidence_package_fingerprint": "string", "source_evidence_record_sequence": "integer"},
		"pet_region":           {"index": "integer", "x": "number", "y": "number", "width": "number", "height": "number", "label": "string", "confidence": "nullable_number", "model_id": "string", "model_version": "string", "created_at": "string", "subject_kind": "string", "subject_label": "string", "subject_normalized_label": "string", "source_evidence_package_fingerprint": "string", "source_evidence_record_sequence": "integer"},
		"album":                {"label": "string", "normalized_label": "string", "added_at": "string"},
		"asset_state_evidence": {"media_kind": "string", "media_type": "string", "format": "string", "width": "integer", "height": "integer", "orientation": "integer", "metadata": "object", "capture_time_utc": "string", "imported_at": "string", "lifecycle_state": "string", "source_evidence_package_fingerprint": "string", "source_evidence_record_sequence": "integer"},
	}
	types, recognized := fieldTypes[record.Kind]
	if !recognized {
		return nil, false, false, ""
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(record.Payload, &payload) != nil || payload == nil {
		return nil, true, false, "payload_not_object"
	}
	optionalFields := map[string]map[string]bool{
		"tag":                  {"source_evidence_package_fingerprint": true, "source_evidence_record_sequence": true},
		"face_region":          {"source_evidence_package_fingerprint": true, "source_evidence_record_sequence": true},
		"pet_region":           {"source_evidence_package_fingerprint": true, "source_evidence_record_sequence": true},
		"asset_state_evidence": {"source_evidence_package_fingerprint": true, "source_evidence_record_sequence": true},
		"category_suggestion": {
			"artifact_identity_status": true, "artifact_id": true, "artifact_revision": true,
			"artifact_digest_kind": true, "artifact_digest": true,
			"source_evidence_package_fingerprint": true, "source_evidence_record_sequence": true,
		},
	}
	optional := optionalFields[record.Kind]
	if len(payload) > len(types) || len(payload) < len(types)-len(optional) {
		return nil, true, false, "payload_fields_mismatch"
	}
	for name, kind := range types {
		raw, ok := payload[name]
		if !ok && optional[name] {
			continue
		}
		if !ok || !validPayloadField(raw, kind) {
			return nil, true, false, "payload_field_invalid"
		}
	}
	for name := range payload {
		if _, ok := types[name]; !ok {
			return nil, true, false, "payload_unknown_field"
		}
	}
	getString := func(name string) string { var value string; _ = json.Unmarshal(payload[name], &value); return value }
	getStrings := func(name string) []string {
		var value []string
		_ = json.Unmarshal(payload[name], &value)
		return value
	}
	getBool := func(name string) bool { var value bool; _ = json.Unmarshal(payload[name], &value); return value }
	getInt := func(name string) int { var value int; _ = json.Unmarshal(payload[name], &value); return value }
	getNumber := func(name string) float64 { var value float64; _ = json.Unmarshal(payload[name], &value); return value }
	refs := make([]dataImportReference, 0, 1)
	addRef := func(kind, label, subjectKind string, archived bool) {
		refs = append(refs, dataImportReference{RecordSequence: sequence, AssetKey: record.AssetKey, RecordKind: record.Kind, ReferenceKind: kind, Label: label, SubjectKind: subjectKind, SourceArchived: archived})
	}
	supported := true
	switch record.Kind {
	case "location":
		if !validPortableRelativePath(getString("relative_path")) || !validPortableLabel(getString("folder_label"), 200) || !validOptionalTimestamp(getString("source_modified_at")) || !validOptionalTimestamp(getString("imported_at")) {
			return nil, true, false, "location_invalid"
		}
		addRef("folder", getString("folder_label"), "", getBool("folder_archived"))
	case "tag":
		label := getString("label")
		normalized := norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(label))))
		if !validPortableLabel(label, 64) || getString("normalized_label") != normalized || (getString("assignment_source") != "user" && getString("assignment_source") != "model") || getNumber("confidence") < 0 || getNumber("confidence") > 1 || !validOptionalTimestamp(getString("created_at")) || !validOptionalTimestamp(getString("removed_at")) || (getString("review_state") != "suggested" && getString("review_state") != "accepted" && getString("review_state") != "rejected") {
			return nil, true, false, "tag_invalid"
		}
		addRef("tag", label, "", false)
		originFingerprint, originSequence := getString("source_evidence_package_fingerprint"), getInt("source_evidence_record_sequence")
		if (originFingerprint == "") != (originSequence == 0) || (originFingerprint != "" && (!validPackageFingerprint(originFingerprint) || originSequence < 1 || originSequence > 5_000_000)) {
			return nil, true, false, "tag_origin_invalid"
		}
	case "review":
		if getInt("rating") < 0 || getInt("rating") > 5 || (getString("review_state") != "unreviewed" && getString("review_state") != "keep" && getString("review_state") != "reject") || len([]rune(getString("note"))) > 2000 || !validOptionalTimestamp(getString("updated_at")) {
			return nil, true, false, "review_invalid"
		}
	case "category_suggestion":
		if !validPortableLabel(getString("category"), 64) || len(getStrings("evidence_labels")) > 32 || getNumber("confidence") < 0 || getNumber("confidence") > 1 || !validOptionalTimestamp(getString("created_at")) || (getString("review_state") != "suggested" && getString("review_state") != "accepted" && getString("review_state") != "rejected") {
			return nil, true, false, "category_suggestion_invalid"
		}
		artifactStatus := getString("artifact_identity_status")
		if artifactStatus != "" && artifactStatus != "verified" && artifactStatus != "unavailable" {
			return nil, true, false, "category_suggestion_artifact_invalid"
		}
		artifactFields := []string{"artifact_id", "artifact_revision", "artifact_digest_kind", "artifact_digest"}
		originFingerprint, originSequence := getString("source_evidence_package_fingerprint"), getInt("source_evidence_record_sequence")
		if (originFingerprint == "") != (originSequence == 0) {
			return nil, true, false, "category_suggestion_origin_invalid"
		}
		if originFingerprint != "" && (!validPackageFingerprint(originFingerprint) || originSequence < 1 || originSequence > 5_000_000) {
			return nil, true, false, "category_suggestion_origin_invalid"
		}
		if artifactStatus == "verified" {
			for _, field := range artifactFields {
				if strings.TrimSpace(getString(field)) == "" {
					return nil, true, false, "category_suggestion_artifact_invalid"
				}
			}
		} else {
			for _, field := range artifactFields {
				if getString(field) != "" {
					return nil, true, false, "category_suggestion_artifact_invalid"
				}
			}
		}
		addRef("category", getString("category"), "", false)
	case "category_override":
		if !getBool("override_set") || len(getStrings("categories")) > 10 || !validOptionalTimestamp(getString("updated_at")) {
			return nil, true, false, "category_override_invalid"
		}
		categorySeen := make(map[string]struct{}, len(getStrings("categories")))
		for _, category := range getStrings("categories") {
			if !validPortableLabel(category, 64) {
				return nil, true, false, "category_override_invalid"
			}
			if _, duplicate := categorySeen[category]; duplicate {
				return nil, true, false, "category_override_invalid"
			}
			categorySeen[category] = struct{}{}
		}
	case "subject":
		kind, label := getString("kind"), getString("label")
		normalized := norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(label))))
		if (kind != "person" && kind != "pet") || !validPortableLabel(label, 64) || getString("normalized_label") != normalized || !validOptionalTimestamp(getString("assigned_at")) {
			return nil, true, false, "subject_invalid"
		}
		addRef("subject", label, kind, false)
	case "face_region", "pet_region":
		index := getInt("index")
		x, y, width, height := getNumber("x"), getNumber("y"), getNumber("width"), getNumber("height")
		if index < 0 || x < 0 || y < 0 || width <= 0 || height <= 0 || x+width > 1.000001 || y+height > 1.000001 || (record.Kind == "face_region" && (getNumber("confidence") < 0 || getNumber("confidence") > 1)) || (record.Kind == "pet_region" && !validNullableConfidence(payload["confidence"])) || !validOptionalTimestamp(getString("created_at")) {
			return nil, true, false, "region_invalid"
		}
		kind, label := getString("subject_kind"), getString("subject_label")
		normalized := getString("subject_normalized_label")
		if (kind == "") != (label == "") || (kind != "" && kind != "person" && kind != "pet") || ((normalized == "") != (label == "")) || (label != "" && !validPortableLabel(label, 64)) {
			return nil, true, false, "region_subject_invalid"
		}
		originFingerprint, originSequence := getString("source_evidence_package_fingerprint"), getInt("source_evidence_record_sequence")
		if (originFingerprint == "") != (originSequence == 0) || (originFingerprint != "" && (!validPackageFingerprint(originFingerprint) || originSequence < 1 || originSequence > 5_000_000)) {
			return nil, true, false, "region_origin_invalid"
		}
	case "asset_state_evidence":
		originFingerprint, originSequence := getString("source_evidence_package_fingerprint"), getInt("source_evidence_record_sequence")
		if strings.TrimSpace(getString("media_kind")) == "" || len(getString("media_kind")) > 64 || len(getString("media_type")) > 128 || getString("format") == "" || len(getString("format")) > 16 || getInt("width") < 0 || getInt("height") < 0 || getInt("width") > 100000 || getInt("height") > 100000 || getInt("orientation") < 0 || getInt("orientation") > 8 || !validOptionalTimestamp(getString("capture_time_utc")) || !validOptionalTimestamp(getString("imported_at")) || getString("imported_at") == "" || (getString("lifecycle_state") != "active" && getString("lifecycle_state") != "trash") {
			return nil, true, false, "asset_state_evidence_invalid"
		}
		if (originFingerprint == "") != (originSequence == 0) || (originFingerprint != "" && (!validPackageFingerprint(originFingerprint) || originSequence < 1 || originSequence > 5_000_000)) {
			return nil, true, false, "asset_state_origin_invalid"
		}
	case "album":
		label := norm.NFC.String(strings.TrimSpace(getString("label")))
		normalized := norm.NFC.String(strings.ToLower(label))
		if !validPortableLabel(label, 64) || getString("normalized_label") != normalized || !validOptionalTimestamp(getString("added_at")) {
			return nil, true, false, "album_invalid"
		}
		addRef("album", getString("label"), "", false)
	}
	return refs, true, supported, ""
}

func validPackageFingerprint(value string) bool {
	digest, err := hex.DecodeString(value)
	return err == nil && len(digest) == sha256.Size && value == strings.ToLower(value)
}

func validPayloadField(raw json.RawMessage, kind string) bool {
	switch kind {
	case "string":
		var value string
		return json.Unmarshal(raw, &value) == nil
	case "bool":
		var value bool
		return json.Unmarshal(raw, &value) == nil
	case "integer":
		var value int
		return json.Unmarshal(raw, &value) == nil
	case "number":
		var value float64
		return json.Unmarshal(raw, &value) == nil && !math.IsNaN(value) && !math.IsInf(value, 0)
	case "nullable_number":
		if bytes.Equal(raw, []byte("null")) {
			return true
		}
		return validPayloadField(raw, "number")
	case "nullable_string":
		if bytes.Equal(raw, []byte("null")) {
			return true
		}
		return validPayloadField(raw, "string")
	case "strings":
		var values []string
		return json.Unmarshal(raw, &values) == nil
	case "object":
		var value map[string]json.RawMessage
		return json.Unmarshal(raw, &value) == nil && value != nil
	default:
		return false
	}
}

func validNullableConfidence(raw json.RawMessage) bool {
	if bytes.Equal(raw, []byte("null")) {
		return true
	}
	var value float64
	return json.Unmarshal(raw, &value) == nil && !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1
}

func validPortableRelativePath(value string) bool {
	if value == "" || strings.Contains(value, "\\") || strings.ContainsRune(value, '\x00') || strings.HasPrefix(value, "/") {
		return false
	}
	clean := path.Clean(value)
	return clean == value && clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}

func validPortableLabel(value string, maxRunes int) bool {
	return value != "" && value == strings.TrimSpace(value) && utf8.ValidString(value) && !strings.ContainsRune(value, '\x00') && len([]rune(value)) <= maxRunes
}

func validOptionalTimestamp(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

func verifyPackageOriginal(root *os.Root, asset dataPackageAsset) (string, error) {
	name := "photos/" + asset.SHA256 + "." + photoExportExtension(asset.Format)
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "unavailable", nil
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "unavailable", nil
	}
	if info.Size() != asset.SizeBytes {
		return "size_conflict", nil
	}
	file, err := root.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "missing", nil
		}
		return "unavailable", nil
	}
	defer file.Close()
	hash := sha256.New()
	read, err := io.Copy(hash, io.LimitReader(file, asset.SizeBytes+1))
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", name, err)
	}
	if read != asset.SizeBytes {
		return "size_conflict", nil
	}
	if hex.EncodeToString(hash.Sum(nil)) != asset.SHA256 {
		return "digest_conflict", nil
	}
	return "verified", nil
}

func writeImportPreviewLine(writer *bufio.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := writer.Write(append(encoded, '\n')); err != nil {
		return fmt.Errorf("write preview report: %w", err)
	}
	return nil
}

func dataImportPreviewPost(client photoExportHTTPDoer, endpoint string, items []dataImportPreviewItem, references []dataImportReference, configuration json.RawMessage, authoredValues []dataImportAuthoredValue, target any) error {
	if items == nil {
		items = []dataImportPreviewItem{}
	}
	if references == nil {
		references = []dataImportReference{}
	}
	input := map[string]any{"items": items, "references": references}
	if len(configuration) > 0 {
		input["configuration"] = configuration
	}
	if authoredValues == nil {
		authoredValues = []dataImportAuthoredValue{}
	}
	input["authored_values"] = authoredValues
	encoded, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request import preview: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		return fmt.Errorf("import preview failed (%d): %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode import preview response: %w", err)
	}
	return nil
}
