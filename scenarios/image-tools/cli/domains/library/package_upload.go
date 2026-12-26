package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

func (p *packageTransfer) applyOriginals(lease dataImportApplyLease, report transferReport) error {
	batch := dataImportApplyAssetBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: p.fingerprint}
	n := 0
	err := scanDataPackageAssets(p.root, p.manifest, func(a dataPackageAsset) error {
		n++
		batch.Items = append(batch.Items, dataImportApplyAssetManifestItem{AssetSequence: n, AssetKey: a.AssetKey, SHA256: a.SHA256, SizeBytes: a.SizeBytes, Format: a.Format, Private: a.Private})
		if len(batch.Items) < photoImportPreviewBatchSize {
			return nil
		}
		err := p.registerOriginals(lease, batch, report)
		batch.Items = batch.Items[:0]
		return err
	})
	if err != nil {
		return err
	}
	if n != p.manifest.AssetCount {
		return fmt.Errorf("asset inventory changed during apply, found %d originals and expected %d", n, p.manifest.AssetCount)
	}
	if len(batch.Items) > 0 {
		return p.registerOriginals(lease, batch, report)
	}
	return nil
}

func (p *packageTransfer) registerOriginals(lease dataImportApplyLease, batch dataImportApplyAssetBatch, report transferReport) error {
	endpoint := p.url + "/data-import-runs/" + url.PathEscape(lease.Run.ID) + "/assets"
	var response dataImportApplyAssetResponse
	if err := dataImportApplyJSON(p.client, http.MethodPost, endpoint, batch, &response); err != nil {
		return err
	}
	if len(response.Items) != len(batch.Items) {
		return fmt.Errorf("received %d asset states for %d manifest entries", len(response.Items), len(batch.Items))
	}
	for i, item := range response.Items {
		if item.dataImportApplyAssetManifestItem != batch.Items[i] {
			return fmt.Errorf("checkpoint does not match asset %d", batch.Items[i].AssetSequence)
		}
		var err error
		switch item.State {
		case "pending":
			item.DestinationAssetID, err = p.uploadOriginal(item, lease)
			item.State = "imported"
		case "already_present":
			item.DestinationAssetID, err = linkPhotoDataImportAsset(p.client, endpoint, item, lease, p.fingerprint)
		case "imported", "destination_conflict":
		default:
			return fmt.Errorf("unknown asset state %q", item.State)
		}
		if err != nil {
			return fmt.Errorf("transfer asset %s: %w", item.AssetKey, err)
		}
		if err = report.write(dataImportApplyReportRow{Type: "asset", RunID: lease.Run.ID, AssetSequence: item.AssetSequence, AssetKey: item.AssetKey, DestinationAssetID: item.DestinationAssetID, Outcome: item.State, FailureCode: item.OutcomeCode}); err != nil {
			return err
		}
	}
	return report.sync()
}

