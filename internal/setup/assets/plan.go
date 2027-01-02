// Package assets owns signed, bounded asset provisioning through project setup.
// Plans are scenario-owned declarations; execution and capacity policy stay in
// the canonical setup layer so image acquisition never becomes a private host
// installer.
package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	planName                   = "setup-assets.json"
	metadataGrowthAllowance    = uint64(64 * 1024)
	assetPlanVersion           = 1
	aptPackageManager          = "apt"
	imageManifestSchemaVersion = 1
	imageReceiptVersion        = 1
)

type Plan struct {
	Version            int        `json:"version"`
	OutputDirectory    string     `json:"output_directory"`
	ImageManifest      string     `json:"image_manifest"`
	ReceiptPath        string     `json:"receipt_path"`
	ChecksumURL        string     `json:"checksum_url"`
	SignatureURL       string     `json:"signature_url"`
	KeyringPath        string     `json:"keyring_path"`
	MinimumFreeBytes   uint64     `json:"minimum_free_bytes"`
	MaximumGrowthBytes uint64     `json:"maximum_growth_bytes"`
	MaximumImageBytes  uint64     `json:"maximum_image_bytes"`
	HostTools          []ToolPlan `json:"host_tools"`
	Images             []Image    `json:"images"`
}

type ToolPlan struct {
	Name           string   `json:"name"`
	PackageManager string   `json:"package_manager"`
	Package        string   `json:"package"`
	Command        []string `json:"command"`
}

