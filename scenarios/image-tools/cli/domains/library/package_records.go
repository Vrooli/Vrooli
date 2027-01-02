package library

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
)

// Both commands use one verification path. The CLI checks package structure,
// local bytes and mappings. Only the API interprets relationship payloads.
type packageTransfer struct {
	root                                      *os.Root
	manifest                                  dataPackageManifest
	mappings                                  []dataImportApplyFolderMapping
	mappingHash, fingerprint                  string
	config                                    json.RawMessage
	destination, reportPath, previewPath, url string
	client                                    transferClient
}

func (h *handlers) openPackage(ctx cliapp.RunContext, apply bool) (*packageTransfer, error) {
	dir := strings.TrimSpace(ctx.Flag("package"))
	id := strings.TrimSpace(ctx.Positional("library-id"))
	if dir == "" || id == "" {
		return nil, fmt.Errorf("library-id and --package are required")
	}
	rootPath, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	rootPath, err = filepath.EvalSymlinks(rootPath)
	if err != nil {
		return nil, err
	}
	report, err := outsidePackage(rootPath, ctx, "report")
	if err != nil {
		return nil, err
	}
	p := &packageTransfer{destination: id, reportPath: report}
	if apply {
		p.previewPath, err = outsidePackage(rootPath, ctx, "preview-report")
		if err != nil {
			return nil, err
		}
		if p.previewPath == report {
			return nil, fmt.Errorf("use a separate output report for apply")
		}
	}
	if strings.TrimSpace(ctx.Flag("folder-mappings")) != "" {
		path, err := outsidePackage(rootPath, ctx, "folder-mappings")
		if err != nil {
			return nil, err
		}
		p.mappings, err = readDataImportFolderMappings(path)
		if err != nil {
			return nil, err
		}
	}
	p.mappingHash, err = dataImportFolderMappingsFingerprint(p.mappings)
	if err != nil {
		return nil, err
	}
	p.root, err = os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	if err = p.read(); err != nil {
		p.root.Close()
		return nil, err
	}
	client, origin := cliapp.NewConnectHTTPClient(h.core)
	p.client, p.url = client, strings.TrimRight(origin, "/")+"/api/v1/library/libraries/"+url.PathEscape(id)
	return p, nil
}

func outsidePackage(dir string, ctx cliapp.RunContext, flag string) (string, error) {
	arg := strings.TrimSpace(ctx.Flag(flag))
	if arg == "" {
		return "", fmt.Errorf("--%s is required", flag)
	}
	path, err := filepath.Abs(arg)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	path = filepath.Join(parent, filepath.Base(path))
	if pathIsInside(dir, path) {
		return "", fmt.Errorf("--%s must be outside the exported package directory", flag)
	}
	return path, nil
}

func (p *packageTransfer) read() error {
	m, err := readDataPackageManifest(p.root)
	if err != nil {
		return err
	}
	p.manifest = m
	if !m.valid() {
		return fmt.Errorf("package manifest is incomplete or unsupported")
	}
	p.fingerprint, err = photoDataImportPackageFingerprint(p.root, m)
	if err != nil {
		return err
	}
	if p.previewPath != "" {
		if err = p.checkPreview(); err != nil {
			return err
		}
	}
	p.config, err = validateDataPackageParts(p.root, m)
	if err != nil {
		return err
	}
	return validateDataImportFolderMappingCoverage(p.root, m, p.mappings)
}

func (m dataPackageManifest) valid() bool {
	const maxRows = 5_000_000
	if m.Format != "image-tools-photo-data-export" || m.FormatVersion != 2 || !m.PackageComplete || m.RunID == "" {
		return false
	}
	if m.AssetCount < 0 || m.AssetCount > maxRows || m.CatalogRecordCount < 0 || m.CatalogRecordCount > maxRows {
		return false
	}
	return m.AssetsFile == "assets.jsonl" && m.CatalogRecordsFile == "catalog-records.jsonl" && m.ConfigurationFile == "collection-configuration.json"
}

// Previews and writes use identical ordering and byte limits. A single record
// never exceeds one MiB. A flush owns its slice only for the call.
func (p *packageTransfer) batches(flush func([]dataImportApplyRecord) error) error {
	var batch []dataImportApplyRecord
	size := 0
	err := scanPackageRecordsForApply(p.root, p.manifest, func(record dataImportApplyRecord) error {
		extra := len(record.Payload) + len(record.AssetKey) + len(record.Kind) + 128
		if len(batch) > 0 && (len(batch) >= photoImportPreviewBatchSize || size+extra > photoDataImportApplyBatchBytes) {
			if err := flush(batch); err != nil {
				return err
			}
			batch = batch[:0]
			size = 0
		}
		batch = append(batch, record)
		size += extra
		return nil
	})
	if err != nil {
		return err
	}
	if len(batch) > 0 {
		return flush(batch)
	}
	return nil
}

func validPortableLabel(value string, limit int) bool {
	return value != "" && value == strings.TrimSpace(value) && utf8.ValidString(value) && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}
func validOptionalTimestamp(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

type transferReport struct {
	file   *os.File
	writer *bufio.Writer
}

func (p *packageTransfer) report() (transferReport, error) {
	f, err := os.OpenFile(p.reportPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return transferReport{}, fmt.Errorf("create report without overwriting an existing file: %w", err)
	}
	return transferReport{file: f, writer: bufio.NewWriter(f)}, nil
}
func (r transferReport) write(v any) error {
	if r.writer == nil {
		return nil
	}
	return writeImportPreviewLine(r.writer, v)
}
func (r transferReport) sync() error {
	if err := r.writer.Flush(); err != nil {
		return err
	}
	return r.file.Sync()
}
func (p *packageTransfer) previewBatch(input any) (dataImportPreviewResponse, error) {
	var out dataImportPreviewResponse
	err := dataImportApplyJSON(p.client, http.MethodPost, p.url+"/data-import-preview", input, &out)
	if err != nil {
		return out, err
	}
	if out.ApplySupported || out.LocalVerification != "client_reported" || out.DestinationObservation != "best_effort_during_preview" {
		return out, fmt.Errorf("invalid read-only import preview response")
	}
	return out, nil
}