func linkPhotoDataImportAsset(client transferClient, endpoint string, item dataImportApplyAssetState, lease dataImportApplyLease, fingerprint string) (string, error) {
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

func (p *packageTransfer) uploadOriginal(item dataImportApplyAssetState, lease dataImportApplyLease) (string, error) {
	asset := dataPackageAsset{SHA256: item.SHA256, SizeBytes: item.SizeBytes, Format: item.Format}
	file, status, err := openVerifiedOriginal(p.root, asset)
	if err != nil {
		return "", err
	}
	if file == nil {
		return "", fmt.Errorf("original is %s", status)
	}
	defer file.Close()
	req, err := p.uploadRequest(item, lease, asset.filename(), file)
	if err != nil {
		return "", err
	}
	result, err := sendOriginal(p.client, req, p.destination, asset.SHA256, asset.SizeBytes)
	return result.Asset.ID, err
}

func validDataPackageAssetFormat(format string) bool {
	switch format {
	case "jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp", "mp4", "mov", "webm":
		return true
	default:
		return false
	}
}

func (p *packageTransfer) claimRun(input dataImportApplyCreateRequest, resume bool) (dataImportApplyLease, error) {
	var lease dataImportApplyLease
	endpoint := p.url + "/data-import-runs"
	var body any = input
	if resume {
		path := endpoint + "/" + url.PathEscape(input.RunID)
		exists, err := p.verifySavedRun(path, input)
		if err != nil {
			return lease, err
		}
		if exists {
			endpoint, body = path+"/resume", nil
		}
	}
	if err := dataImportApplyJSON(p.client, http.MethodPost, endpoint, body, &lease); err != nil {
		return lease, err
	}
	if lease.LeaseToken == "" {
		return lease, fmt.Errorf("import run has no lease")
	}
	if err := p.checkRun(lease.Run, input); err != nil {
		return dataImportApplyLease{}, err
	}
	return lease, nil
}

// A lost create response can leave the caller with a run ID that has never
// reached the library. Only an explicit absence permits another creation.
func (p *packageTransfer) verifySavedRun(path string, input dataImportApplyCreateRequest) (bool, error) {
	var saved dataImportApplyRunResponse
	err := dataImportApplyJSON(p.client, http.MethodGet, path, nil, &saved)
	if err == nil {
		return true, p.checkRun(saved.Run, input)
	}
	var status *transferHTTPError
	if !errors.As(err, &status) || status.Status != http.StatusNotFound {
		return false, err
	}
	if input.ReviewConflictPolicy == "" || input.OverrideConflictPolicy == "" {
		return false, fmt.Errorf("new runs require both conflict choices")
	}
	return false, nil
}

// Recheck the returned lease as well as the saved run. Folder IDs can be
// shared across imports and are insufficient to identify a destination.
func (p *packageTransfer) checkRun(run dataImportApplyRun, input dataImportApplyCreateRequest) error {
	if run.Status != "running" {
		return fmt.Errorf("import run %s is %s", input.RunID, run.Status)
	}
	if run.LibraryID != p.destination || run.ID != input.RunID || run.FormatVersion != 2 || run.PackageFingerprint != input.PackageFingerprint || run.DestinationFolderID != input.DestinationFolderID {
		return fmt.Errorf("stored import does not match this package or destination")
	}
	if run.ExpectedAssetCount != input.ExpectedAssetCount || run.ExpectedRecordCount != input.ExpectedRecordCount {
		return fmt.Errorf("stored import does not match the inventory counts")
	}
	return run.checkChoices(input)
}

func (run dataImportApplyRun) checkChoices(input dataImportApplyCreateRequest) error {
	if input.ReviewConflictPolicy != "" && input.ReviewConflictPolicy != run.ReviewConflictPolicy || input.OverrideConflictPolicy != "" && input.OverrideConflictPolicy != run.OverrideConflictPolicy {
		return fmt.Errorf("requested conflict choices do not match the stored run")
	}
	requested, err := dataImportFolderMappingsFingerprint(input.FolderMappings)
	if err != nil {
		return err
	}
	stored, err := dataImportFolderMappingsFingerprint(run.FolderMappings)
	if err != nil {
		return err
	}
	if requested != stored {
		return fmt.Errorf("folder mappings do not match the stored run")
	}
	return nil
}
func pathIsInside(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// The verified handle supplies bounded content between the multipart
// header and final boundary. Only the small envelope is buffered.
func (p *packageTransfer) uploadRequest(item dataImportApplyAssetState, lease dataImportApplyLease, name string, file io.Reader) (*http.Request, error) {
	var envelope bytes.Buffer
	form := multipart.NewWriter(&envelope)
	for k, v := range map[string]string{"data_import_run_id": lease.Run.ID, "package_fingerprint": p.fingerprint, "asset_sequence": fmt.Sprint(item.AssetSequence), "asset_key": item.AssetKey, "lease_token": lease.LeaseToken} {
		if err := form.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	if _, err := form.CreateFormFile("file", filepath.Base(name)); err != nil {
		return nil, err
	}
	header := envelope.Len()
	if err := form.Close(); err != nil {
		return nil, err
	}
	body := io.MultiReader(bytes.NewReader(envelope.Bytes()[:header]), io.LimitReader(file, item.SizeBytes+1), bytes.NewReader(envelope.Bytes()[header:]))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, p.url+"/import", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req, nil
}
