package evidence

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/windowsevidence"
	"github.com/vrooli/cli-core/cliapp"
)

const (
	qualificationOS           = "windows"
	qualificationArch         = "amd64"
	maxQualificationFileBytes = 64 << 10
)

// qualifyWindowsRuntime binds the reviewed case to the native host and keeps
// media inspection replaceable in focused tests. Zero values use production
// host detection, wall clock and the shared windowsevidence verifier.
type qualifyWindowsRuntime struct {
	hostOS, hostArch string
	now              func() time.Time
	verifier         windowsevidence.Verifier
}

type qualifyWindowsRequest struct {
	pack, packDigest, scenario, runID, output string
}

type qualifyWindowsOutcome struct {
	Result     jobcase.QualificationResult
	OutputPath string
	Failure    error
}

func qualifyWindowsSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "pack", Required: true, Description: "Windows drive path to the already recorded private evidence zip"},
		{Name: "pack-digest", Required: true, Description: "Reviewed sha256:<64 lowercase hex> zip digest"},
		{Name: "scenario", Required: true, Description: "Lowercase scenario id recorded in the pack"},
		{Name: "run-id", Required: true, Description: "Lowercase pack run id"},
		{Name: "qualification-output", Required: true, Description: "New worker-owned tar.gz qualification output path"},
	}}
}

func (c *Commands) qualifyWindowsPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ActionWithExit(
		func(ctx cliapp.OperationContext) (qualifyWindowsOutcome, error) {
			outcome, err := runQualifyWindows(context.Background(), c.qualifyWindows, qualifyWindowsRequest{
				pack:       ctx.Flag("pack"),
				packDigest: ctx.Flag("pack-digest"),
				scenario:   ctx.Flag("scenario"),
				runID:      ctx.Flag("run-id"),
				output:     ctx.Flag("qualification-output"),
			})
			if err != nil {
				return qualifyWindowsOutcome{}, err
			}
			return outcome, nil
		},
		func(_ cliapp.OperationContext, outcome qualifyWindowsOutcome) cliapp.MutationReport {
			report := cliapp.MutationReport{
				Result: []string{fmt.Sprintf("Windows evidence qualification %s.", outcome.Result.Status)},
				Changes: []string{fmt.Sprintf("Scenario: %s; run: %s; recordings: %d; proof authority: false",
					outcome.Result.Scenario, outcome.Result.RunID, len(outcome.Result.Recordings))},
			}
			if outcome.OutputPath != "" {
				report.Changes = append(report.Changes, "Qualification bundle: "+outcome.OutputPath)
			}
			if outcome.Failure != nil {
				report.Changes = append(report.Changes, "Failure: "+outcome.Failure.Error())
			}
			return report
		},
		func(_ cliapp.OperationContext, outcome qualifyWindowsOutcome) error {
			return outcome.Failure
		},
	)
}

