package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	UnsolvedSciencePHYS0001 = "PHYS-0001"
	PHYS0001VerifierCommit  = "b85742e2961a36d117d7f582c92b353e4e8127ad"
	PHYS0001VerifierURL     = "https://raw.githubusercontent.com/Okidoki9903/unsolved-science/" +
		PHYS0001VerifierCommit + "/verifiers/phys-0001-qldpc/verify.py"
	PHYS0001VerifierSHA256 = "7fcf53f1f98bb04e9458758ae3e1b8c18ce7e753f84256d8cd2c0e7e4db8c53b"
	MaxCandidateBytes      = 80 << 20
	MaxVerifierBytes       = 64 << 10
)

// CandidateReceipt records what the pinned verifier observed for one input.
// The upstream verdict can pass for a code below the published rate target.
// Distance status and uncovered criteria are reported separately upstream.
type CandidateReceipt struct {
	ProblemID       string          `json:"problem_id"`
	Verdict         string          `json:"verdict"`
	Scope           string          `json:"scope"`
	CandidateSHA256 string          `json:"candidate_sha256"`
	VerifierSHA256  string          `json:"verifier_sha256"`
	VerifierCommit  string          `json:"verifier_commit"`
	VerifierURL     string          `json:"verifier_url"`
	PythonVersion   string          `json:"python_version"`
	Report          json.RawMessage `json:"report"`
}

// CheckUnsolvedScienceCandidate checks JSON data using a reviewed, pinned
// verifier. It stages the exact hashed bytes and keeps the worker offline.
func CheckUnsolvedScienceCandidate(ctx context.Context, problemID string, candidate, checker []byte) (CandidateReceipt, error) {
	if problemID != UnsolvedSciencePHYS0001 {
		return CandidateReceipt{}, fmt.Errorf("no registered verifier for %q", problemID)
	}
	if len(checker) > MaxVerifierBytes || digest(checker) != PHYS0001VerifierSHA256 {
		return CandidateReceipt{}, fmt.Errorf("verifier must match SHA-256 %s from %s", PHYS0001VerifierSHA256, PHYS0001VerifierURL)
	}
	staged, err := stageCandidateInput(candidate, checker)
	if err != nil {
		return CandidateReceipt{}, err
	}
	defer os.RemoveAll(staged)

	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return CandidateReceipt{}, fmt.Errorf("find Bubblewrap for offline candidate verification: %w", err)
	}
	const python = "/usr/bin/python3"
	// The Lean worker source is included in historical receipt fingerprints.
	// Keep this Python entry point outside it so those receipts still replay.
	args := []string{
		"--unshare-all", "--die-with-parent", "--new-session", "--clearenv",
		"--ro-bind-try", "/lib", "/lib", "--ro-bind-try", "/lib64", "/lib64",
		"--ro-bind-try", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
		"--dir", "/home/checker", "--setenv", "HOME", "/home/checker",
		"--setenv", "TMPDIR", "/tmp",
		"--ro-bind", python, python,
		"--ro-bind", filepath.Join(staged, "candidate.json"), "/input/candidate.json",
		"--ro-bind", filepath.Join(staged, "verify.py"), "/input/verify.py",
		"--chdir", "/tmp", "--", python, "-IB",
	}
	version, err := runCSSWorker(ctx, bwrap, append(args, "--version"))
	if err != nil {
		return CandidateReceipt{}, fmt.Errorf("prepare offline Python worker: %w: %s", err, version)
	}
	output, runErr := runCSSWorker(ctx, bwrap, append(args, "/input/verify.py", "/input/candidate.json"))
	report, verdict, err := candidateReport(output, runErr)
	if err != nil {
		return CandidateReceipt{}, err
	}
	return CandidateReceipt{
		ProblemID: problemID, Verdict: verdict, Scope: "finite_css_instance",
		CandidateSHA256: digest(candidate), VerifierSHA256: PHYS0001VerifierSHA256,
		VerifierCommit: PHYS0001VerifierCommit, VerifierURL: PHYS0001VerifierURL,
		PythonVersion: strings.TrimSpace(version), Report: report,
	}, nil
}

