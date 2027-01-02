package adapters

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// ProofSchema identifies an attended adapter execution proof.
	ProofSchema = "image-tools.adapter-execution-proof/v1"
	// AttestationSchema identifies the operator's readiness attestation.
	AttestationSchema = "image-tools.adapter-readiness-attestation/v1"
)

// ExecutionProof is the machine-readable result of one attended GPU run. It is
// produced by the operator (or a make target) after a real generation.
type ExecutionProof struct {
	Schema       string    `json:"schema"`
	AdapterID    string    `json:"adapter_id"`
	Architecture string    `json:"architecture"`
	Command      string    `json:"command"`
	Host         ProofHost `json:"host"`
	ExitCode     int       `json:"exit_code"`
	OutputPath   string    `json:"output_path"`
	OutputSHA256 string    `json:"output_sha256"`
	OutputBytes  int64     `json:"output_bytes"`
	GeneratedAt  time.Time `json:"generated_at"`
	Operator     string    `json:"operator"`
	Notes        []string  `json:"notes,omitempty"`
}

// ProofHost records the host that produced the proof.
type ProofHost struct {
	Platform string `json:"platform,omitempty"`
	GPU      string `json:"gpu,omitempty"`
	Driver   string `json:"driver,omitempty"`
}

// ReadinessAttestation records that an operator accepted one proof for one
// adapter. It is deliberately not a seed edit: the operator still flips
// `ready` in the seed and the verifier checks that flip against this record.
type ReadinessAttestation struct {
	Schema            string    `json:"schema"`
	AdapterID         string    `json:"adapter_id"`
	Architecture      string    `json:"architecture"`
	Decision          string    `json:"decision"`
	ProofPath         string    `json:"proof_path"`
	ProofSHA256       string    `json:"proof_sha256"`
	OutputSHA256      string    `json:"output_sha256"`
	Operator          string    `json:"operator"`
	CreatedAt         time.Time `json:"created_at"`
	SeedReadyExpected bool      `json:"seed_ready_expected"`
	Notes             []string  `json:"notes,omitempty"`
}

// ReadinessCheck is the verifier's verdict for one adapter.
type ReadinessCheck struct {
	Schema       string    `json:"schema"`
	AdapterID    string    `json:"adapter_id"`
	Architecture string    `json:"architecture"`
	SeedPath     string    `json:"seed_path"`
	Ready        bool      `json:"ready"`
	ProofValid   bool      `json:"proof_valid"`
	OutputValid  bool      `json:"output_valid"`
	SeedReady    bool      `json:"seed_ready"`
	Errors       []string  `json:"errors,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`
}

// LoadExecutionProof reads and verifies one proof and the output it names.
func LoadExecutionProof(path string) (ExecutionProof, string, error) {
	var proof ExecutionProof
	digest, err := readDocument(path, "execution proof", &proof)
	if err != nil {
		return ExecutionProof{}, "", err
	}
	if proof.Schema != ProofSchema {
		return ExecutionProof{}, "", fmt.Errorf("execution proof schema must be %q", ProofSchema)
	}
	if !bundleIDPattern.MatchString(proof.AdapterID) {
		return ExecutionProof{}, "", fmt.Errorf("proof adapter id %q is invalid", proof.AdapterID)
	}
	if !bundleArchitectures[proof.Architecture] {
		return ExecutionProof{}, "", fmt.Errorf("proof architecture %q is unsupported", proof.Architecture)
	}
	if proof.ExitCode != 0 {
		return ExecutionProof{}, "", fmt.Errorf("proof exit code is %d; only a successful attended run can attest readiness", proof.ExitCode)
	}
	if strings.TrimSpace(proof.Operator) == "" {
		return ExecutionProof{}, "", errors.New("proof needs the operator who ran it")
	}
	if proof.GeneratedAt.IsZero() {
		return ExecutionProof{}, "", errors.New("proof needs a generated_at timestamp")
	}
	if err := verifyArtifact("proof output", proof.OutputPath, proof.OutputBytes, proof.OutputSHA256); err != nil {
		return ExecutionProof{}, "", err
	}
	return proof, digest, nil
}

