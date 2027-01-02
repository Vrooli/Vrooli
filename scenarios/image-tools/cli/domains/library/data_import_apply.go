package library

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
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
	FolderMappings         []dataImportApplyFolderMapping `json:"folder_mappings,omitempty"`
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
	Private       bool   `json:"private,omitempty"`
}

type dataImportApplyAssetState struct {
	dataImportApplyAssetManifestItem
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

func (h *handlers) dataImportApply(ctx cliapp.RunContext) error {
	p, err := h.openPackage(ctx, true)
	if err != nil {
		return err
	}
	defer p.root.Close()
	request, resuming, err := p.request(ctx)
	if err != nil {
		return err
	}
	if err = p.verify(transferReport{}); err != nil {
		return err
	}
	report, err := p.report()
	if err != nil {
		return err
	}
	defer report.file.Close()
	if err = p.apply(request, resuming, report); err != nil {
		_ = report.sync()
		return fmt.Errorf("apply run %s (receipt %s): %w", request.RunID, p.reportPath, err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Completed %d catalog records in run %s. Review outcomes in %s.", request.ExpectedRecordCount, request.RunID, p.reportPath)}})
}

func (p *packageTransfer) request(ctx cliapp.RunContext) (dataImportApplyCreateRequest, bool, error) {
	input := dataImportApplyCreateRequest{
		RunID: strings.TrimSpace(ctx.Flag("run-id")), FormatVersion: p.manifest.FormatVersion, PackageFingerprint: p.fingerprint,
		DestinationFolderID: strings.TrimSpace(ctx.Flag("destination-folder-id")), ExpectedAssetCount: p.manifest.AssetCount,
		ExpectedRecordCount: p.manifest.CatalogRecordCount, ReviewConflictPolicy: strings.TrimSpace(ctx.Flag("review-conflicts")),
		OverrideConflictPolicy: strings.TrimSpace(ctx.Flag("override-conflicts")), FolderMappings: p.mappings,
	}
	resuming := input.RunID != ""
	if input.DestinationFolderID == "" {
		return input, false, fmt.Errorf("--destination-folder-id is required")
	}
	for _, choice := range []string{input.ReviewConflictPolicy, input.OverrideConflictPolicy} {
		if choice != "preserve" && choice != "replace" && !(resuming && choice == "") {
			return input, false, fmt.Errorf("choose preserve or replace for both --review-conflicts and --override-conflicts")
		}
	}
	if resuming {
		return input, true, nil
	}
	id, err := newOperationID()
	input.RunID = id
	return input, false, err
}

func (p *packageTransfer) apply(input dataImportApplyCreateRequest, resuming bool, report transferReport) error {
	row := dataImportApplyReportRow{Type: "apply", DestinationID: p.destination, DestinationFolderID: input.DestinationFolderID, SourceRunID: p.manifest.RunID, RunID: input.RunID, PackageFingerprint: p.fingerprint, ReviewPolicy: input.ReviewConflictPolicy, OverridePolicy: input.OverrideConflictPolicy, AssetCount: input.ExpectedAssetCount, RecordCount: input.ExpectedRecordCount, FolderMappingCount: len(p.mappings)}
	// Persist the caller-generated ID before the first mutation. Retain this
	// receipt even if the connection is lost while creating or resuming a run.
	if err := report.write(row); err != nil {
		return err
	}
	if err := report.sync(); err != nil {
		return err
	}
	lease, err := p.claimRun(input, resuming)
	if err != nil {
		return err
	}
	row.Type, row.ReviewPolicy, row.OverridePolicy = "run", lease.Run.ReviewConflictPolicy, lease.Run.OverrideConflictPolicy
	if err = report.write(row); err != nil {
		return err
	}
	if err = p.applyOriginals(lease, report); err != nil {
		return err
	}
	base := p.url + "/data-import-runs/" + url.PathEscape(lease.Run.ID)
	counts := map[string]int{}
	if err = p.batches(func(records []dataImportApplyRecord) error {
		batch := dataImportApplyRecordBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: p.fingerprint, Records: records}
		return p.applyRecords(base, lease.Run.ID, batch, counts, report)
	}); err != nil {
		return err
	}
	if err = dataImportApplyJSON(p.client, http.MethodPost, base+"/finish", map[string]string{"lease_token": lease.LeaseToken}, nil); err != nil {
		return err
	}
	row.Type, row.Complete, row.OutcomeCounts = "summary", true, counts
	if err = report.write(row); err != nil {
		return err
	}
	return report.sync()
}

func (p *packageTransfer) applyRecords(base, id string, batch dataImportApplyRecordBatch, counts map[string]int, report transferReport) error {
	var response dataImportApplyResponse
	if err := dataImportApplyJSON(p.client, http.MethodPost, base+"/records", batch, &response); err != nil {
		return err
	}
	if len(response.Results) != len(batch.Records) {
		return fmt.Errorf("expected %d record outcomes, received %d", len(batch.Records), len(response.Results))
	}
	for i, result := range response.Results {
		source := batch.Records[i]
		if result.RecordSequence != source.RecordSequence || result.AssetKey != source.AssetKey || result.Kind != source.Kind || result.Outcome == "" {
			return fmt.Errorf("apply response does not match record %d", source.RecordSequence)
		}
		counts[result.Outcome]++
		row := dataImportApplyReportRow{Type: "record", RunID: id, RecordSequence: result.RecordSequence, AssetKey: result.AssetKey, Kind: result.Kind, Outcome: result.Outcome, FailureCode: result.FailureCode}
		if err := report.write(row); err != nil {
			return err
		}
	}
	return report.sync()
}