func runQualifyWindows(ctx context.Context, runtimeConfig qualifyWindowsRuntime, request qualifyWindowsRequest) (qualifyWindowsOutcome, error) {
	hostOS := runtimeConfig.hostOS
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	hostArch := runtimeConfig.hostArch
	if hostArch == "" {
		hostArch = runtime.GOARCH
	}
	if hostOS != qualificationOS || hostArch != qualificationArch {
		return qualifyWindowsOutcome{}, fmt.Errorf("qualification requires a native windows/amd64 host (got %s/%s)", hostOS, hostArch)
	}

	// Reuse the reviewed Bridge case parser so only the exact approved flags,
	// Windows zip path, digest, scenario and run identity reach verification.
	reviewed := jobcase.Job{
		Scenario: "scenario-to-desktop",
		Verb:     jobcase.QualifyWindows,
		Arch:     qualificationArch,
		Args: []string{
			"--pack", request.pack,
			"--pack-digest", request.packDigest,
			"--scenario", request.scenario,
			"--run-id", request.runID,
		},
	}
	target, err := reviewed.Qualification()
	if err != nil {
		return qualifyWindowsOutcome{}, fmt.Errorf("qualification arguments do not match the reviewed Windows evidence case")
	}
	if err := validateQualificationOutput(request.output); err != nil {
		return qualifyWindowsOutcome{}, err
	}

	dir, err := os.MkdirTemp("", "s2d-windows-qualification-")
	if err != nil {
		return qualifyWindowsOutcome{}, fmt.Errorf("prepare qualification workspace: %w", err)
	}
	defer os.RemoveAll(dir)

	actualDigest, err := windowsevidence.ExtractPackFile(request.pack, target.PackDigest, dir)
	if err != nil {
		return qualifyWindowsOutcome{}, fmt.Errorf("reject evidence pack: %w", err)
	}
	if actualDigest != target.PackDigest {
		return qualifyWindowsOutcome{}, fmt.Errorf("evidence pack digest does not match the reviewed digest")
	}

	rawManifest, err := readQualificationManifest(dir)
	if err != nil {
		return qualifyWindowsOutcome{}, err
	}
	pack, err := windowsevidence.DecodePack(rawManifest)
	if err != nil {
		return qualifyWindowsOutcome{}, fmt.Errorf("reject evidence pack manifest: %w", err)
	}
	if pack.Scenario != target.Scenario || pack.RunID != target.RunID {
		return qualifyWindowsOutcome{}, fmt.Errorf("evidence pack scenario or run id does not match the reviewed qualification")
	}
	manifestDigest := digestBytes(rawManifest)
	observedAt := time.Now
	now := runtimeConfig.now
	if now != nil {
		observedAt = now
	}
	observed := observedAt().UTC().Truncate(time.Second)

	verifier := runtimeConfig.verifier
	if verifier.Inspect == nil {
		verifier = windowsevidence.DefaultVerifier()
	}
	verification, verifyErr := verifier.VerifyDir(ctx, dir)
	if verifyErr != nil {
		result := jobcase.QualificationResult{
			SchemaVersion:    jobcase.QualificationSchema,
			Scenario:         target.Scenario,
			RunID:            target.RunID,
			PackSHA256:       actualDigest,
			ManifestSHA256:   manifestDigest,
			Status:           "failed",
			ExitCode:         1,
			OS:               qualificationOS,
			Arch:             qualificationArch,
			SyntheticProfile: pack.SyntheticProfile,
			Target:           "windows-x64",
			Authority:        windowsevidence.ImportAuthority,
			ProofAuthority:   false,
			Recordings:       packQualificationRecordings(pack),
		}
		if !result.Matches(reviewed, "failed", 1, qualificationOS, qualificationArch) {
			return qualifyWindowsOutcome{}, fmt.Errorf("windows evidence qualification failed without a bound result: %w", verifyErr)
		}
		if err := writeQualificationBundle(request.output, result, observed); err != nil {
			return qualifyWindowsOutcome{}, fmt.Errorf("windows evidence qualification failed: %v; write failed result: %w", verifyErr, err)
		}
		return qualifyWindowsOutcome{
			Result:     result,
			OutputPath: request.output,
			Failure:    fmt.Errorf("windows evidence qualification failed: %w", verifyErr),
		}, nil
	}
	if verification.Pack.Scenario != target.Scenario || verification.Pack.RunID != target.RunID || verification.PackSHA256 != manifestDigest {
		return qualifyWindowsOutcome{}, fmt.Errorf("verified manifest identity differs from the reviewed qualification")
	}

	recordings := make([]jobcase.QualificationRecording, 0, len(verification.Recordings))
	for _, item := range verification.Recordings {
		recordings = append(recordings, jobcase.QualificationRecording{
			RecordingID: item.Recording.ID,
			Kind:        item.Recording.Kind,
			Checksum:    item.Recording.SHA256,
			Bytes:       item.Recording.Bytes,
			DurationMs:  item.Media.DurationMs,
			Width:       item.Media.Width,
			Height:      item.Media.Height,
		})
	}
	result := jobcase.QualificationResult{
		SchemaVersion:    jobcase.QualificationSchema,
		Scenario:         target.Scenario,
		RunID:            target.RunID,
		PackSHA256:       actualDigest,
		ManifestSHA256:   manifestDigest,
		Status:           "passed",
		ExitCode:         0,
		OS:               qualificationOS,
		Arch:             qualificationArch,
		SyntheticProfile: verification.Pack.SyntheticProfile,
		Target:           "windows-x64",
		Authority:        windowsevidence.ImportAuthority,
		ProofAuthority:   false,
		Recordings:       recordings,
	}
	if !result.Matches(reviewed, "passed", 0, qualificationOS, qualificationArch) {
		return qualifyWindowsOutcome{}, fmt.Errorf("qualified result does not satisfy the reviewed Windows evidence contract")
	}
	if err := writeQualificationBundle(request.output, result, observed); err != nil {
		return qualifyWindowsOutcome{}, err
	}
	return qualifyWindowsOutcome{Result: result, OutputPath: request.output}, nil
}

