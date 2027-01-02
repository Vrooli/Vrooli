package releaseinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/retention"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"golang.org/x/mod/semver"
)

// RuntimeSelection requests a fixed, source-independent node. It grants
// no permission to provision a service, pair a computer or run a workload.
type RuntimeSelection struct {
	Target  publicbundle.Target
	Version string
	// Files selects already acquired media in place of a release URL.
	Files          string
	ReviewOnly     bool
	ReviewedSHA256 string
	// Repair allows replacing the currently selected generation only when
	// its verified bytes are missing or damaged. It never changes the
	// selected release, version or binding.
	Repair bool
}

// RuntimePlan counts what the bootstrap installer has acquired and what
// remains after review. No source tree, workload or developer tools.
type RuntimePlan struct {
	SchemaVersion    int                 `json:"schema_version"`
	Target           publicbundle.Target `json:"target"`
	Profile          string              `json:"profile"`
	Version          string              `json:"version"`
	Revision         string              `json:"revision"`
	ManifestSHA256   string              `json:"manifest_sha256"`
	Binding          string              `json:"binding"`
	RepositorySHA256 string              `json:"repository_sha256"`
	PreviousSHA256   string              `json:"previous_sha256,omitempty"`
	AcquiredBytes    uint64              `json:"acquired_bytes"`
	LocalBytes       uint64              `json:"local_bytes"`
	DownloadBytes    uint64              `json:"download_bytes"`
	RetainedBytes    uint64              `json:"retained_bytes"`
	ReuseBytes       uint64              `json:"reuse_bytes"`
	Repair           bool                `json:"repair,omitempty"`
	Volumes          []RuntimeVolume     `json:"volumes"`
	ReviewSHA256     string              `json:"review_sha256,omitempty"`
}

type RuntimeVolume struct {
	ID           string   `json:"id"`
	Uses         []string `json:"uses"`
	Drive        string   `json:"drive,omitempty"`
	FreeBytes    uint64   `json:"free_bytes"`
	PeakBytes    uint64   `json:"peak_bytes"`
	ReserveBytes uint64   `json:"reserve_bytes"`
}

const (
	runtimeProof     = ".release"
	runtimeDirectory = "managed"
	manifestLimit    = 16 << 20
	signatureLimit   = 16 << 10
	provenanceLimit  = 256 << 10
)

type runtimeRelease struct {
	signed   Manifest
	proof    map[string][]byte
	info     ReleaseInfo
	metadata publicbundle.RuntimeInfo
	digest   string
	layout   []byte
}

func hashBytes(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func readRegular(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return nil, fmt.Errorf("invalid file type or size for %s", filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return nil, errors.New("file identity changed during release verification")
	}
	b, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(b)) != st.Size() {
		return nil, errors.New("file changed during release verification")
	}
	return b, nil
}

func (o Options) validateRuntime() error {
	r := o.Runtime
	if r == nil || !publicbundle.RuntimeTarget(r.Target) || r.Target.OS != o.GOOS || r.Target.Arch != o.GOARCH || o.Profile != setupcontract.ProfileMinimal {
		return errors.New("the managed connection requires the minimal profile and the selected Windows x64 target")
	}
	if o.InstallSource || o.CLIOnly || o.RunSetup || o.SourceDir != "" || o.ResourceArtifactDir != "" {
		return errors.New("a runtime selection cannot install source, run setup or select other artifacts")
	}
	if !semver.IsValid(r.Version) || semver.Canonical(r.Version) != r.Version {
		return errors.New("select an exact release tag, for example v1.2.3")
	}
	if (!r.ReviewOnly || r.ReviewedSHA256 != "") && !isHexSHA256(r.ReviewedSHA256) {
		return errors.New("invalid runtime review digest")
	}
	if r.Files != "" {
		if o.ReleaseBaseURL != "" || o.Download != nil {
			return errors.New("choose either local runtime files or one release address")
		}
		if err := checkRuntimePath(r.Files); err != nil {
			return err
		}
	} else {
		u, err := url.Parse(o.ReleaseBaseURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("a managed release needs a credential-free HTTPS release address")
		}
	}
	for _, path := range []string{o.Home, o.InstallDir} {
		if err := checkRuntimePath(path); err != nil {
			return err
		}
	}
	return nil
}

func checkRuntimePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.HasPrefix(filepath.VolumeName(path), `\\`) {
		return errors.New("managed storage requires a local, absolute path")
	}
	for root := path; ; root = filepath.Dir(root) {
		info, err := os.Lstat(root)
		if err == nil {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("managed storage is redirected or not a directory")
			}
			resolved, err := filepath.EvalSymlinks(root)
			if err != nil || !strings.EqualFold(root, resolved) {
				return errors.New("managed storage is redirected")
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) || root == filepath.Dir(root) {
			return err
		}
	}
}

func runtimeBinding(home, base string, target publicbundle.Target, anchor []byte) (string, error) {
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal([]string{"runtime-v1", principal, home, base, target.OS, target.Arch, hashBytes(bytes.TrimSpace(anchor))})
	if err != nil {
		return "", err
	}
	return hashBytes(raw), nil
}

// Only the public key compiled into the release verifier can establish the
// trust anchor. Do not rely on an adjacent manifest or a writable receipt.
func (r *runtimeRelease) authenticate(target publicbundle.Target, anchor []byte) error {
	raw := r.proof[ManifestAsset]
	if err := verifySignature(raw, r.proof[SignatureAsset], anchor); err != nil {
		return err
	}
	m, err := parseManifest(raw)
	if err != nil {
		return err
	}
	if err := validateNodeBundleManifest(m, target); err != nil {
		return err
	}
	for _, name := range []string{InfoAsset, publicbundle.RuntimeAssetName(target)} {
		if m[name] == "" {
			return fmt.Errorf("this release does not include the required %s", name)
		}
	}
	r.signed, r.digest = m, hashBytes(raw)
	return nil
}

func (r *runtimeRelease) readInfo(version string, target publicbundle.Target) error {
	raw := r.proof[InfoAsset]
	if hashBytes(raw) != r.signed[InfoAsset] {
		return errors.New("release provenance does not match its signed digest")
	}
	info, err := loadReleaseInfo(raw)
	if err != nil {
		return err
	}
	if err := validateReleaseInfo(info, r.signed, target); err != nil {
		return err
	}
	if info.Version != version || info.Channel != ChannelRelease || info.Dirty || !semver.IsValid(version) || semver.Canonical(version) != version {
		return errors.New("runtime selection requires the exact clean fixed release")
	}
	r.info = info
	return nil
}

func (r *runtimeRelease) readIndex(target publicbundle.Target) error {
	name := publicbundle.RuntimeAssetName(target)
	raw := r.proof[name]
	if hashBytes(raw) != r.signed[name] {
		return errors.New("runtime selection does not match the signed digest")
	}
	metadata, err := publicbundle.ReadRuntimeInfo(raw, target, r.info.Version, r.signed)
	if err != nil {
		return err
	}
	var fingerprint string
	for _, f := range metadata.Files() {
		if strings.HasSuffix(f.Asset, publicbundle.SidecarSuffix) {
			if fingerprint == "" {
				fingerprint = r.signed[f.Asset]
			}
			if r.signed[f.Asset] != fingerprint {
				return errors.New("the selected commands, agent and companion have different build fingerprints")
			}
		}
	}
	contract, err := repocontract.Parse(metadata.Documents[".vrooli/repo-contract.json"])
	if err != nil {
		return err
	}
	if contract.RuntimeHomeDirName() != ".vrooli" || len(contract.RuntimeHomeEnvOverrides()) > 0 {
		return errors.New("unsupported managed runtime home")
	}
	r.layout, err = contract.RuntimeHomeSnapshot()
	if err != nil {
		return err
	}
	r.metadata = metadata
	return nil
}

func (o Options) fetchRuntime(ctx context.Context, asset, path string, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.Runtime.Files != "" {
		source := filepath.Join(o.Runtime.Files, asset)
		st, err := os.Lstat(source)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
			return fmt.Errorf("missing, redirected or oversized local asset %s", asset)
		}
		return copyBootstrap(source, path, st.Size())
	}
	address := joinReleaseURL(o.ReleaseBaseURL, asset)
	if o.Download != nil {
		return o.Download(address, path)
	}
	return download(ctx, address, path, limit)
}