type Image struct {
	FileName  string `json:"file_name"`
	SHA256    string `json:"sha256"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	SourceURL string `json:"source_url"`
}

type ImageRecord struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	SourceURL  string `json:"source_url"`
	RecordedAt string `json:"recorded_at"`
}

type ImageManifest struct {
	SchemaVersion int           `json:"schema_version"`
	Note          string        `json:"note,omitempty"`
	Images        []ImageRecord `json:"images"`
}

type Receipt struct {
	Version                int           `json:"version"`
	Plan                   string        `json:"plan"`
	RecordedAt             string        `json:"recorded_at"`
	ChecksumSignature      string        `json:"checksum_signature"`
	ChecksumURL            string        `json:"checksum_url"`
	ChecksumFileSHA256     string        `json:"checksum_file_sha256"`
	SignatureFileSHA256    string        `json:"signature_file_sha256"`
	Images                 []ImageRecord `json:"images"`
	HostTools              []ToolPlan    `json:"host_tools"`
	DestinationFilesystem  string        `json:"destination_filesystem"`
	DestinationDevice      uint64        `json:"destination_device_id"`
	StagingDevice          uint64        `json:"staging_device_id"`
	FreeBytesBefore        uint64        `json:"free_bytes_before"`
	FreeBytesAfterImages   uint64        `json:"free_bytes_after_images_before_receipt"`
	StagingFreeBytesBefore uint64        `json:"staging_free_bytes_before"`
	HostToolGrowthBytes    uint64        `json:"host_tool_growth_bytes"`
	ImageStagingBytes      uint64        `json:"image_staging_bytes"`
	ImageFinalBytes        uint64        `json:"image_final_bytes"`
	PeakGrowthBytes        uint64        `json:"peak_growth_bytes"`
	ReserveBytes           uint64        `json:"reserve_bytes"`
	GrowthLimitBytes       uint64        `json:"growth_limit_bytes"`
}

type verifiedChecksumMetadata struct {
	checksums       map[string]string
	fingerprint     string
	checksumSHA256  string
	signatureSHA256 string
}

type checksumFetcher func(context.Context, Plan) (verifiedChecksumMetadata, error)

type Inspection struct {
	PlanPath             string      `json:"plan_path"`
	HostTools            []ToolPlan  `json:"host_tools"`
	Destination          string      `json:"destination"`
	Images               []ImagePlan `json:"images"`
	ChecksumSignature    string      `json:"checksum_signature"`
	Keyring              string      `json:"keyring"`
	DestinationFreeBytes uint64      `json:"destination_free_bytes"`
	GrowthHeadroomBytes  uint64      `json:"growth_headroom_above_reserve_bytes"`
	DestinationDevice    uint64      `json:"destination_device_id"`
	StagingFreeBytes     uint64      `json:"staging_free_bytes"`
	StagingDevice        uint64      `json:"staging_device_id"`
	SameFilesystem       bool        `json:"same_filesystem_for_staging_and_output"`
	PeakGrowthBytes      uint64      `json:"peak_growth_bytes"`
	FinalGrowthBytes     uint64      `json:"final_growth_bytes"`
	ReserveBytes         uint64      `json:"reserve_bytes"`
	GrowthLimitBytes     uint64      `json:"growth_limit_bytes"`
	Effects              []string    `json:"effects"`
	Stops                []string    `json:"stop_conditions"`
	AlreadyReady         bool        `json:"already_ready"`
	// Verified checksum proof is kept in-process and excluded from preview JSON.
	verifiedChecksumFingerprint string `json:"-"`
	verifiedChecksumSHA256      string `json:"-"`
	verifiedSignatureSHA256     string `json:"-"`
}

type ImagePlan struct {
	FileName    string `json:"file_name"`
	SourceURL   string `json:"source_url"`
	SHA256      string `json:"sha256"`
	SizeBytes   uint64 `json:"size_bytes"`
	Destination string `json:"destination"`
	State       string `json:"state"`
}

func LoadScenarioPlan(root, scenarioName string) (Plan, string, bool, error) {
	path := filepath.Join(root, "scenarios", scenarioName, ".vrooli", planName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Plan{}, path, false, nil
	}
	if err != nil {
		return Plan{}, path, false, fmt.Errorf("read asset plan %s: %w", path, err)
	}
	var plan Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return Plan{}, path, true, fmt.Errorf("decode asset plan %s: %w", path, err)
	}
	if err := plan.Validate(); err != nil {
		return Plan{}, path, true, fmt.Errorf("validate asset plan %s: %w", path, err)
	}
	return plan, path, true, nil
}

func (p Plan) Validate() error {
	if p.Version != assetPlanVersion || len(p.Images) == 0 {
		return fmt.Errorf("asset plan version 1 and at least one image are required")
	}
	if !filepath.IsAbs(p.OutputDirectory) || !filepath.IsAbs(p.ReceiptPath) || strings.TrimSpace(p.ImageManifest) == "" {
		return fmt.Errorf("asset output directory and receipt must be absolute; image manifest must be repo-relative")
	}
	if filepath.Clean(p.OutputDirectory) != "/var/lib/vm" || filepath.Clean(p.ReceiptPath) != "/var/lib/vm/qemu-image-setup-receipt.json" || filepath.Clean(p.ImageManifest) != filepath.Join("scenarios", "scenario-to-cloud", "certification", "lanes", "qemu-images.json") {
		return fmt.Errorf("A2 image destinations must remain /var/lib/vm and the scenario-to-cloud QEMU manifest")
	}
	if p.MinimumFreeBytes == 0 || p.MaximumGrowthBytes == 0 || p.MaximumImageBytes == 0 {
		return fmt.Errorf("asset free-space, growth, and per-image limits are required")
	}
	if p.MinimumFreeBytes < 120_000_000_000 || p.MaximumGrowthBytes > 25_000_000_000 || p.MaximumImageBytes > 734_003_200 {
		return fmt.Errorf("A2 asset plan cannot lower the 120 GB reserve or widen the 25 GB / 700 MiB growth limits")
	}
	if len(p.HostTools) != 3 {
		return fmt.Errorf("A2 plan must contain exactly the three approved host tools")
	}
	toolNames := map[string]bool{}
	for _, tool := range p.HostTools {
		if tool.Name == "" || tool.PackageManager != aptPackageManager || tool.Package == "" || toolNames[tool.Name] {
			return fmt.Errorf("A2 host tools must be unique, exact apt package plans")
		}
		toolNames[tool.Name] = true
		if strings.Join(tool.Command, " ") != "apt-get install -y "+tool.Package {
			return fmt.Errorf("host tool %s command must be apt-get install -y %s", tool.Name, tool.Package)
		}
	}
	for name, pkg := range map[string]string{"qemu": "qemu-system-x86", "qemu-arm": "qemu-system-arm", "cloud-localds": "cloud-image-utils"} {
		found := false
		for _, tool := range p.HostTools {
			if tool.Name == name && tool.Package == pkg {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("A2 host tool plan is missing exact owner %s → %s", name, pkg)
		}
	}
	if !strings.HasPrefix(p.ChecksumURL, "https://cloud-images.ubuntu.com/") || !strings.HasPrefix(p.SignatureURL, "https://cloud-images.ubuntu.com/") {
		return fmt.Errorf("checksum metadata must use Canonical's HTTPS cloud-images.ubuntu.com origin")
	}
	if !strings.HasSuffix(p.ChecksumURL, "/SHA256SUMS") || p.SignatureURL != p.ChecksumURL+".gpg" {
		return fmt.Errorf("checksum URL must name SHA256SUMS and its matching .gpg signature")
	}
	const release = "https://cloud-images.ubuntu.com/releases/noble/release-20261017/"
	if p.ChecksumURL != release+"SHA256SUMS" || p.KeyringPath != "/usr/share/keyrings/ubuntu-cloudimage-keyring.gpg" {
		return fmt.Errorf("A2 checksum release and Canonical keyring must match the approved packet")
	}
	if !filepath.IsAbs(p.KeyringPath) {
		return fmt.Errorf("Canonical keyring path must be absolute")
	}
	if err := rejectSymlinkComponents(p.OutputDirectory); err != nil {
		return fmt.Errorf("unsafe image output path: %w", err)
	}
	seen := map[string]bool{}
	for _, image := range p.Images {
		if filepath.Base(image.FileName) != image.FileName || image.FileName == "." || image.FileName == ".." || seen[image.FileName] {
			return fmt.Errorf("image filenames must be unique basenames")
		}
		seen[image.FileName] = true
		if len(image.SHA256) != sha256.Size*2 {
			return fmt.Errorf("image %s must declare a SHA-256 digest", image.FileName)
		}
		if _, err := hex.DecodeString(image.SHA256); err != nil {
			return fmt.Errorf("image %s has invalid SHA-256: %w", image.FileName, err)
		}
		parsed, err := url.Parse(image.SourceURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host != "cloud-images.ubuntu.com" || filepath.Base(parsed.Path) != image.FileName {
			return fmt.Errorf("image %s must use its exact Canonical HTTPS release URL", image.FileName)
		}
		checksum, _ := url.Parse(p.ChecksumURL)
		if filepath.Dir(parsed.Path) != filepath.Dir(checksum.Path) {
			return fmt.Errorf("image %s and signed SHA256SUMS must come from the same pinned release directory", image.FileName)
		}
		if image.SourceURL != release+image.FileName {
			return fmt.Errorf("image %s must use the packet-pinned Canonical release URL", image.FileName)
		}
	}
	if len(p.Images) != 2 {
		return fmt.Errorf("A2 image plan must contain exactly the two approved pinned images")
	}
	pinnedImages := map[string]Image{
		"ubuntu-24.04-server-cloudimg-amd64.img": {FileName: "ubuntu-24.04-server-cloudimg-amd64.img", SHA256: "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94", OS: "ubuntu-24.04", Arch: "amd64"},
		"ubuntu-24.04-server-cloudimg-arm64.img": {FileName: "ubuntu-24.04-server-cloudimg-arm64.img", SHA256: "50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e", OS: "ubuntu-24.04", Arch: "arm64"},
	}
	for _, image := range p.Images {
		pinned, ok := pinnedImages[image.FileName]
		if !ok || !strings.EqualFold(image.SHA256, pinned.SHA256) || image.OS != pinned.OS || image.Arch != pinned.Arch {
			return fmt.Errorf("A2 image %s does not match the approved Ubuntu 24.04 digest and architecture", image.FileName)
		}
	}
	return nil
}
