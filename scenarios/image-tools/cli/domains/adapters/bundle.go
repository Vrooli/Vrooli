package adapters

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// BundleSchema is the model-forge image-adapter handoff schema.
	BundleSchema = "model-variant-image-adapter-handoff/v1"
	// BundleReceiptSchema records an owner import of one bundle.
	BundleReceiptSchema = "image-tools.adapter-bundle-import/v1"
)

var bundleIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)

var bundleArchitectures = map[string]bool{
	"sd15": true, "sdxl": true, "flux": true, "z-image": true,
	"wan21": true, "wan22": true, "ltx23": true, "instruct-pix2pix": true,
	"qwen-image-edit": true, "longcat-image-edit": true,
}

// Bundle is the owner-side view of a Model Forge image adapter handoff. It is
// intentionally a separate type from the producer's package: image-tools owns
// import and does not link model-forge internals.
type Bundle struct {
	Schema     string         `json:"schema"`
	VariantID  string         `json:"variant_id"`
	JobID      string         `json:"job_id"`
	PlanSHA256 string         `json:"plan_sha256"`
	Artifact   BundleArtifact `json:"artifact"`
	Adapter    BundleAdapter  `json:"adapter"`
	Rights     BundleRights   `json:"rights"`
	Import     BundleImport   `json:"import"`
	CreatedAt  time.Time      `json:"created_at"`
}

type BundleArtifact struct {
	ModelID string `json:"model_id"`
	Format  string `json:"format"`
}

type BundleAdapter struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Kind         string      `json:"kind"`
	Architecture string      `json:"architecture"`
	ScaleRange   BundleScale `json:"scale_range"`
	Ready        bool        `json:"ready"`
	Enabled      bool        `json:"enabled"`
	Pending      string      `json:"pending,omitempty"`
}

type BundleScale struct {
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Default float64 `json:"default"`
}

type BundleRights struct {
	License        string `json:"license"`
	Classification string `json:"classification"`
	Ref            string `json:"ref,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
}

type BundleImport struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// BundleReceipt is written after the owner import succeeds. It never claims the
// adapter is ready; readiness still requires an attended execution proof.
type BundleReceipt struct {
	Schema           string    `json:"schema"`
	HandoffPath      string    `json:"handoff_path"`
	HandoffSHA256    string    `json:"handoff_sha256"`
	AdapterID        string    `json:"adapter_id"`
	Registered       bool      `json:"registered"`
	AlreadyInstalled bool      `json:"already_installed"`
	JobID            string    `json:"job_id,omitempty"`
	Ready            bool      `json:"ready"`
	Attested         bool      `json:"attested"`
	ImportedAt       time.Time `json:"imported_at"`
}

// LoadBundle verifies a Model Forge handoff and its referenced artifact. It
// fails closed on schema, identity, rights, readiness, size, or digest drift.
func LoadBundle(path string, now time.Time) (Bundle, string, error) {
	canonical, err := canonicalFile(path)
	if err != nil {
		return Bundle{}, "", err
	}
	// #nosec G304 -- canonical was validated as an absolute regular non-symlink file.
	body, err := os.ReadFile(canonical)
	if err != nil {
		return Bundle{}, "", err
	}
	var bundle Bundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		return Bundle{}, "", fmt.Errorf("decode adapter bundle: %w", err)
	}
	if bundle.Schema != BundleSchema {
		return Bundle{}, "", fmt.Errorf("adapter bundle schema must be %q", BundleSchema)
	}
	if strings.TrimSpace(bundle.VariantID) == "" || strings.TrimSpace(bundle.JobID) == "" {
		return Bundle{}, "", fmt.Errorf("adapter bundle needs variant_id and job_id")
	}
	if !bundleIDPattern.MatchString(bundle.Adapter.ID) {
		return Bundle{}, "", fmt.Errorf("adapter id %q is invalid", bundle.Adapter.ID)
	}
	if strings.TrimSpace(bundle.Adapter.Name) == "" {
		return Bundle{}, "", fmt.Errorf("adapter name is required")
	}
	if bundle.Adapter.Kind != "lora" {
		return Bundle{}, "", fmt.Errorf("adapter kind must be lora, got %q", bundle.Adapter.Kind)
	}
	if !bundleArchitectures[bundle.Adapter.Architecture] {
		return Bundle{}, "", fmt.Errorf("unsupported image architecture %q", bundle.Adapter.Architecture)
	}
	if bundle.Adapter.Ready {
		return Bundle{}, "", fmt.Errorf("adapter %s claims ready=true; import must not bypass the attended execution proof", bundle.Adapter.ID)
	}
	scale := bundle.Adapter.ScaleRange
	if scale.Min < 0 || scale.Max < scale.Min || scale.Default < scale.Min || scale.Default > scale.Max {
		return Bundle{}, "", fmt.Errorf("adapter scale range must satisfy min <= default <= max and min >= 0")
	}
	if strings.TrimSpace(bundle.Rights.License) == "" || strings.TrimSpace(bundle.Rights.Classification) == "" {
		return Bundle{}, "", fmt.Errorf("adapter bundle needs a rights license and classification")
	}
	if bundle.Import.Bytes <= 0 || !strings.EqualFold(filepath.Ext(bundle.Import.Path), ".safetensors") {
		return Bundle{}, "", fmt.Errorf("adapter bundle import must reference a non-empty .safetensors file")
	}
	if !filepath.IsAbs(bundle.Import.Path) || filepath.Clean(bundle.Import.Path) != bundle.Import.Path {
		return Bundle{}, "", fmt.Errorf("adapter artifact path must be canonical and absolute")
	}
	info, err := os.Lstat(bundle.Import.Path)
	if err != nil {
		return Bundle{}, "", fmt.Errorf("inspect adapter artifact: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return Bundle{}, "", fmt.Errorf("adapter artifact must be a regular non-symlink file")
	}
	if info.Size() != bundle.Import.Bytes {
		return Bundle{}, "", fmt.Errorf("adapter artifact is %d bytes, expected %d", info.Size(), bundle.Import.Bytes)
	}
	digest, err := fileDigest(bundle.Import.Path)
	if err != nil {
		return Bundle{}, "", err
	}
	if digest != bundle.Import.SHA256 {
		return Bundle{}, "", fmt.Errorf("adapter artifact digest mismatch (got %s)", digest)
	}
	handoffDigest, err := fileDigest(canonical)
	if err != nil {
		return Bundle{}, "", err
	}
	_ = now
	return bundle, handoffDigest, nil
}

// WriteReceipt writes an immutable import receipt next to the bundle.
func WriteReceipt(path string, receipt BundleReceipt) error {
	if receipt.Schema != BundleReceiptSchema {
		return fmt.Errorf("bundle receipt schema must be %q", BundleReceiptSchema)
	}
	body, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeReceiptAtomic(path, body)
}

func canonicalFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", fmt.Errorf("adapter bundle path must be canonical and absolute")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("adapter bundle must be a regular non-symlink file")
	}
	return path, nil
}

func fileDigest(path string) (string, error) {
	// #nosec G304 -- callers pass a canonical regular non-symlink file.
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func writeReceiptAtomic(path string, body []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".bundle-receipt-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
