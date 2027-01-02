package assets

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/setupprivilege"
	"github.com/vrooli/vrooli/internal/tuning"
)

func ApplyScenarioPlan(ctx context.Context, root, scenarioName, sudoMode string, baseline Inspection, stdout, stderr io.Writer) error {
	return applyScenarioPlan(ctx, root, scenarioName, sudoMode, baseline, stdout, stderr, nil)
}

// ApplyScenarioPlanWithSession commits the pinned A2 images through the main
// setup privilege worker. A nil session preserves the standalone sudo path.
func ApplyScenarioPlanWithSession(ctx context.Context, root, scenarioName, sudoMode string, baseline Inspection, stdout, stderr io.Writer, session setupprivilege.A2AssetCommitSession) error {
	return applyScenarioPlan(ctx, root, scenarioName, sudoMode, baseline, stdout, stderr, session)
}

func applyScenarioPlan(ctx context.Context, root, scenarioName, sudoMode string, baseline Inspection, stdout, stderr io.Writer, session setupprivilege.A2AssetCommitSession) error {
	plan, path, found, err := LoadScenarioPlan(root, scenarioName)
	if err != nil || !found {
		return err
	}
	release, err := artifactlock.Acquire("scenario-setup-assets:" + scenarioName)
	if err != nil {
		return fmt.Errorf("acquire scenario asset setup lock: %w", err)
	}
	defer release()
	inspection, err := Inspect(ctx, root, plan, path)
	if err != nil {
		return err
	}
	if baseline.DestinationDevice != inspection.DestinationDevice {
		return fmt.Errorf("output filesystem changed after setup review; refusing to provision images")
	}
	if baseline.StagingDevice != inspection.StagingDevice {
		return fmt.Errorf("staging filesystem changed after setup review; refusing to provision images")
	}
	packageGrowth, currentDestinationFree, err := measurePackageGrowth(plan, baseline, inspection)
	if err != nil {
		return err
	}
	if packageGrowth > plan.MaximumGrowthBytes {
		return fmt.Errorf("stop: A2 host-tool installation consumed %d bytes; cap is %d", packageGrowth, plan.MaximumGrowthBytes)
	}
	if currentDestinationFree < plan.MinimumFreeBytes {
		return fmt.Errorf("stop: output filesystem has %d free bytes, below the %d-byte reserve", currentDestinationFree, plan.MinimumFreeBytes)
	}
	if inspection.AlreadyReady {
		_, _ = fmt.Fprintln(stdout, "[INFO]    Canonical image manifest and pinned images are already verified; no asset changes are needed.")
		return nil
	}
	if len(inspection.Stops) > 0 {
		return fmt.Errorf("asset plan stop condition: %s", strings.Join(inspection.Stops, "; "))
	}
	for _, reviewed := range baseline.Images {
		for _, current := range inspection.Images {
			if reviewed.FileName == current.FileName && reviewed.SizeBytes != current.SizeBytes {
				return fmt.Errorf("image %s changed size after dry-run review: %d -> %d", reviewed.FileName, reviewed.SizeBytes, current.SizeBytes)
			}
		}
	}
	return applyWithSession(ctx, root, plan, path, sudoMode, baseline, inspection, packageGrowth, stdout, stderr, session)
}

func measurePackageGrowth(plan Plan, baseline, current Inspection) (uint64, uint64, error) {
	destBase, err := nearestExistingDirectory(plan.OutputDirectory)
	if err != nil {
		return 0, 0, err
	}
	stageBase := assetTempDirectory()
	destFree, err := freeBytes(destBase)
	if err != nil {
		return 0, 0, err
	}
	stageFree, err := freeBytes(stageBase)
	if err != nil {
		return 0, 0, err
	}
	destDevice, err := filesystemDevice(destBase)
	if err != nil {
		return 0, 0, err
	}
	stageDevice, err := filesystemDevice(stageBase)
	if err != nil {
		return 0, 0, err
	}
	if destDevice != current.DestinationDevice || stageDevice != current.StagingDevice {
		return 0, 0, fmt.Errorf("filesystem identity changed during A2 setup")
	}
	growth := positiveDelta(baseline.DestinationFreeBytes, destFree)
	if destDevice != stageDevice {
		growth += positiveDelta(baseline.StagingFreeBytes, stageFree)
	}
	return growth, destFree, nil
}

