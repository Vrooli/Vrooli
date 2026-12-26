package library

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/vrooli/cli-core/cliapp"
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
	RelativePath   string          `json:"relative_path"`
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
	Private        bool            `json:"private,omitempty"`
}

type dataImportPreviewItem struct {
	Private     bool   `json:"-"`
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

type dataImportConfigurationResult struct {
	Section string `json:"section"`
	Key     string `json:"key"`
	Outcome string `json:"outcome"`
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
	PackageFingerprint        string         `json:"package_fingerprint,omitempty"`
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
	Private                   bool           `json:"private,omitempty"`
}

type dataImportPreviewResponse struct {
	DestinationObservation string                          `json:"destination_observation"`
	LocalVerification      string                          `json:"local_verification"`
	ApplySupported         bool                            `json:"apply_supported"`
	Items                  []dataImportPreviewResult       `json:"items"`
	Configuration          []dataImportConfigurationResult `json:"configuration"`
	Relationships          []dataImportRelationshipReport  `json:"relationships"`
}

func (h *handlers) dataImportPreview(ctx cliapp.RunContext) error {
	p, err := h.openPackage(ctx, false)
	if err != nil {
		return err
	}
	defer p.root.Close()
	report, err := p.report()
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			report.file.Close()
			os.Remove(p.reportPath)
		}
	}()
	header := dataImportPreviewReportRow{Type: "preview", FormatVersion: 1, DestinationLibraryID: p.destination, SourceRunID: p.manifest.RunID, FolderMappingsFingerprint: p.mappingHash, PackageFingerprint: p.fingerprint}
	if err = report.write(header); err != nil {
		return err
	}
	if err = p.verify(report); err != nil {
		return err
	}
	if err = report.sync(); err != nil {
		return err
	}
	if err = report.file.Close(); err != nil {
		return err
	}
	complete = true
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Reviewed %d photos for collection %s. Saved the preview to %s. No changes were made.", p.manifest.AssetCount, p.destination, p.reportPath)}})
}

// An apply repeats the read-only checks against the current destination. The
// report is a receipt of the owner's preview, never a substitute for validation.
func (p *packageTransfer) verify(report transferReport) error {
	summary := dataImportPreviewReportRow{Type: "summary", Complete: true, OutcomeCounts: map[string]int{}, RelationshipCounts: map[string]int{}}
	digests, err := p.checkAssets(report, &summary)
	if err != nil {
		return err
	}
	config, err := p.previewBatch(map[string]any{"configuration": p.config})
	if err != nil {
		return err
	}
	for _, row := range config.Configuration {
		if row.Section == "" || row.Key == "" || row.Outcome == "" {
			return fmt.Errorf("invalid configuration comparison")
		}
		if err = report.write(dataImportPreviewReportRow{Type: "configuration", Section: row.Section, Key: row.Key, Outcome: row.Outcome, DestinationObservation: config.DestinationObservation}); err != nil {
			return err
		}
	}
	err = p.batches(func(records []dataImportApplyRecord) error {
		return p.checkRelationships(records, digests, report, &summary)
	})
	if err != nil {
		return err
	}
	current, err := photoDataImportPackageFingerprint(p.root, p.manifest)
	if err != nil {
		return err
	}
	if current != p.fingerprint {
		return fmt.Errorf("package changed while it was being verified")
	}
	return report.write(summary)
}

func (p *packageTransfer) checkAssets(report transferReport, summary *dataImportPreviewReportRow) (map[string]bool, error) {
	seen := map[string]bool{}
	var batch []dataImportPreviewItem
	err := scanDataPackageAssets(p.root, p.manifest, func(asset dataPackageAsset) error {
		summary.AssetCount++
		status := "duplicate"
		if !seen[asset.AssetKey] {
			seen[asset.AssetKey] = true
			var err error
			status, err = verifyPackageOriginal(p.root, asset)
			if err != nil {
				return err
			}
		}
		if p.previewPath != "" {
			if !validDataPackageAssetFormat(asset.Format) {
				return fmt.Errorf("unsupported package format %q", asset.Format)
			}
			if status != "verified" {
				return fmt.Errorf("original %s is %s. No import started", asset.AssetKey, status)
			}
			return nil
		}
		batch = append(batch, dataImportPreviewItem{Private: asset.Private, AssetKey: asset.AssetKey, SHA256: asset.SHA256, SizeBytes: asset.SizeBytes, LocalStatus: status})
		if len(batch) < photoImportPreviewBatchSize {
			return nil
		}
		err := p.compareAssets(batch, report, summary)
		batch = batch[:0]
		return err
	})
	if err != nil {
		return nil, err
	}
	if summary.AssetCount != p.manifest.AssetCount {
		return nil, fmt.Errorf("package declares %d assets but contains %d", p.manifest.AssetCount, summary.AssetCount)
	}
	if len(batch) > 0 {
		err = p.compareAssets(batch, report, summary)
	}
	return seen, err
}
func (p *packageTransfer) compareAssets(batch []dataImportPreviewItem, report transferReport, summary *dataImportPreviewReportRow) error {
	response, err := p.previewBatch(map[string]any{"items": batch})
	if err != nil {
		return err
	}
	if len(response.Items) != len(batch) {
		return fmt.Errorf("preview item count does not match the request")
	}
	for i, result := range response.Items {
		if result.AssetKey != batch[i].AssetKey || result.Outcome == "" {
			return fmt.Errorf("preview result does not match photo %d", i+1)
		}
		summary.OutcomeCounts[result.Outcome]++
		if err = report.write(dataImportPreviewReportRow{Type: "asset", Private: batch[i].Private, AssetKey: result.AssetKey, LocalStatus: batch[i].LocalStatus, Outcome: result.Outcome, DestinationAssetID: result.DestinationID, DestinationObservation: response.DestinationObservation}); err != nil {
			return err
		}
	}
	return nil
}
func (p *packageTransfer) checkRelationships(records []dataImportApplyRecord, digests map[string]bool, report transferReport, summary *dataImportPreviewReportRow) error {
	response, err := p.previewBatch(map[string]any{"records": records, "folder_mappings": p.mappings})
	if err != nil {
		return err
	}
	if len(response.Relationships) != len(records) {
		return fmt.Errorf("expected %d catalog comparisons, received %d", len(records), len(response.Relationships))
	}
	for i, row := range response.Relationships {
		source := records[i]
		if row.RecordSequence != source.RecordSequence || row.AssetKey != source.AssetKey || row.RecordKind != source.Kind || row.Outcome == "" {
			return fmt.Errorf("preview response does not match record %d", source.RecordSequence)
		}
		row.Type, row.DestinationObservation = "relationship", response.DestinationObservation
		if !digests[row.AssetKey] {
			row.Outcome, row.FailureCode = "missing_asset", "asset_key_not_in_manifest"
		}
		if p.previewPath != "" && (row.Outcome == "missing_asset" || row.Outcome == "invalid_record") {
			return fmt.Errorf("record %d is %s (%s). No import started", row.RecordSequence, row.Outcome, row.FailureCode)
		}
		if row.ReferenceKind != "" {
			summary.ReferenceCount++
		}
		summary.RelationshipRecordCount++
		summary.RelationshipCounts[row.Outcome]++
		if err = report.write(row); err != nil {
			return err
		}
	}
	return nil
}

func writeImportPreviewLine(writer *bufio.Writer, value any) error {
	return json.NewEncoder(writer).Encode(value)
}