// AttestReadiness writes an attestation for a verified proof. It never edits the
// seed and never flips `ready`.
func AttestReadiness(proofPath, operator, outPath string, now time.Time) (ReadinessAttestation, error) {
	return attestReadinessFor("", proofPath, operator, outPath, now)
}

func attestReadinessFor(expected, proofPath, operator, outPath string, now time.Time) (ReadinessAttestation, error) {
	proof, proofDigest, err := LoadExecutionProof(proofPath)
	if err != nil {
		return ReadinessAttestation{}, err
	}
	if expected != "" && expected != proof.AdapterID {
		return ReadinessAttestation{}, fmt.Errorf("proof is for adapter %q, not %q", proof.AdapterID, expected)
	}
	operator = strings.TrimSpace(operator)
	if operator == "" {
		return ReadinessAttestation{}, errors.New("--operator is required; readiness is an attended decision")
	}
	attestation := ReadinessAttestation{
		Schema: AttestationSchema, AdapterID: proof.AdapterID, Architecture: proof.Architecture,
		Decision: "ready", ProofPath: proofPath, ProofSHA256: proofDigest, OutputSHA256: proof.OutputSHA256,
		Operator: operator, CreatedAt: now.UTC(), SeedReadyExpected: true,
		Notes: []string{
			"This attestation is evidence, not permission: the operator must still flip ready in the adapter seed.",
			"Re-run the matching gpu-e2e target after any adapter or backend change.",
		},
	}
	if outPath == "" {
		outPath = strings.TrimSuffix(proofPath, filepath.Ext(proofPath)) + ".attestation.json"
	}
	if !filepath.IsAbs(outPath) {
		return ReadinessAttestation{}, errors.New("attestation output path must be absolute")
	}
	body, err := json.MarshalIndent(attestation, "", "  ")
	if err != nil {
		return ReadinessAttestation{}, err
	}
	body = append(body, '\n')
	if err := writeReceiptAtomic(outPath, body); err != nil {
		return ReadinessAttestation{}, err
	}
	return attestation, nil
}

// VerifyReadiness checks that an operator's seed flip is backed by one verified
// proof. It is read-only and fails closed.
func VerifyReadiness(seedPath, adapterID, attestationPath string, now time.Time) (ReadinessCheck, error) {
	check := ReadinessCheck{
		Schema: "image-tools.adapter-readiness-check/v1", AdapterID: adapterID, SeedPath: seedPath, CheckedAt: now.UTC(),
	}
	var attestation ReadinessAttestation
	if _, err := readDocument(attestationPath, "attestation", &attestation); err != nil {
		return check.invalid(err.Error()), nil
	}
	if err := check.verifyProof(attestation); err != nil {
		return check.invalid(err.Error()), nil
	}
	seed, err := loadAdapterSeed(seedPath)
	if err != nil {
		return check.invalid(err.Error()), nil
	}
	entry, ok := seed[adapterID]
	if !ok {
		return check.invalid(fmt.Sprintf("seed has no adapter %q", adapterID)), nil
	}
	return check.verifySeed(entry), nil
}

func (check ReadinessCheck) invalid(reason string) ReadinessCheck {
	check.Errors = append(check.Errors, reason)
	return check
}

