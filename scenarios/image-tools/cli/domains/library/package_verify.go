package library

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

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

func (p *packageTransfer) checkPreview() error {
	reportPath := p.previewPath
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
	if !scanner.Scan() || !p.previewHeader(scanner.Bytes()) {
		return fmt.Errorf("preflight header does not match this package, folder mappings and collection %s", p.destination)
	}
	complete := false
	for scanner.Scan() {
		var row struct {
			Type string `json:"type"`
		}
		if complete || json.Unmarshal(scanner.Bytes(), &row) != nil {
			return fmt.Errorf("invalid or trailing lines in preflight report")
		}
		if row.Type == "summary" {
			if !p.previewSummary(scanner.Bytes()) {
				return fmt.Errorf("invalid summary in preflight report")
			}
			complete = true
		}
	}
	if err = scanner.Err(); err != nil {
		return err
	}
	if !complete {
		return fmt.Errorf("preflight report is incomplete")
	}
	return nil
}

func receiptRow(raw []byte) (dataImportPreviewReportRow, bool) {
	var row dataImportPreviewReportRow
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	ok := decoder.Decode(&row) == nil && decoder.Decode(new(any)) == io.EOF
	return row, ok
}

func (p *packageTransfer) previewHeader(raw []byte) bool {
	row, ok := receiptRow(raw)
	return ok && row.Type == "preview" && row.FormatVersion == 1 && row.DestinationLibraryID == p.destination &&
		row.SourceRunID == p.manifest.RunID && row.FolderMappingsFingerprint == p.mappingHash &&
		row.PackageFingerprint != "" && row.PackageFingerprint == p.fingerprint
}
func (p *packageTransfer) previewSummary(raw []byte) bool {
	row, ok := receiptRow(raw)
	return ok && row.Type == "summary" && row.Complete && row.DestinationLibraryID == "" &&
		row.AssetCount == p.manifest.AssetCount && row.RelationshipRecordCount == p.manifest.CatalogRecordCount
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
		if !record.valid() {
			return fmt.Errorf("record %d is outside the transfer limits", sequence)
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
