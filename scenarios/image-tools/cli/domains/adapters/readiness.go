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
	canonical, err := canonicalFile(path)
	if err != nil {
		return ExecutionProof{}, "", err
	}
	// #nosec G304 -- canonical was validated as an absolute regular non-symlink file.
	body, err := os.ReadFile(canonical)
	if err != nil {
		return ExecutionProof{}, "", err
	}
	var proof ExecutionProof
	if err := json.Unmarshal(body, &proof); err != nil {
		return ExecutionProof{}, "", fmt.Errorf("decode execution proof: %w", err)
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
	if err := verifyProofOutput(proof); err != nil {
		return ExecutionProof{}, "", err
	}
	digest, err := fileDigest(canonical)
	if err != nil {
		return ExecutionProof{}, "", err
	}
	return proof, digest, nil
}

func verifyProofOutput(proof ExecutionProof) error {
	if !filepath.IsAbs(proof.OutputPath) || filepath.Clean(proof.OutputPath) != proof.OutputPath {
		return errors.New("proof output path must be canonical and absolute")
	}
	info, err := os.Lstat(proof.OutputPath)
	if err != nil {
		return fmt.Errorf("proof output is unavailable: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("proof output must be a regular non-symlink file")
	}
	if proof.OutputBytes <= 0 || info.Size() != proof.OutputBytes {
		return fmt.Errorf("proof output is %d bytes, expected %d", info.Size(), proof.OutputBytes)
	}
	digest, err := fileDigest(proof.OutputPath)
	if err != nil {
		return err
	}
	if digest != proof.OutputSHA256 {
		return fmt.Errorf("proof output digest mismatch (got %s)", digest)
	}
	return nil
}

// AttestReadiness writes an attestation for a verified proof. It never edits the
// seed and never flips `ready`.
func AttestReadiness(proofPath, operator, outPath string, now time.Time) (ReadinessAttestation, error) {
	proof, proofDigest, err := LoadExecutionProof(proofPath)
	if err != nil {
		return ReadinessAttestation{}, err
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
	canonicalAttestation, err := canonicalFile(attestationPath)
	if err != nil {
		check.Errors = append(check.Errors, err.Error())
		return check, nil
	}
	// #nosec G304 -- canonicalFile validated an absolute regular non-symlink path.
	body, err := os.ReadFile(canonicalAttestation)
	if err != nil {
		return check, err
	}
	var attestation ReadinessAttestation
	if err := json.Unmarshal(body, &attestation); err != nil {
		check.Errors = append(check.Errors, "attestation is not valid JSON")
		return check, nil
	}
	if attestation.Schema != AttestationSchema || attestation.Decision != "ready" {
		check.Errors = append(check.Errors, "attestation is not a ready decision")
		return check, nil
	}
	if attestation.AdapterID != adapterID {
		check.Errors = append(check.Errors, fmt.Sprintf("attestation is for %q, not %q", attestation.AdapterID, adapterID))
		return check, nil
	}
	check.Architecture = attestation.Architecture
	proof, proofDigest, err := LoadExecutionProof(attestation.ProofPath)
	if err != nil {
		check.Errors = append(check.Errors, "proof is invalid: "+err.Error())
		return check, nil
	}
	if proofDigest != attestation.ProofSHA256 {
		check.Errors = append(check.Errors, "proof bytes changed since the attestation")
		return check, nil
	}
	check.ProofValid = true
	if proof.AdapterID != adapterID || proof.Architecture != attestation.Architecture {
		check.Errors = append(check.Errors, "proof identity does not match the attestation")
		return check, nil
	}
	if proof.OutputSHA256 != attestation.OutputSHA256 {
		check.Errors = append(check.Errors, "proof output digest does not match the attestation")
		return check, nil
	}
	check.OutputValid = true

	seed, err := loadAdapterSeed(seedPath)
	if err != nil {
		check.Errors = append(check.Errors, err.Error())
		return check, nil
	}
	adapter, ok := seed[adapterID]
	if !ok {
		check.Errors = append(check.Errors, fmt.Sprintf("seed has no adapter %q", adapterID))
		return check, nil
	}
	if arch := strings.TrimSpace(fmt.Sprint(adapter["architecture"])); arch != attestation.Architecture {
		check.Errors = append(check.Errors, fmt.Sprintf("seed architecture %q does not match the attested %q", arch, attestation.Architecture))
		return check, nil
	}
	ready, _ := adapter["ready"].(bool)
	check.SeedReady = ready
	if !ready {
		check.Errors = append(check.Errors, "seed adapter is still ready=false; the operator must make the flip")
		return check, nil
	}
	check.Ready = true
	return check, nil
}

// ReadinessReport verifies every ready adapter against an attestation directory.
// It is the guard that keeps a seed flip from outliving its evidence.
func ReadinessReport(seedPath, attestationDir string, now time.Time) (map[string]any, error) {
	seed, err := loadAdapterSeed(seedPath)
	if err != nil {
		return nil, err
	}
	attestations := map[string]string{}
	entries, err := os.ReadDir(attestationDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(attestationDir, entry.Name())
		// #nosec G304 -- entry.Name comes from ReadDir and cannot contain a separator.
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var attestation ReadinessAttestation
		if err := json.Unmarshal(body, &attestation); err != nil || attestation.Schema != AttestationSchema {
			continue
		}
		attestations[attestation.AdapterID] = path
	}
	var readyAdapters, verified []string
	var missing, invalid []string
	for id, adapter := range seed {
		ready, _ := adapter["ready"].(bool)
		if !ready {
			continue
		}
		readyAdapters = append(readyAdapters, id)
		attestationPath, ok := attestations[id]
		if !ok {
			// Curated adapters predate the model-forge proof pipeline and keep
			// their existing validation story. Model-forge-derived adapters
			// must have an attestation before their ready flip is accepted.
			if strings.HasPrefix(id, "model-forge") {
				missing = append(missing, id)
			}
			continue
		}
		check, err := VerifyReadiness(seedPath, id, attestationPath, now)
		if err != nil || !check.Ready {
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

func loadAdapterSeed(path string) (map[string]map[string]any, error) {
	canonical, err := canonicalFile(path)
	if err != nil {
		return nil, err
	}
	// #nosec G304 -- canonical was validated as an absolute regular non-symlink file.
	body, err := os.ReadFile(canonical)
	if err != nil {
		return nil, err
	}
	var document struct {
		Adapters []map[string]any `json:"adapters"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("decode adapter seed: %w", err)
	}
	out := make(map[string]map[string]any, len(document.Adapters))
	for _, adapter := range document.Adapters {
		id := strings.TrimSpace(fmt.Sprint(adapter["id"]))
		if id != "" {
			out[id] = adapter
		}
	}
	return out, nil
}