func (check *ReadinessCheck) verifyProof(attestation ReadinessAttestation) error {
	if attestation.Schema != AttestationSchema || attestation.Decision != "ready" {
		return errors.New("attestation is not a ready decision")
	}
	if attestation.AdapterID != check.AdapterID {
		return fmt.Errorf("attestation is for %q, not %q", attestation.AdapterID, check.AdapterID)
	}
	if strings.TrimSpace(attestation.Operator) == "" {
		return errors.New("attestation requires the operator's identity")
	}
	check.Architecture = attestation.Architecture
	proof, digest, err := LoadExecutionProof(attestation.ProofPath)
	if err != nil {
		return fmt.Errorf("proof is invalid: %w", err)
	}
	if digest != attestation.ProofSHA256 {
		return errors.New("proof bytes changed since the attestation")
	}
	if proof.AdapterID != check.AdapterID || proof.Architecture != check.Architecture {
		return errors.New("proof identity does not match the attestation")
	}
	check.ProofValid = true
	if proof.OutputSHA256 != attestation.OutputSHA256 {
		return errors.New("proof output digest does not match the attestation")
	}
	check.OutputValid = true
	return nil
}

func (check ReadinessCheck) verifySeed(entry seedEntry) ReadinessCheck {
	if entry.Architecture != check.Architecture {
		return check.invalid(fmt.Sprintf("seed architecture %q does not match the attested %q", entry.Architecture, check.Architecture))
	}
	check.SeedReady = entry.Ready
	if !entry.Ready {
		return check.invalid("seed adapter is still ready=false; the operator must make the flip")
	}
	check.Ready = true
	return check
}

// ReadinessReport verifies every ready adapter against an attestation directory.
// It is the guard that keeps a seed flip from outliving its evidence.
func ReadinessReport(seedPath, attestationDir string, now time.Time) (map[string]any, error) {
	seed, err := loadAdapterSeed(seedPath)
	if err != nil {
		return nil, err
	}
	attestations, err := readAttestations(attestationDir)
	if err != nil {
		return nil, err
	}
	var readyAdapters, verified []string
	var missing, invalid []string
	for id, adapter := range seed {
		if !adapter.Ready {
			continue
		}
		readyAdapters = append(readyAdapters, id)
		attestation, ok := attestations[id]
		if !ok {
			// Curated adapters predate the model-forge proof pipeline and keep
			// their existing validation story. Model-forge-derived adapters
			// must have an attestation before their ready flip is accepted.
			if strings.HasPrefix(id, "model-forge") {
				missing = append(missing, id)
			}
			continue
		}
		check := ReadinessCheck{AdapterID: id}
		if check.verifyProof(attestation) != nil || !check.verifySeed(adapter).Ready {
			invalid = append(invalid, id)
			continue
		}
		verified = append(verified, id)
	}
	sort.Strings(readyAdapters)
	sort.Strings(verified)
	sort.Strings(missing)
	sort.Strings(invalid)
	ok := len(missing) == 0 && len(invalid) == 0
	return map[string]any{
		"schema": "image-tools.adapter-readiness-report/v1", "ok": ok,
		"ready_adapters": readyAdapters, "verified": verified,
		"missing_attestation": missing, "invalid_attestation": invalid,
		"attestation_dir": attestationDir, "checked_at": now.UTC(),
	}, nil
}

func readAttestations(dir string) (map[string]ReadinessAttestation, error) {
	out := map[string]ReadinessAttestation{}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var att ReadinessAttestation
		if _, err := readDocument(filepath.Join(dir, entry.Name()), "attestation", &att); err == nil && att.Schema == AttestationSchema {
			out[att.AdapterID] = att
		}
	}
	return out, nil
}

type seedEntry struct {
	ID           string `json:"id"`
	Architecture string `json:"architecture"`
	Ready        bool   `json:"ready"`
}

func loadAdapterSeed(path string) (map[string]seedEntry, error) {
	var document struct {
		Adapters []seedEntry `json:"adapters"`
	}
	if _, err := readDocument(path, "adapter seed", &document); err != nil {
		return nil, err
	}
	seed := make(map[string]seedEntry, len(document.Adapters))
	for _, entry := range document.Adapters {
		if id := strings.TrimSpace(entry.ID); id != "" {
			seed[id] = entry
		}
	}
	return seed, nil
}
