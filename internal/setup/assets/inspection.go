package assets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/tuning"
)

func InspectScenarioPlan(ctx context.Context, root, scenarioName string) (Inspection, bool, error) {
	plan, path, found, err := LoadScenarioPlan(root, scenarioName)
	if err != nil || !found {
		return Inspection{}, found, err
	}
	inspection, err := Inspect(ctx, root, plan, path)
	return inspection, true, err
}

func PreviewScenarioPlan(ctx context.Context, root, scenarioName string, stdout io.Writer) error {
	inspection, found, err := InspectScenarioPlan(ctx, root, scenarioName)
	if err != nil || !found {
		return err
	}
	data, _ := json.MarshalIndent(inspection, "", "  ")
	_, _ = fmt.Fprintf(stdout, "[INFO]    Scenario asset plan (review only):\n%s\n", data)
	for _, stop := range inspection.Stops {
		return fmt.Errorf("asset plan stop condition: %s", stop)
	}
	return nil
}

func Inspect(ctx context.Context, root string, plan Plan, planPath string) (Inspection, error) {
	return inspect(ctx, root, plan, planPath, fetchAndVerifySums)
}

func inspect(ctx context.Context, root string, plan Plan, planPath string, fetchSums checksumFetcher) (Inspection, error) {
	inspection := Inspection{
		PlanPath: planPath, HostTools: append([]ToolPlan(nil), plan.HostTools...), Destination: plan.OutputDirectory,
		ChecksumSignature: "verify SHA256SUMS.gpg with gpgv and Canonical Ubuntu cloud-image keyring",
		Keyring:           plan.KeyringPath, ReserveBytes: plan.MinimumFreeBytes,
		GrowthLimitBytes: plan.MaximumGrowthBytes,
		Effects:          []string{"Install only missing declared images under " + plan.OutputDirectory + " with mode 0444", "Write the verified repository image manifest " + filepath.Join(root, plan.ImageManifest), "Write durable receipt " + plan.ReceiptPath},
		Stops:            []string{},
	}
	if _, err := exec.LookPath("gpgv"); err != nil {
		inspection.Stops = append(inspection.Stops, "gpgv is unavailable")
	}
	if info, err := os.Stat(plan.KeyringPath); err != nil || info.IsDir() {
		inspection.Stops = append(inspection.Stops, "Canonical Ubuntu cloud-image keyring is unavailable at "+plan.KeyringPath)
	}
	stageRoot := assetTempDirectory()
	stageDev, err := filesystemDevice(stageRoot)
	if err != nil {
		return inspection, fmt.Errorf("inspect staging filesystem %s: %w", stageRoot, err)
	}
	destBase, err := nearestExistingDirectory(plan.OutputDirectory)
	if err != nil {
		return inspection, err
	}
	destDev, err := filesystemDevice(destBase)
	if err != nil {
		return inspection, fmt.Errorf("inspect output filesystem %s: %w", destBase, err)
	}
	destFree, err := freeBytes(destBase)
	if err != nil {
		return inspection, err
	}
	stageFree, err := freeBytes(stageRoot)
	if err != nil {
		return inspection, err
	}
	inspection.DestinationFreeBytes = destFree
	if destFree > plan.MinimumFreeBytes {
		inspection.GrowthHeadroomBytes = destFree - plan.MinimumFreeBytes
	}
	inspection.DestinationDevice = destDev
	inspection.StagingFreeBytes = stageFree
	inspection.StagingDevice = stageDev
	inspection.SameFilesystem = stageDev == destDev
	manifestPath := filepath.Join(root, plan.ImageManifest)
	manifest, manifestErr := readManifestSafely(manifestPath)
	if manifestErr != nil {
		inspection.Stops = append(inspection.Stops, "existing image manifest cannot be read: "+manifestErr.Error())
	}
	missingBytes := uint64(0)
	allPresent := manifestErr == nil && manifestMatches(plan, manifest)
	receipt, receiptErr := readReceiptSafely(plan.ReceiptPath)
	if receiptErr != nil || !receiptMatches(plan, receipt) {
		allPresent = false
		if !errors.Is(receiptErr, os.ErrNotExist) {
			inspection.Stops = append(inspection.Stops, "existing durable receipt is invalid for the pinned asset plan; refusing to overwrite it")
		}
	} else {
		inspection.ChecksumSignature = receipt.ChecksumSignature
	}
	for _, image := range plan.Images {
		destination := filepath.Join(plan.OutputDirectory, image.FileName)
		entry := ImagePlan{FileName: image.FileName, SourceURL: image.SourceURL, SHA256: image.SHA256, Destination: destination, State: "would_download_verify_and_install"}
		existing, statErr := os.Lstat(destination)
		if statErr == nil {
			if existing.Mode()&os.ModeSymlink != 0 || !existing.Mode().IsRegular() {
				inspection.Stops = append(inspection.Stops, "existing destination is not a regular image file: "+destination)
				inspection.Images = append(inspection.Images, entry)
				continue
			}
			digest, hashErr := fileSHA256(destination)
			if hashErr != nil || !strings.EqualFold(digest, image.SHA256) {
				inspection.Stops = append(inspection.Stops, "existing destination image is not the pinned digest; refusing replacement: "+destination)
			} else {
				entry.State = "already_present_verified"
				if existing.Mode().Perm() != tuning.PermReadOnlyFile {
					inspection.Stops = append(inspection.Stops, "existing pinned image is not read-only (0444): "+destination)
				}
				if existing.Size() >= 0 {
					entry.SizeBytes = uint64(existing.Size())
				}
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			inspection.Stops = append(inspection.Stops, "cannot inspect destination image "+destination+": "+statErr.Error())
		} else {
			size, sizeErr := remoteSize(ctx, image.SourceURL)
			if sizeErr != nil {
				inspection.Stops = append(inspection.Stops, "cannot verify Canonical image size for "+image.FileName+": "+sizeErr.Error())
				continue
			}
			entry.SizeBytes = size
			if size > plan.MaximumImageBytes {
				inspection.Stops = append(inspection.Stops, fmt.Sprintf("image %s is %d bytes, over the per-image cap %d", image.FileName, size, plan.MaximumImageBytes))
			}
			missingBytes += size
			allPresent = false
		}
		inspection.Images = append(inspection.Images, entry)
	}
	if !allPresent {
		if verified, sigErr := fetchSums(ctx, plan); sigErr != nil {
			inspection.Stops = append(inspection.Stops, "signed Canonical checksum metadata verification failed: "+sigErr.Error())
		} else {
			inspection.ChecksumSignature = "verified by gpgv; signing fingerprint " + verified.fingerprint
			checksumsMatchPlan := true
			for _, image := range plan.Images {
				if got := verified.checksums[image.FileName]; !strings.EqualFold(got, image.SHA256) {
					inspection.Stops = append(inspection.Stops, "signed SHA256SUMS does not contain the pinned digest for "+image.FileName)
					checksumsMatchPlan = false
				}
			}
			if checksumsMatchPlan {
				inspection.verifiedChecksumFingerprint = verified.fingerprint
				inspection.verifiedChecksumSHA256 = verified.checksumSHA256
				inspection.verifiedSignatureSHA256 = verified.signatureSHA256
			}
		}
	}
	inspection.Effects = append(inspection.Effects, "Verify the signed checksum list with gpgv before either image is accepted; verify both fixed SHA-256 digests before copy")
	inspection.Effects = append(inspection.Effects, "Image peak counts one complete staging copy plus destination copy when both paths share a filesystem, plus a 64 KiB receipt/manifest allowance")
	stagePeak := missingBytes
	outputPeak := missingBytes + metadataGrowthAllowance
	if stageDev == destDev {
		outputPeak += missingBytes
	}
	inspection.FinalGrowthBytes = missingBytes + metadataGrowthAllowance
	inspection.PeakGrowthBytes = stagePeak + missingBytes + metadataGrowthAllowance
	if inspection.PeakGrowthBytes > plan.MaximumGrowthBytes {
		inspection.Stops = append(inspection.Stops, fmt.Sprintf("A2 peak growth %d bytes exceeds the %d-byte cap", inspection.PeakGrowthBytes, plan.MaximumGrowthBytes))
	}
	if destFree < outputPeak || destFree-outputPeak < plan.MinimumFreeBytes {
		inspection.Stops = append(inspection.Stops, fmt.Sprintf("output filesystem would have less than the required %d free bytes after the %d-byte peak", plan.MinimumFreeBytes, outputPeak))
	}
	if stageFree < stagePeak {
		inspection.Stops = append(inspection.Stops, fmt.Sprintf("staging filesystem has %d free bytes; %d are needed for verified download staging", stageFree, stagePeak))
	}
	if manifestErr == nil && !manifestMatches(plan, manifest) && len(manifest.Images) > 0 {
		inspection.Stops = append(inspection.Stops, "existing qemu image manifest contains a different image set; refusing to overwrite it")
	}
	inspection.AlreadyReady = allPresent && manifestErr == nil && manifestMatches(plan, manifest) && receiptErr == nil && receiptMatches(plan, receipt) && len(inspection.Stops) == 0
	return inspection, nil
}

// ValidateInitialHeadroom reserves the entire approved A2 growth budget before
// any package installation begins. Apply later measures actual package growth
// and combines it with the image staging/copy peak before writing images.
func ValidateInitialHeadroom(plan Plan, inspection Inspection) error {
	if inspection.DestinationFreeBytes < plan.MinimumFreeBytes {
		return fmt.Errorf("output filesystem has %d free bytes; A2 requires at least %d", inspection.DestinationFreeBytes, plan.MinimumFreeBytes)
	}
	if inspection.GrowthHeadroomBytes < plan.MaximumGrowthBytes {
		return fmt.Errorf("output filesystem has %d bytes of headroom above the reserve; A2 requires the full %d-byte growth budget before setup", inspection.GrowthHeadroomBytes, plan.MaximumGrowthBytes)
	}
	return nil
}

func ValidateToolPreview(plan Plan, report hostreqkit.Report) error {
	if report.Host.OS != "linux" || (report.Host.PackageManager != "apt" && report.Host.PackageManager != "apt-get") {
		return fmt.Errorf("A2 setup supports only the reviewed Linux/apt host package path")
	}
	actual := make(map[string]string, len(report.Tools))
	for _, tool := range report.Tools {
		actual[tool.Name] = tool.PackageName
	}
	if len(actual) != len(plan.HostTools) {
		return fmt.Errorf("scenario host requirements contain %d tools; A2 approves exactly %d", len(actual), len(plan.HostTools))
	}
	if len(report.Safeguards) != 0 {
		return fmt.Errorf("scenario setup includes %d unapproved safeguard changes", len(report.Safeguards))
	}
	for _, expected := range plan.HostTools {
		if got := actual[expected.Name]; got != expected.Package {
			return fmt.Errorf("host tool %s package preview changed: expected %s, got %s", expected.Name, expected.Package, got)
		}
	}
	return nil
}
