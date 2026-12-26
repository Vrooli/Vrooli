package research

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"time"

	"math-research/internal/verify"
)

const (
	portableProofVersion  = 1
	maxPortableProofBytes = 10 << 20
	portableManifestName  = "manifest.json"
	portableStatementName = "Statement.md"
	portableTargetName    = "Target.lean"
	portableCandidateName = "Proof.lean"
	portableReplayName    = "replay.sh"
)

const portableReplayScript = `#!/bin/sh
set -eu
if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
    echo "Usage: $0 BUNDLE.zip [EXPECTED_SHA256]" >&2
    exit 2
fi
if [ "$#" -eq 2 ]; then
    exec math-research proof replay-export --bundle "$1" --sha256 "$2" --json
fi
exec math-research proof replay-export --bundle "$1" --json
`

type portableProofManifest struct {
	FormatVersion      int                    `json:"format_version"`
	ProblemID          string                 `json:"problem_id"`
	SourceURL          string                 `json:"source_url"`
	StatementSHA256    string                 `json:"statement_sha256"`
	RegisteredAt       time.Time              `json:"registered_at"`
	StatementReview    *StatementReview       `json:"statement_review"`
	CatalogSnapshot    *CatalogSnapshot       `json:"catalog_snapshot,omitempty"`
	ReviewNote         string                 `json:"review_note,omitempty"`
	Receipt            portableProofReceipt   `json:"receipt"`
	ExternalProvenance []ProofProvenanceEvent `json:"external_provenance"`
}

type portableProofReceipt struct {
	verify.Receipt
	ID        string    `json:"receipt_id"`
	ProblemID string    `json:"problem_id"`
	CheckedAt time.Time `json:"checked_at"`
}

type portableProof struct {
	manifest  portableProofManifest
	statement string
	target    string
	candidate string
}

// ExportProof packages exact source and proof bytes alongside the immutable
// receipt, statement review, and any locally recorded external milestones.
func (s *Service) ExportProof(ctx context.Context, problemID, receiptID, reviewNote string) ([]byte, string, error) {
	if err := requireID("receipt ID", receiptID); err != nil {
		return nil, "", err
	}
	if reviewNote != "" {
		if err := requireText("export review note", reviewNote); err != nil {
			return nil, "", err
		}
	}
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return nil, "", err
	}
	receipt, err := s.repo.GetReceipt(ctx, problemID, receiptID)
	if err != nil {
		return nil, "", err
	}
	if receipt.Verdict != "verified" || problem.Review == nil {
		return nil, "", fmt.Errorf("%w: export requires a verified receipt and a recorded statement review", ErrPrecondition)
	}
	manifest := portableProofManifest{
		FormatVersion: portableProofVersion, ProblemID: problem.ID, SourceURL: problem.SourceURL,
		StatementSHA256: problem.StatementSHA256, RegisteredAt: problem.RegisteredAt,
		StatementReview: problem.Review, ReviewNote: reviewNote,
		Receipt: portableProofReceipt{Receipt: receipt.Receipt, ID: receipt.ID, ProblemID: receipt.ProblemID, CheckedAt: receipt.CheckedAt},
	}
	if problem.Review.SourceSnapshotID != "" {
		snapshot, err := s.GetCatalogSnapshot(ctx, problem.Review.SourceSnapshotID)
		if err != nil {
			return nil, "", err
		}
		manifest.CatalogSnapshot = &snapshot
	}
	manifest.ExternalProvenance, err = s.repo.ListProofProvenance(ctx, problemID, receiptID)
	if err != nil {
		return nil, "", err
	}
	proof := portableProof{manifest: manifest, statement: problem.Statement, target: problem.Target, candidate: receipt.Candidate}
	if err := proof.validate(); err != nil {
		return nil, "", fmt.Errorf("%w: stored proof evidence is inconsistent: %v", ErrPrecondition, err)
	}
	bundle, err := proof.encode()
	if err != nil {
		return nil, "", err
	}
	return bundle, digest(string(bundle)), nil
}