func validateQualificationOutput(output string) error {
	if output == "" || strings.TrimSpace(output) == "" || output != strings.TrimSpace(output) {
		return fmt.Errorf("--qualification-output is required")
	}
	if strings.ContainsAny(output, "\x00\r\n") || !filepath.IsAbs(output) {
		return fmt.Errorf("--qualification-output must be an absolute new file path")
	}
	for _, part := range strings.FieldsFunc(output, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return fmt.Errorf("--qualification-output must not contain path escapes")
		}
	}
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("--qualification-output must name a new file")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect --qualification-output: %w", err)
	}
	return nil
}

func readQualificationManifest(dir string) ([]byte, error) {
	path := filepath.Join(dir, "evidence.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > windowsevidence.MaxManifestEntryBytes {
		return nil, fmt.Errorf("extracted evidence.json must be a bounded regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read extracted evidence.json: %w", err)
	}
	return raw, nil
}

func packQualificationRecordings(pack windowsevidence.Pack) []jobcase.QualificationRecording {
	recordings := make([]jobcase.QualificationRecording, 0, len(pack.Recordings))
	for _, recording := range pack.Recordings {
		recordings = append(recordings, jobcase.QualificationRecording{
			RecordingID: recording.ID,
			Kind:        recording.Kind,
			Checksum:    recording.SHA256,
			Bytes:       recording.Bytes,
			DurationMs:  recording.DurationMs,
			Width:       recording.Width,
			Height:      recording.Height,
		})
	}
	return recordings
}

func writeQualificationBundle(output string, result jobcase.QualificationResult, observed time.Time) error {
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode qualification result: %w", err)
	}
	assertion := jobcase.MachineAssertion{
		SchemaVersion: jobcase.QualificationSchema,
		Status:        result.Status,
		OS:            qualificationOS,
		Architecture:  qualificationArch,
		TargetOwned:   true,
		ObservedAt:    observed,
		ResultDigest:  digestBytes(resultJSON),
	}
	assertionJSON, err := json.Marshal(assertion)
	if err != nil {
		return fmt.Errorf("encode machine assertion: %w", err)
	}
	if len(resultJSON) == 0 || len(resultJSON) > maxQualificationFileBytes || len(assertionJSON) == 0 || len(assertionJSON) > maxQualificationFileBytes {
		return fmt.Errorf("qualification documents exceed the 64 KiB member bound")
	}

	var expanded bytes.Buffer
	archive := tar.NewWriter(&expanded)
	for _, member := range []struct {
		name string
		data []byte
	}{
		{name: "qualification-result.json", data: resultJSON},
		{name: "machine-assertion.json", data: assertionJSON},
	} {
		if err := archive.WriteHeader(&tar.Header{Name: member.name, Mode: 0o600, Size: int64(len(member.data)), Typeflag: tar.TypeReg}); err != nil {
			return fmt.Errorf("write qualification archive: %w", err)
		}
		if _, err := archive.Write(member.data); err != nil {
			return fmt.Errorf("write qualification archive: %w", err)
		}
	}
	if err := archive.Close(); err != nil {
		return fmt.Errorf("close qualification archive: %w", err)
	}
	if expanded.Len() <= 0 || expanded.Len() > jobcase.MaxQualificationBytes {
		return fmt.Errorf("qualification archive exceeds the 256 KiB expanded bound")
	}

	var compressed bytes.Buffer
	gzipWriter := gzip.NewWriter(&compressed)
	if _, err := gzipWriter.Write(expanded.Bytes()); err != nil {
		return fmt.Errorf("compress qualification archive: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		return fmt.Errorf("close qualification archive: %w", err)
	}
	if compressed.Len() <= 0 || compressed.Len() > jobcase.MaxQualificationBytes {
		return fmt.Errorf("qualification archive exceeds the 256 KiB compressed bound")
	}

	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create qualification output: %w", err)
	}
	_, writeErr := file.Write(compressed.Bytes())
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(output)
		if writeErr != nil {
			return fmt.Errorf("write qualification output: %w", writeErr)
		}
		return fmt.Errorf("close qualification output: %w", closeErr)
	}
	return nil
}

func digestBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(sum[:])
}