func (o Options) runtimeBootstrap(ctx context.Context, anchor []byte) (runtimeRelease, error) {
	var r runtimeRelease
	if err := o.validateRuntime(); err != nil {
		return r, err
	}
	target := o.Runtime.Target
	key, err := readRegular(o.PublicKeyPath, signatureLimit)
	if err != nil || !bytes.Equal(bytes.TrimSpace(key), bytes.TrimSpace(anchor)) {
		return r, errors.New("unexpected managed release public key")
	}
	raw, err := readRegular(o.ManifestPath, manifestLimit)
	if err != nil {
		return r, err
	}
	sig, err := readRegular(o.SignaturePath, signatureLimit)
	if err != nil {
		return r, err
	}
	r.proof = map[string][]byte{ManifestAsset: raw, SignatureAsset: sig}
	if err := r.authenticate(target, anchor); err != nil {
		return r, err
	}
	for _, f := range publicbundle.RuntimeFilesForSchema(publicbundle.RuntimeSchemaV1, target) {
		if path := o.bootstrapPath(f.Asset); path != "" {
			if err := r.signed.VerifyFile(f.Asset, path); err != nil {
				return r, err
			}
		}
	}
	dir, err := os.MkdirTemp("", "vrooli-runtime-review-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	fetch := func(name string, limit int64) error {
		dest := filepath.Join(dir, name)
		if err := o.fetchRuntime(ctx, name, dest, limit); err != nil {
			return err
		}
		data, err := readRegular(dest, limit)
		if err == nil {
			r.proof[name] = data
		}
		return err
	}

	if err := fetch(InfoAsset, provenanceLimit); err != nil {
		return r, err
	}
	if err := r.readInfo(o.Runtime.Version, target); err != nil {
		return r, err
	}
	if err := fetch(publicbundle.RuntimeAssetName(target), publicbundle.MaxRuntimeInfoBytes); err != nil {
		return r, err
	}
	if err := r.readIndex(target); err != nil {
		return r, err
	}
	return r, ctx.Err()
}

func (o Options) bootstrapPath(asset string) string {
	cli := publicbundle.CLIAssetName(o.Runtime.Target)
	switch asset {
	case cli:
		return o.BinaryPath
	case cli + publicbundle.SidecarSuffix:
		if o.SidecarPath != "" {
			return o.SidecarPath
		}
		return o.BinaryPath + publicbundle.SidecarSuffix
	}
	return ""
}

func (p *RuntimePlan) addVolume(path, purpose string, bytes, names uint64) error {
	id, unit, err := retention.VolumeAt(path)
	if err != nil {
		return err
	}
	cost := bytes + unit*names
	for i := range p.Volumes {
		if p.Volumes[i].ID == id {
			p.Volumes[i].PeakBytes += cost
			p.Volumes[i].Uses = append(p.Volumes[i].Uses, purpose)
			return nil
		}
	}
	free, err := retention.FreeSpace(path)
	if err != nil || free < 0 {
		return errors.New("unable to confirm disk space for the managed connection")
	}
	v := RuntimeVolume{ID: id, Uses: []string{purpose}, FreeBytes: uint64(free), PeakBytes: cost, ReserveBytes: 50 << 20}
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		v.Drive = strings.ToUpper(volume)
	}
	p.Volumes = append(p.Volumes, v)
	return nil
}

func (p RuntimePlan) digest() (string, error) {
	p.ReviewSHA256 = ""
	p.Volumes = slices.Clone(p.Volumes)
	for i := range p.Volumes {
		p.Volumes[i].FreeBytes = 0
	}
	raw, err := json.Marshal(p)
	return hashBytes(raw), err
}

func (p RuntimePlan) fits() error {
	for _, v := range p.Volumes {
		required := v.PeakBytes + v.ReserveBytes
		if v.FreeBytes < required {
			where := strings.Join(v.Uses, " and ")
			if v.Drive != "" {
				where += " on " + v.Drive
			}
			return fmt.Errorf("free %d more bytes for %s. This needs %d bytes free including a %d-byte reserve. %d bytes are available", required-v.FreeBytes, where, required, v.ReserveBytes, v.FreeBytes)
		}
	}
	return nil
}