func runCSSWorker(ctx context.Context, bwrap string, args []string) (string, error) {
	var output limitedOutput
	cmd := exec.CommandContext(ctx, bwrap, args...)
	cmd.Env = []string{}
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	if ctx.Err() != nil {
		return output.String(), ctx.Err()
	}
	if output.truncated {
		return output.String(), errors.New("offline worker exceeded its diagnostic output limit")
	}
	return output.String(), err
}

func stageCandidateInput(candidate, checker []byte) (string, error) {
	if err := validateCSSCandidate(candidate); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "math-research-candidate-")
	if err != nil {
		return "", err
	}
	for name, contents := range map[string][]byte{"candidate.json": candidate, "verify.py": checker} {
		if err := os.WriteFile(filepath.Join(dir, name), contents, 0600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func candidateReport(output string, runErr error) (json.RawMessage, string, error) {
	var exit *exec.ExitError
	validExit := runErr == nil || (errors.As(runErr, &exit) && exit.ExitCode() == 1)
	report := json.RawMessage(strings.TrimSpace(output))
	var fields struct {
		ProblemID string `json:"problem_id"`
		Verified  *bool  `json:"verified"`
	}
	if !validExit || json.Unmarshal(report, &fields) != nil || fields.ProblemID != UnsolvedSciencePHYS0001 ||
		fields.Verified == nil || *fields.Verified != (runErr == nil) {
		if runErr != nil {
			return nil, "", fmt.Errorf("offline verifier failed: %w: %s", runErr, output)
		}
		return nil, "", errors.New("offline verifier returned an invalid report")
	}
	verdict := "verified"
	if !*fields.Verified {
		verdict = "rejected"
	}
	return report, verdict, nil
}

type binaryEntry uint8

func (value *binaryEntry) UnmarshalJSON(data []byte) error {
	if len(data) != 1 || (data[0] != '0' && data[0] != '1') {
		return errors.New("matrix entries must be JSON integers 0 or 1")
	}
	*value = binaryEntry(data[0] - '0')
	return nil
}

func validateCSSCandidate(candidate []byte) error {
	if len(candidate) > MaxCandidateBytes {
		return fmt.Errorf("candidate exceeds %d bytes", MaxCandidateBytes)
	}
	if !utf8.Valid(candidate) {
		return errors.New("candidate must be UTF-8 JSON")
	}
	// Upstream normalizes entries modulo two. Check the submitted matrices
	// first so that a receipt refers to binary matrices as supplied.
	var data map[string]json.RawMessage
	if err := json.Unmarshal(candidate, &data); err != nil {
		return fmt.Errorf("candidate must be a JSON object: %w", err)
	}
	width := 0
	for _, key := range []string{"H_X", "H_Z"} {
		var matrix [][]binaryEntry
		if err := json.Unmarshal(data[key], &matrix); err != nil {
			return fmt.Errorf("%s must be a matrix of binary integers: %w", key, err)
		}
		if len(matrix) == 0 || len(matrix[0]) == 0 || len(matrix[0]) > 4096 {
			return fmt.Errorf("%s must have at least one row and between 1 and 4096 columns", key)
		}
		if width == 0 {
			width = len(matrix[0])
		}
		for index, row := range matrix {
			if len(row) != width {
				return fmt.Errorf("%s row %d has %d columns, expected %d", key, index+1, len(row), width)
			}
		}
	}
	if raw, exists := data["max_weight_limit"]; exists {
		var weight int
		if err := json.Unmarshal(raw, &weight); err != nil || weight < 1 {
			return errors.New("max_weight_limit must be a positive JSON integer")
		}
	}
	if raw, exists := data["claimed_distance"]; exists {
		var distance *int
		if err := json.Unmarshal(raw, &distance); err != nil || (distance != nil && *distance < 1) {
			return errors.New("claimed_distance must be a positive JSON integer or null")
		}
	}
	if raw, exists := data["name"]; exists {
		var name *string
		if err := json.Unmarshal(raw, &name); err != nil || name == nil || len(*name) > 256 {
			return errors.New("name must be a JSON string of at most 256 bytes")
		}
	}
	return nil
}