// ReplayExport verifies a bundle using its embedded sources without access to
// the original problem, receipt, or provenance records.
func (s *Service) ReplayExport(ctx context.Context, bundle []byte) (ProofReceipt, error) {
	proof, err := decodePortableProof(bundle)
	if err != nil {
		return ProofReceipt{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := proof.validate(); err != nil {
		return ProofReceipt{}, err
	}
	manifest := proof.manifest
	original := ProofReceipt{
		Receipt: manifest.Receipt.Receipt, ID: manifest.Receipt.ID, ProblemID: manifest.ProblemID,
		Candidate: proof.candidate, CheckedAt: manifest.Receipt.CheckedAt,
	}
	replayed, err := s.check(ctx, Problem{ID: manifest.ProblemID, Target: proof.target, TargetSHA256: original.TargetSHA256}, proof.candidate)
	if err != nil {
		return ProofReceipt{}, err
	}
	if !sameCheckedProof(replayed, original) {
		return ProofReceipt{}, fmt.Errorf("%w: replay differed from exported receipt %q", ErrPrecondition, original.ID)
	}
	return original, nil
}

func sameCheckedProof(replayed, original ProofReceipt) bool {
	return replayed.TargetSHA256 == original.TargetSHA256 && replayed.CandidateSHA256 == original.CandidateSHA256 &&
		replayed.CheckerSHA256 == original.CheckerSHA256 && replayed.LeanToolchain == original.LeanToolchain &&
		replayed.MathlibCommit == original.MathlibCommit && replayed.Verdict == original.Verdict &&
		slices.Equal(replayed.Axioms, original.Axioms)
}

func (p portableProof) validate() error {
	m := p.manifest
	if m.FormatVersion != portableProofVersion {
		return fmt.Errorf("%w: unsupported portable proof version %d", ErrInvalid, m.FormatVersion)
	}
	if err := requireID("problem ID", m.ProblemID); err != nil {
		return err
	}
	if err := requireID("receipt ID", m.Receipt.ID); err != nil {
		return err
	}
	for _, file := range []struct{ name, content, sha256 string }{
		{portableStatementName, p.statement, m.StatementSHA256},
		{portableTargetName, p.target, m.Receipt.TargetSHA256},
		{portableCandidateName, p.candidate, m.Receipt.CandidateSHA256},
	} {
		if err := requireText(file.name, file.content); err != nil {
			return err
		}
		if digest(file.content) != file.sha256 {
			return fmt.Errorf("%w: %s SHA-256 does not match the manifest", ErrInvalid, file.name)
		}
	}
	if m.Receipt.Verdict != "verified" || m.Receipt.ProblemID != m.ProblemID || m.Receipt.CheckedAt.IsZero() ||
		m.Receipt.LeanToolchain == "" || !hexDigest(m.Receipt.MathlibCommit, 20) || !hexDigest(m.Receipt.CheckerSHA256, 32) {
		return fmt.Errorf("%w: receipt does not describe a verified check with complete pins", ErrInvalid)
	}
	if err := p.validateStatementReview(); err != nil {
		return err
	}
	seen := make(map[string]string)
	for _, event := range m.ExternalProvenance {
		if err := validateProofProvenance(event); err != nil {
			return err
		}
		prior := seen[event.Destination]
		if event.ProblemID != m.ProblemID || event.ReceiptID != m.Receipt.ID || event.RecordedAt.IsZero() ||
			(event.State == proofSubmitted && prior != "") || (event.State == proofAccepted && prior != proofSubmitted) {
			return fmt.Errorf("%w: invalid external provenance history for %q", ErrInvalid, event.Destination)
		}
		seen[event.Destination] = event.State
	}
	return nil
}

func (p portableProof) validateStatementReview() error {
	m := p.manifest
	sourceURL, err := url.Parse(m.SourceURL)
	if err != nil || (sourceURL.Scheme != "https" && sourceURL.Scheme != "http") || sourceURL.Hostname() == "" ||
		sourceURL.User != nil || len(m.SourceURL) > 4096 || m.RegisteredAt.IsZero() {
		return fmt.Errorf("%w: problem source URL or registration time is invalid", ErrInvalid)
	}
	review := m.StatementReview
	if review == nil || review.ReviewedAt.IsZero() || review.ProblemID != m.ProblemID ||
		review.StatementSHA256 != m.StatementSHA256 || review.TargetSHA256 != m.Receipt.TargetSHA256 {
		return fmt.Errorf("%w: statement review does not bind this statement and target", ErrInvalid)
	}
	if err := requireText("statement reviewer", review.Reviewer); err != nil {
		return err
	}
	if err := requireText("statement review notes", review.Notes); err != nil {
		return err
	}
	if m.ReviewNote != "" {
		if err := requireText("export review note", m.ReviewNote); err != nil {
			return err
		}
	}
	if m.CatalogSnapshot == nil {
		if review.SourceSnapshotID != "" || review.SourceSHA256 != "" {
			return fmt.Errorf("%w: source review lacks its catalog snapshot", ErrInvalid)
		}
		return nil
	}
	snapshot := *m.CatalogSnapshot
	if snapshot.ID == "" || snapshot.ID != review.SourceSnapshotID || snapshot.SHA256 != review.SourceSHA256 {
		return fmt.Errorf("%w: source review does not bind the exported catalog snapshot", ErrInvalid)
	}
	if err := validateCatalogSnapshot(snapshot); err != nil {
		return fmt.Errorf("%w: invalid exported catalog snapshot: %v", ErrInvalid, err)
	}
	if !snapshot.Source.matchesURL(m.SourceURL) {
		return fmt.Errorf("%w: registered source URL differs from the catalog snapshot", ErrInvalid)
	}
	return nil
}

func hexDigest(value string, bytes int) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == bytes && value == hex.EncodeToString(decoded)
}

func (p portableProof) encode() ([]byte, error) {
	manifest, err := marshalPortableManifest(p.manifest)
	if err != nil {
		return nil, err
	}
	if len(manifest)+len(p.statement)+len(p.target)+len(p.candidate) > maxPortableProofBytes {
		return nil, fmt.Errorf("%w: export exceeds %d bytes", ErrPrecondition, maxPortableProofBytes)
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, file := range []struct {
		name    string
		content string
		mode    os.FileMode
	}{
		{portableManifestName, string(manifest), 0o644},
		{portableStatementName, p.statement, 0o644},
		{portableTargetName, p.target, 0o644},
		{portableCandidateName, p.candidate, 0o644},
		{portableReplayName, portableReplayScript, 0o755},
	} {
		header := &zip.FileHeader{Name: file.name, Method: zip.Store}
		header.SetMode(file.mode)
		out, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(out, file.content); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > maxPortableProofBytes {
		return nil, fmt.Errorf("%w: export exceeds %d bytes", ErrPrecondition, maxPortableProofBytes)
	}
	return buf.Bytes(), nil
}

func decodePortableProof(bundle []byte) (portableProof, error) {
	if len(bundle) == 0 || len(bundle) > maxPortableProofBytes {
		return portableProof{}, fmt.Errorf("bundle must be a ZIP archive of at most %d bytes", maxPortableProofBytes)
	}
	archive, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return portableProof{}, fmt.Errorf("read portable proof ZIP: %w", err)
	}
	limits := map[string]int64{
		portableManifestName: maxPortableProofBytes, portableStatementName: maxTextBytes,
		portableTargetName: maxTextBytes, portableCandidateName: maxTextBytes, portableReplayName: int64(len(portableReplayScript)),
	}
	files := make(map[string]string, len(limits))
	if len(archive.File) != len(limits) {
		return portableProof{}, fmt.Errorf("portable proof ZIP must contain exactly %d files", len(limits))
	}
	for _, file := range archive.File {
		limit, allowed := limits[file.Name]
		_, duplicate := files[file.Name]
		if !allowed || duplicate || !file.Mode().IsRegular() {
			return portableProof{}, fmt.Errorf("unexpected portable proof file %q", file.Name)
		}
		content, err := readPortableFile(file, limit)
		if err != nil {
			return portableProof{}, err
		}
		files[file.Name] = string(content)
	}
	if files[portableReplayName] != portableReplayScript {
		return portableProof{}, fmt.Errorf("portable proof replay helper differs from the format version")
	}
	var manifest portableProofManifest
	manifestBytes := []byte(files[portableManifestName])
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return portableProof{}, fmt.Errorf("read portable proof manifest: %w", err)
	}
	canonical, err := marshalPortableManifest(manifest)
	if err != nil || !bytes.Equal(canonical, manifestBytes) {
		return portableProof{}, fmt.Errorf("portable proof manifest differs from the canonical encoding")
	}
	return portableProof{
		manifest: manifest, statement: files[portableStatementName], target: files[portableTargetName], candidate: files[portableCandidateName],
	}, nil
}

func readPortableFile(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("portable proof file %q exceeds %d bytes", file.Name, limit)
	}
	input, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open portable proof file %q: %w", file.Name, err)
	}
	defer input.Close()
	content, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read portable proof file %q: %w", file.Name, err)
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("portable proof file %q exceeds %d bytes", file.Name, limit)
	}
	return content, nil
}

func marshalPortableManifest(manifest portableProofManifest) ([]byte, error) {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode portable proof manifest: %w", err)
	}
	return append(data, '\n'), nil
}
