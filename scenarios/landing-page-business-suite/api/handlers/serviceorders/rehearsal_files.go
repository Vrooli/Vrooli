package serviceorders

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"landing-page-business-suite-api/internal/commerce"
)

// FileDeliveryManifest binds a staged rehearsal result to the exact order job.
// For a workbook or PDF bundle, the digest comes from verification outside the transport.
type FileDeliveryManifest struct {
	JobID           string          `json:"job_id"`
	OfferID         string          `json:"offer_id"`
	OfferVersion    int             `json:"offer_version"`
	JobInput        json.RawMessage `json:"job_input"`
	Report          string          `json:"report_markdown,omitempty"`
	WorkbookSHA256  string          `json:"workbook_sha256,omitempty"`
	PDFBundleSHA256 string          `json:"pdf_bundle_sha256,omitempty"`
}

const maxRehearsalFileBytes = 2 << 20

var bundleFilename = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*\.(pdf|md|txt)$`)

type RehearsalFileVerifier struct{ root string }

func NewRehearsalFileVerifier(root string) (*RehearsalFileVerifier, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, errors.New("delivery artifact directory must be an absolute clean path")
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("read delivery artifact directory: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("delivery artifact path is not a directory")
	}
	return &RehearsalFileVerifier{root: root}, nil
}

func (v *RehearsalFileVerifier) Verify(_ context.Context, order commerce.ServiceOrder) (commerce.ServiceOrderVerification, error) {
	result, receiptID, passed, err := v.readArtifact(order)
	if err != nil {
		return commerce.ServiceOrderVerification{}, err
	}
	verification := commerce.ServiceOrderVerification{
		ReceiptID: receiptID, Passed: passed, ResultRequiresBuyerProof: result.Format == "xlsx" || result.Format == "zip",
	}
	if passed {
		verification.ResultSHA256 = fmt.Sprintf("%x", sha256.Sum256(result.Body))
	}
	return verification, nil
}

func (v *RehearsalFileVerifier) ReadResult(_ context.Context, order commerce.ServiceOrder) (DeliveryResult, error) {
	if order.State != commerce.ServiceOrderReconciled {
		return DeliveryResult{}, errors.New("PS2 test result is available only after order reconciliation")
	}
	result, receiptID, passed, err := v.readArtifact(order)
	if err != nil {
		return DeliveryResult{}, err
	}
	if !passed || order.VerificationID != receiptID {
		return DeliveryResult{}, errors.New("PS2 test result does not match the verified order artifact")
	}
	return result, nil
}

func (v *RehearsalFileVerifier) readArtifact(order commerce.ServiceOrder) (DeliveryResult, string, bool, error) {
	var result DeliveryResult
	if v == nil || v.root == "" || !filepath.IsLocal(order.JobID) || filepath.Base(order.JobID) != order.JobID {
		return result, "", false, errors.New("PS2 rehearsal delivery verifier is not bound to a durable job")
	}
	root, err := os.OpenRoot(v.root)
	if err != nil {
		return result, "", false, fmt.Errorf("open PS2 delivery directory: %w", err)
	}
	defer root.Close()
	raw, err := readPS2DeliveryFile(root, order.JobID+".json")
	if err != nil {
		return result, "", false, fmt.Errorf("read PS2 delivery manifest: %w", err)
	}
	var artifact FileDeliveryManifest
	if err := json.Unmarshal(raw, &artifact); err != nil {
		return result, "", false, fmt.Errorf("decode PS2 delivery manifest: %w", err)
	}
	digest := sha256.Sum256(append([]byte(order.JobID+":"), raw...))
	receiptID := "ps2-delivery:" + hex.EncodeToString(digest[:])
	if artifact.JobID != order.JobID || artifact.OfferID != order.OfferID || artifact.OfferVersion != order.OfferVersion || !compactJSON(artifact.JobInput, order.JobInput) {
		return result, receiptID, false, nil
	}
	if artifact.WorkbookSHA256 == "" && artifact.PDFBundleSHA256 == "" {
		return DeliveryResult{Format: "markdown", Body: []byte(artifact.Report)}, receiptID, validPS2MarketScanReport(artifact.Report, order.JobInput), nil
	}
	if artifact.Report != "" || (artifact.WorkbookSHA256 != "" && artifact.PDFBundleSHA256 != "") {
		return result, receiptID, false, nil
	}
	format, wantDigest, validate := "xlsx", artifact.WorkbookSHA256, validPS2Workbook
	if artifact.PDFBundleSHA256 != "" {
		format, wantDigest = "zip", artifact.PDFBundleSHA256
		validate = func(body []byte) bool { return validPS2PDFBundle(body, order.JobInput) }
	}
	body, err := readPS2DeliveryFile(root, order.JobID+"."+format)
	if err != nil {
		return result, "", false, fmt.Errorf("read PS2 delivery %s: %w", format, err)
	}
	passed := fmt.Sprintf("%x", sha256.Sum256(body)) == wantDigest && validate(body)
	return DeliveryResult{Format: format, Body: body}, receiptID, passed, nil
}

func readPS2DeliveryFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxRehearsalFileBytes {
		return nil, errors.New("PS2 delivery artifact must be a nonempty regular file of at most 2 MiB")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRehearsalFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxRehearsalFileBytes {
		return nil, errors.New("PS2 delivery artifact must be nonempty and at most 2 MiB")
	}
	return data, nil
}

func validPS2Workbook(body []byte) bool {
	workbook, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return false
	}
	var contentTypes, mainPart bool
	for _, file := range workbook.File {
		switch file.Name {
		case "[Content_Types].xml":
			contentTypes = true
		case "xl/workbook.xml":
			mainPart = true
		}
	}
	return contentTypes && mainPart
}

// Check the flat set of print files against the order's exact member manifest.
// The outer digest separately binds the archive structure and compressed bytes.
func validPS2PDFBundle(body []byte, input json.RawMessage) bool {
	type member struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
		Bytes  uint64 `json:"bytes"`
	}
	var grant struct {
		Members []member `json:"members"`
	}
	if json.Unmarshal(input, &grant) != nil || len(grant.Members) == 0 {
		return false
	}
	archive, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(archive.File) != len(grant.Members) {
		return false
	}
	expected := make(map[string]member, len(grant.Members))
	for _, file := range grant.Members {
		canonical := strings.ToLower(file.Name)
		if _, exists := expected[canonical]; !bundleFilename.MatchString(file.Name) || exists {
			return false
		}
		expected[canonical] = file
	}
	remaining := int64(maxRehearsalFileBytes)
	hasPDF := false
	for _, entry := range archive.File {
		canonical := strings.ToLower(entry.Name)
		file, found := expected[canonical]
		if !found || entry.Name != file.Name || !entry.Mode().IsRegular() ||
			entry.UncompressedSize64 != file.Bytes || file.Bytes == 0 || file.Bytes > uint64(remaining) {
			return false
		}
		delete(expected, canonical)
		member, err := entry.Open()
		if err != nil {
			return false
		}
		payload, err := io.ReadAll(io.LimitReader(member, remaining+1))
		member.Close()
		if err != nil || uint64(len(payload)) != file.Bytes || fmt.Sprintf("%x", sha256.Sum256(payload)) != file.SHA256 {
			return false
		}
		remaining -= int64(len(payload))
		if strings.HasSuffix(canonical, ".pdf") {
			if !bytes.HasPrefix(payload, []byte("%PDF-")) {
				return false
			}
			hasPDF = true
		} else if !utf8.Valid(payload) || bytes.IndexByte(payload, 0) >= 0 {
			return false
		}
	}
	return hasPDF
}

func compactJSON(left, right json.RawMessage) bool {
	var compactLeft, compactRight bytes.Buffer
	if json.Compact(&compactLeft, left) != nil || json.Compact(&compactRight, right) != nil {
		return false
	}
	return bytes.Equal(compactLeft.Bytes(), compactRight.Bytes())
}

func validPS2MarketScanReport(report string, input json.RawMessage) bool {
	if len(report) < 200 || !strings.Contains(report, "## Scope") || !strings.Contains(report, "## Source") || !strings.Contains(report, "## Not checked") || !strings.Contains(report, "https://") {
		return false
	}
	var request map[string]json.RawMessage
	if json.Unmarshal(input, &request) != nil || len(request) == 0 {
		return false
	}
	return true
}