func positiveDelta(before, after uint64) uint64 {
	if before <= after {
		return 0
	}
	return before - after
}

func apply(ctx context.Context, root string, plan Plan, planPath, sudoMode string, baseline, initial Inspection, packageGrowth uint64, stdout, stderr io.Writer) error {
	return applyWithSession(ctx, root, plan, planPath, sudoMode, baseline, initial, packageGrowth, stdout, stderr, nil)
}

func applyWithSession(ctx context.Context, root string, plan Plan, planPath, sudoMode string, baseline, initial Inspection, packageGrowth uint64, stdout, stderr io.Writer, session setupprivilege.A2AssetCommitSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if session != nil && runtime.GOOS != "linux" {
		return fmt.Errorf("A2 asset commit through the setup privilege session is unsupported on %s", runtime.GOOS)
	}
	if initial.verifiedChecksumFingerprint == "" {
		return fmt.Errorf("signed checksum metadata was not verified during inspection")
	}
	stage, stageToken, err := createStageDirectory(session != nil)
	if err != nil {
		return fmt.Errorf("create verified asset staging directory: %w", err)
	}
	defer os.RemoveAll(stage)
	imageRecords := make([]ImageRecord, 0, len(plan.Images))
	var stagedBytes uint64
	for _, image := range plan.Images {
		if err := ctx.Err(); err != nil {
			return err
		}
		destination := filepath.Join(plan.OutputDirectory, image.FileName)
		if _, err := os.Stat(destination); err == nil {
			digest, hashErr := fileSHA256(destination)
			if err := ctx.Err(); err != nil {
				return err
			}
			if hashErr != nil || !strings.EqualFold(digest, image.SHA256) {
				return fmt.Errorf("destination exists with a non-pinned digest; refusing to replace %s", destination)
			}
			imageRecords = append(imageRecords, ImageRecord{Path: destination, SHA256: image.SHA256, OS: image.OS, Arch: image.Arch, SourceURL: image.SourceURL, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)})
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect image destination %s: %w", destination, err)
		}
		stagePath := filepath.Join(stage, image.FileName)
		if err := downloadBounded(ctx, image.SourceURL, stagePath, plan.MaximumImageBytes); err != nil {
			return fmt.Errorf("download pinned image %s: %w", image.FileName, err)
		}
		info, err := os.Stat(stagePath)
		if err != nil {
			return err
		}
		if info.Size() <= 0 || uint64(info.Size()) > plan.MaximumImageBytes {
			return fmt.Errorf("image %s size %d exceeds the declared per-image limit", image.FileName, info.Size())
		}
		if expected, ok := findPlannedSize(initial, image.FileName); ok && uint64(info.Size()) != expected {
			return fmt.Errorf("image %s changed size after review: planned %d, received %d", image.FileName, expected, info.Size())
		}
		digest, err := fileSHA256(stagePath)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.EqualFold(digest, image.SHA256) {
			return fmt.Errorf("image %s SHA-256 mismatch: expected %s, got %s", image.FileName, image.SHA256, digest)
		}
		stagedBytes += uint64(info.Size())
		imageRecords = append(imageRecords, ImageRecord{Path: destination, SHA256: image.SHA256, OS: image.OS, Arch: image.Arch, SourceURL: image.SourceURL, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano)})
	}
	// Downloads and final copies coexist until verification and durable receipts
	// complete. Recheck actual free capacity after staging, on the destination
	// filesystem itself, before creating or copying any output image.
	destBase, err := nearestExistingDirectory(plan.OutputDirectory)
	if err != nil {
		return err
	}
	freeNow, err := freeBytes(destBase)
	if err != nil {
		return err
	}
	stageRoot := assetTempDirectory()
	destDev, err := filesystemDevice(destBase)
	if err != nil {
		return err
	}
	stageDev, err := filesystemDevice(stageRoot)
	if err != nil {
		return err
	}
	if destDev != baseline.DestinationDevice || stageDev != baseline.StagingDevice {
		return fmt.Errorf("stop: output or staging filesystem identity changed after review")
	}
	outputCopyBytes := stagedBytes + metadataGrowthAllowance
	if freeNow < outputCopyBytes || freeNow-outputCopyBytes < plan.MinimumFreeBytes {
		return fmt.Errorf("stop: destination filesystem would fall below %d free bytes during peak copy", plan.MinimumFreeBytes)
	}
	peakGrowth := packageGrowth + stagedBytes + stagedBytes + metadataGrowthAllowance
	if peakGrowth > plan.MaximumGrowthBytes {
		return fmt.Errorf("stop: A2 peak growth %d exceeds cap %d", peakGrowth, plan.MaximumGrowthBytes)
	}
	_, _ = fmt.Fprintf(stdout, "[INFO]    Signed checksum and image digests verified; installing %d pinned image(s) to %s.\n", len(imageRecords), plan.OutputDirectory)
	if session != nil {
		commit := setupprivilege.A2AssetReceipt{
			ChecksumFingerprint: initial.verifiedChecksumFingerprint,
			ChecksumFileSHA256:  initial.verifiedChecksumSHA256,
			SignatureFileSHA256: initial.verifiedSignatureSHA256,
			DestinationDevice:   baseline.DestinationDevice, StagingDevice: baseline.StagingDevice,
			FreeBytesBefore: baseline.DestinationFreeBytes, StagingFreeBytes: baseline.StagingFreeBytes,
			HostToolGrowthBytes: packageGrowth, ReserveBytes: plan.MinimumFreeBytes, GrowthLimitBytes: plan.MaximumGrowthBytes,
		}
		if err := session.CommitA2Assets(ctx, stageToken, commit); err != nil {
			return fmt.Errorf("commit verified A2 assets through setup privilege session: %w", err)
		}
	} else if _, err := os.Stat(plan.OutputDirectory); errors.Is(err, os.ErrNotExist) {
		if err := runPrivileged(ctx, sudoMode, stdout, stderr, "install", "-d", "-m", "0755", plan.OutputDirectory); err != nil {
			return fmt.Errorf("create image destination: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("inspect image destination: %w", err)
	}
	if session == nil {
		for _, image := range plan.Images {
			stagePath := filepath.Join(stage, image.FileName)
			if _, err := os.Stat(stagePath); errors.Is(err, os.ErrNotExist) {
				continue
			}
			destination := filepath.Join(plan.OutputDirectory, image.FileName)
			if err := runPrivileged(ctx, sudoMode, stdout, stderr, "cp", "--no-clobber", "--preserve=mode", "--", stagePath, destination); err != nil {
				return fmt.Errorf("install image %s: %w", image.FileName, err)
			}
			if err := runPrivileged(ctx, sudoMode, stdout, stderr, "chmod", "0444", destination); err != nil {
				return err
			}
			digest, err := fileSHA256(destination)
			if err != nil || !strings.EqualFold(digest, image.SHA256) {
				return fmt.Errorf("installed image %s did not retain its verified digest", destination)
			}
		}
	}
	if session == nil {
		freeAfter, err := freeBytes(plan.OutputDirectory)
		if err != nil {
			return err
		}
		if freeAfter < plan.MinimumFreeBytes {
			return fmt.Errorf("stop: output filesystem has %d free bytes after image writes, below the %d-byte reserve", freeAfter, plan.MinimumFreeBytes)
		}
		actualPeak := positiveDelta(baseline.DestinationFreeBytes, freeAfter)
		if baseline.DestinationDevice != baseline.StagingDevice {
			stageFreeAfter, stageErr := freeBytes(assetTempDirectory())
			if stageErr != nil {
				return stageErr
			}
			actualPeak += positiveDelta(baseline.StagingFreeBytes, stageFreeAfter)
		}
		actualPeak += metadataGrowthAllowance
		if actualPeak > peakGrowth {
			peakGrowth = actualPeak
		}
		if peakGrowth > plan.MaximumGrowthBytes {
			return fmt.Errorf("stop: observed A2 peak growth %d exceeds cap %d", peakGrowth, plan.MaximumGrowthBytes)
		}
		receipt := Receipt{Version: imageReceiptVersion, Plan: planPath, RecordedAt: time.Now().UTC().Format(time.RFC3339Nano), ChecksumSignature: "gpgv-validsig:" + initial.verifiedChecksumFingerprint, ChecksumURL: plan.ChecksumURL, ChecksumFileSHA256: initial.verifiedChecksumSHA256, SignatureFileSHA256: initial.verifiedSignatureSHA256, Images: imageRecords, HostTools: plan.HostTools, DestinationFilesystem: plan.OutputDirectory, DestinationDevice: baseline.DestinationDevice, StagingDevice: baseline.StagingDevice, FreeBytesBefore: baseline.DestinationFreeBytes, FreeBytesAfterImages: freeAfter, StagingFreeBytesBefore: baseline.StagingFreeBytes, HostToolGrowthBytes: packageGrowth, ImageStagingBytes: stagedBytes, ImageFinalBytes: stagedBytes, PeakGrowthBytes: peakGrowth, ReserveBytes: plan.MinimumFreeBytes, GrowthLimitBytes: plan.MaximumGrowthBytes}
		receiptBytes, err := json.MarshalIndent(receipt, "", "  ")
		if err != nil {
			return err
		}
		if err := writePrivilegedAtomic(ctx, sudoMode, plan.ReceiptPath, receiptBytes, stdout, stderr); err != nil {
			return fmt.Errorf("write durable image receipt: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	manifest := ImageManifest{SchemaVersion: imageManifestSchemaVersion, Note: "Canonical signed cloud images, pinned by SHA-256 for the scenario-to-cloud QEMU proving ground.", Images: imageRecords}
	manifestPath := filepath.Join(root, plan.ImageManifest)
	if err := writeManifestAtomic(manifestPath, manifest); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "[INFO]    Verified image manifest written to %s; durable receipt written to %s.\n", manifestPath, plan.ReceiptPath)
	return nil
}

func assetTempDirectory() string {
	if runtime.GOOS == "linux" {
		return "/tmp"
	}
	return os.TempDir()
}

func createStageDirectory(forWorker bool) (string, string, error) {
	const prefix = "vrooli-setup-assets-"
	if !forWorker {
		path, err := os.MkdirTemp(assetTempDirectory(), prefix)
		return path, "", err
	}
	for attempts := 0; attempts < 3; attempts++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return "", "", fmt.Errorf("create A2 staging token: %w", err)
		}
		token := hex.EncodeToString(random[:])
		path := filepath.Join("/tmp", prefix+token)
		if err := os.Mkdir(path, tuning.PermPrivateDir); err == nil {
			return path, token, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
	return "", "", errors.New("could not allocate a unique A2 staging directory")
}

func findPlannedSize(inspection Inspection, name string) (uint64, bool) {
	for _, image := range inspection.Images {
		if image.FileName == name {
			return image.SizeBytes, true
		}
	}
	return 0, false
}

func runPrivileged(ctx context.Context, mode string, stdout, stderr io.Writer, name string, args ...string) error {
	cmdName, cmdArgs, err := hostreqkit.WithSudo(mode, name, args)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Run()
}

func writePrivilegedAtomic(ctx context.Context, mode, destination string, data []byte, stdout, stderr io.Writer) error {
	stage, err := os.CreateTemp("", "vrooli-image-receipt-")
	if err != nil {
		return err
	}
	stageName := stage.Name()
	defer os.Remove(stageName)
	if _, err := stage.Write(data); err != nil {
		_ = stage.Close()
		return err
	}
	if err := stage.Sync(); err != nil {
		_ = stage.Close()
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	directory := filepath.Dir(destination)
	temporaryDestination := filepath.Join(directory, "."+filepath.Base(destination)+".tmp-"+filepath.Base(stageName))
	if err := runPrivileged(ctx, mode, stdout, stderr, "install", "-m", "0444", stageName, temporaryDestination); err != nil {
		return err
	}
	if err := runPrivileged(ctx, mode, stdout, stderr, "mv", "-fT", "--", temporaryDestination, destination); err != nil {
		return err
	}
	return nil
}

func writeManifestAtomic(path string, manifest ImageManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), tuning.PermDir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".qemu-images-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
