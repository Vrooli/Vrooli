// Package ffmpeg owns the optional Windows x64 portable FFmpeg + FFprobe
// profile. It verifies one versioned user-only root, preserves existing system
// installs, and never changes PATH or the registry.
package ffmpeg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
)

const (
	ToolName     = "ffmpeg-portable"
	ProfileID    = "gyan-ffmpeg-9.1-essentials-windows-x64"
	Version      = "9.1"
	VersionDir   = "9.1-windows-x64"
	PlatformOS   = "windows"
	PlatformArch = "amd64"
	BuildLabel   = "9.1-essentials_build-www.gyan.dev"

	SourceURL     = "https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.1-essentials_build.zip"
	ArchiveSHA256 = "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd"
	ArchiveSize   = int64(119467219)
	ArchiveFormat = "zip"
	ArchiveRoot   = "ffmpeg-9.1-essentials_build"

	ArchiveEntries       = int64(49)
	ArchiveFiles         = int64(45)
	ArchiveDirectories   = int64(4)
	ArchiveExpandedBytes = int64(345175907)
	ArchiveMaxEntryBytes = int64(112080896)

	FFmpegMember  = "ffmpeg-9.1-essentials_build/bin/ffmpeg.exe"
	FFmpegPath    = "bin/ffmpeg.exe"
	FFmpegSHA256  = "ed8f66cb877087a96f5bbb40a2944f0e764f2ad8870d5cb647360d912e62bc07"
	FFmpegSize    = int64(110590976)
	FFprobeMember = "ffmpeg-9.1-essentials_build/bin/ffprobe.exe"
	FFprobePath   = "bin/ffprobe.exe"
	FFprobeSHA256 = "df0199f606faa88e9ad192732a7c3987acfb647663534c297772e17730611a08"
	FFprobeSize   = int64(110374912)
	LicenseMember = "ffmpeg-9.1-essentials_build/LICENSE"
	LicensePath   = "LICENSE"
	LicenseSHA256 = "8ceb4b9ee5adedde47b31e975c1d90c73ad27b6b165a1dcd80c7c545eb65b903"
	LicenseSize   = int64(35147)
	ReadmeMember  = "ffmpeg-9.1-essentials_build/README.txt"
	ReadmePath    = "README.txt"
	ReadmeSHA256  = "693a04eb542211fceb84169b073578311c0fed751d716ff90806e0818c71e780"
	ReadmeSize    = int64(43002)

	TreeSHA256 = "22c362951f7eff7dbca9c8b43da9788f0b3f3acd61ca29b80406013ab50f3bcc"
	TreeBytes  = int64(221044037)
	LicenseID  = "GPL-3.0-or-later; FFmpeg GPLv3 build notice retained"
)

// Artifact contains only content identity. Paths and observation time are
// resolved by the owner, so they do not affect identity.
type Artifact struct {
	ProfileID            string
	ToolName             string
	Version              string
	Platform             string
	Architecture         string
	SourceURL            string
	ArchiveSHA256        string
	ArchiveSize          int64
	ArchiveFormat        string
	ArchiveRoot          string
	ArchiveEntries       int64
	ArchiveFiles         int64
	ArchiveDirectories   int64
	ArchiveExpandedBytes int64
	ArchiveMaxEntryBytes int64
	TreeSHA256           string
	TreeBytes            int64
	FFmpegMember         string
	FFmpegPath           string
	FFmpegSHA256         string
	FFmpegSize           int64
	FFprobeMember        string
	FFprobePath          string
	FFprobeSHA256        string
	FFprobeSize          int64
	LicenseMember        string
	LicensePath          string
	LicenseSHA256        string
	LicenseSize          int64
	ReadmeMember         string
	ReadmePath           string
	ReadmeSHA256         string
	ReadmeSize           int64
	LicenseID            string
	BuildLabel           string
}

// PinnedArtifact returns the owner-reviewed Windows x64 portable profile.
func PinnedArtifact() Artifact {
	return Artifact{
		ProfileID: ProfileID, ToolName: ToolName, Version: Version,
		Platform: PlatformOS, Architecture: PlatformArch,
		SourceURL: SourceURL, ArchiveSHA256: ArchiveSHA256, ArchiveSize: ArchiveSize,
		ArchiveFormat: ArchiveFormat, ArchiveRoot: ArchiveRoot,
		ArchiveEntries: ArchiveEntries, ArchiveFiles: ArchiveFiles,
		ArchiveDirectories: ArchiveDirectories, ArchiveExpandedBytes: ArchiveExpandedBytes,
		ArchiveMaxEntryBytes: ArchiveMaxEntryBytes,
		TreeSHA256:           TreeSHA256, TreeBytes: TreeBytes,
		FFmpegMember: FFmpegMember, FFmpegPath: FFmpegPath, FFmpegSHA256: FFmpegSHA256, FFmpegSize: FFmpegSize,
		FFprobeMember: FFprobeMember, FFprobePath: FFprobePath, FFprobeSHA256: FFprobeSHA256, FFprobeSize: FFprobeSize,
		LicenseMember: LicenseMember, LicensePath: LicensePath, LicenseSHA256: LicenseSHA256, LicenseSize: LicenseSize,
		ReadmeMember: ReadmeMember, ReadmePath: ReadmePath, ReadmeSHA256: ReadmeSHA256, ReadmeSize: ReadmeSize,
		LicenseID: LicenseID, BuildLabel: BuildLabel,
	}
}

// ArtifactIdentity is the stable identity used by host projections.
func ArtifactIdentity(a Artifact) string {
	identity := struct {
		ProfileID            string `json:"profile_id"`
		ToolName             string `json:"tool_name"`
		Version              string `json:"version"`
		Platform             string `json:"platform"`
		Architecture         string `json:"architecture"`
		SourceURL            string `json:"source_url"`
		ArchiveSHA256        string `json:"archive_sha256"`
		ArchiveSize          int64  `json:"archive_size_bytes"`
		ArchiveFormat        string `json:"archive_format"`
		ArchiveRoot          string `json:"archive_root"`
		ArchiveEntries       int64  `json:"archive_entries"`
		ArchiveExpandedBytes int64  `json:"archive_expanded_bytes"`
		TreeSHA256           string `json:"tree_sha256"`
		FFmpegMember         string `json:"ffmpeg_member"`
		FFmpegSHA256         string `json:"ffmpeg_sha256"`
		FFmpegSize           int64  `json:"ffmpeg_size_bytes"`
		FFprobeMember        string `json:"ffprobe_member"`
		FFprobeSHA256        string `json:"ffprobe_sha256"`
		FFprobeSize          int64  `json:"ffprobe_size_bytes"`
		LicenseMember        string `json:"license_member"`
		LicenseSHA256        string `json:"license_sha256"`
		LicenseSize          int64  `json:"license_size_bytes"`
		LicenseID            string `json:"license_id"`
	}{a.ProfileID, a.ToolName, a.Version, a.Platform, a.Architecture, a.SourceURL,
		a.ArchiveSHA256, a.ArchiveSize, a.ArchiveFormat, a.ArchiveRoot, a.ArchiveEntries,
		a.ArchiveExpandedBytes, a.TreeSHA256, a.FFmpegMember, a.FFmpegSHA256, a.FFmpegSize,
		a.FFprobeMember, a.FFprobeSHA256, a.FFprobeSize, a.LicenseMember, a.LicenseSHA256,
		a.LicenseSize, a.LicenseID}
	data, _ := json.Marshal(identity)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SupportedPlatform reports whether this pinned profile targets the platform.
func SupportedPlatform(goos, goarch string) bool {
	return goos == PlatformOS && goarch == PlatformArch
}

// State is the closed observation state of the managed portable root.
type State string

const (
	StateMissing   State = "missing"
	StateInstalled State = "installed"
	StateDrift     State = "drift"
	StateUnmanaged State = "unmanaged"
)

const (
	ActionInstall        = "install"
	ActionInstalled      = "installed"
	ActionAlreadyPresent = "already_present"
	ActionRemoved        = "removed"
)

var (
	ErrNotInstalled      = errors.New("ffmpeg portable profile is not installed")
	ErrUnmanaged         = errors.New("ffmpeg portable root is not managed by Vrooli")
	ErrDrift             = errors.New("ffmpeg portable root differs from the pinned profile")
	ErrApprovalRequired  = errors.New("ffmpeg portable action requires human approval with the reviewed digest")
	ErrPlanChanged       = errors.New("ffmpeg portable plan changed since review")
	ErrUnsupportedSource = errors.New("unsupported ffmpeg portable source")
	ErrExistingInstall   = errors.New("ffmpeg portable root already exists")
)

// SourceKind is the closed source offer: owner-pinned HTTPS or exact local zip.
type SourceKind string

const (
	SourceHTTPS    SourceKind = "https"
	SourceLocalZip SourceKind = "local_zip"
)

// Source selects the pinned HTTPS source (zero or Kind=https) or an exact local
// zip of the same identity. No arbitrary URL is accepted.
type Source struct {
	Kind SourceKind `json:"kind"`
	Path string     `json:"path,omitempty"`
}

// Inspection is the read-only host observation of the managed root.
type Inspection struct {
	ProfileID    string `json:"profile_id"`
	ToolName     string `json:"tool_name"`
	Version      string `json:"version"`
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	Root         string `json:"root"`
	State        State  `json:"state"`
	Owned        bool   `json:"owned"`
	FFmpegPath   string `json:"ffmpeg_path,omitempty"`
	FFprobePath  string `json:"ffprobe_path,omitempty"`
	LicensePath  string `json:"license_path,omitempty"`
	TreeSHA256   string `json:"tree_sha256,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

// Lookup returns both executables from one verified root. It never consults PATH.
type LookupResult struct {
	ProfileID   string `json:"profile_id"`
	Root        string `json:"root"`
	FFmpegPath  string `json:"ffmpeg_path"`
	FFprobePath string `json:"ffprobe_path"`
	LicensePath string `json:"license_path"`
	Version     string `json:"version"`
	TreeSHA256  string `json:"tree_sha256"`
}

// PlanFile is one retained payload member in a reviewed plan.
type PlanFile struct {
	Role          string `json:"role"`
	Path          string `json:"path"`
	ArchiveMember string `json:"archive_member"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"size_bytes"`
}

// PlanBounds records the exact archive bounds shown to the operator.
type PlanBounds struct {
	MaxArchiveBytes  int64 `json:"max_archive_bytes"`
	MaxEntries       int64 `json:"max_entries"`
	MaxExpandedBytes int64 `json:"max_expanded_bytes"`
	MaxEntryBytes    int64 `json:"max_entry_bytes"`
}

// PlanRequest selects the owner home and source offer.
type PlanRequest struct {
	Home   string `json:"home,omitempty"`
	Source Source `json:"source"`
}

// Plan is the immutable reviewed plan. ReviewedDigest binds all fields.
type InstallPlan struct {
	SchemaVersion        int        `json:"schema_version"`
	Action               string     `json:"action"`
	ProfileID            string     `json:"profile_id"`
	ToolName             string     `json:"tool_name"`
	Version              string     `json:"version"`
	Platform             string     `json:"platform"`
	Architecture         string     `json:"architecture"`
	ArtifactIdentity     string     `json:"artifact_identity"`
	Root                 string     `json:"root"`
	SourceKind           string     `json:"source_kind"`
	SourceURL            string     `json:"source_url,omitempty"`
	SourcePath           string     `json:"source_path,omitempty"`
	ArchiveSHA256        string     `json:"archive_sha256"`
	ArchiveSizeBytes     int64      `json:"archive_size_bytes"`
	ArchiveFormat        string     `json:"archive_format"`
	ArchiveRoot          string     `json:"archive_root"`
	ArchiveEntries       int64      `json:"archive_entries"`
	ArchiveExpandedBytes int64      `json:"archive_expanded_bytes"`
	TreeSHA256           string     `json:"tree_sha256"`
	TreeBytes            int64      `json:"tree_bytes"`
	LicenseID            string     `json:"license_id"`
	LicenseSHA256        string     `json:"license_sha256"`
	Files                []PlanFile `json:"files"`
	Bounds               PlanBounds `json:"bounds"`
	ExistingState        string     `json:"existing_state"`
	ExistingPreserved    bool       `json:"existing_preserved"`
	SystemPathChanges    bool       `json:"system_path_changes"`
	ElevationRequired    bool       `json:"elevation_required"`
	Detail               string     `json:"detail"`
	ReviewedDigest       string     `json:"reviewed_digest"`
}

// Approval is the explicit human approval bound to a reviewed plan digest.
type Approval struct {
	ReviewedDigest string `json:"reviewed_digest"`
}

// ApplyRequest carries the source, approval, and optional HTTP client for tests.
type ApplyRequest struct {
	Home       string       `json:"home,omitempty"`
	Source     Source       `json:"source"`
	Approval   Approval     `json:"approval"`
	HTTPClient *http.Client `json:"-"`
}

// Receipt is the typed result of an apply.
type Receipt struct {
	SchemaVersion    int    `json:"schema_version"`
	Action           string `json:"action"`
	ProfileID        string `json:"profile_id"`
	Version          string `json:"version"`
	Root             string `json:"root"`
	FFmpegPath       string `json:"ffmpeg_path"`
	FFprobePath      string `json:"ffprobe_path"`
	LicensePath      string `json:"license_path"`
	ArchiveSHA256    string `json:"archive_sha256"`
	ArchiveSizeBytes int64  `json:"archive_size_bytes"`
	TreeSHA256       string `json:"tree_sha256"`
	LicenseID        string `json:"license_id"`
	SourceKind       string `json:"source_kind"`
	ReviewedDigest   string `json:"reviewed_digest"`
	Verified         bool   `json:"verified"`
	Detail           string `json:"detail"`
}

// RemovalPlan is the frozen controlled-removal plan for the exact managed root.
type RemovalPlan struct {
	SchemaVersion      int    `json:"schema_version"`
	ProfileID          string `json:"profile_id"`
	ToolName           string `json:"tool_name"`
	Root               string `json:"root"`
	State              string `json:"state"`
	ObservedTreeSHA256 string `json:"observed_tree_sha256"`
	Detail             string `json:"detail"`
	ReviewedDigest     string `json:"reviewed_digest"`
}

// RemovalApproval is explicit human approval for one removal plan digest.
type RemovalApproval struct {
	ReviewedDigest string `json:"reviewed_digest"`
}

// RemovalRequest carries the approval for controlled removal.
type RemovalRequest struct {
	Home     string          `json:"home,omitempty"`
	Approval RemovalApproval `json:"approval"`
}

// RemovalReceipt is the typed result of controlled removal.
type RemovalReceipt struct {
	SchemaVersion  int    `json:"schema_version"`
	Action         string `json:"action"`
	ProfileID      string `json:"profile_id"`
	Root           string `json:"root"`
	ReviewedDigest string `json:"reviewed_digest"`
	Removed        bool   `json:"removed"`
	Detail         string `json:"detail"`
}

func normalizeSource(source Source) (Source, error) {
	if source.Kind == "" {
		source.Kind = SourceHTTPS
	}
	switch source.Kind {
	case SourceHTTPS:
		if strings.TrimSpace(source.Path) != "" {
			return Source{}, fmt.Errorf("%w: HTTPS source accepts no caller path or URL", ErrUnsupportedSource)
		}
		source.Path = ""
	case SourceLocalZip:
		path := strings.TrimSpace(source.Path)
		if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
			return Source{}, fmt.Errorf("%w: local zip source must be a clean absolute path", ErrUnsupportedSource)
		}
		source.Path = path
	default:
		return Source{}, fmt.Errorf("%w: source kind %q is not the pinned HTTPS or exact local zip offer", ErrUnsupportedSource, source.Kind)
	}
	return source, nil
}

func resolveHome(home string) (string, error) {
	home = strings.TrimSpace(home)
	if home == "" {
		var err error
		home, err = config.HomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve ffmpeg portable owner home: %w", err)
		}
	}
	if !filepath.IsAbs(home) || strings.ContainsRune(home, 0) {
		return "", errors.New("ffmpeg portable owner home must be an absolute path")
	}
	return filepath.Clean(home), nil
}

func resolveRoot(home string) (cleanHome, runtimeRoot, root string, err error) {
	cleanHome, err = resolveHome(home)
	if err != nil {
		return "", "", "", err
	}
	runtimeRoot, err = repocontract.VrooliUserRoot(cleanHome)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve ffmpeg portable runtime home: %w", err)
	}
	runtimeRoot = filepath.Clean(runtimeRoot)
	root = filepath.Join(runtimeRoot, "opt", ToolName, VersionDir)
	return cleanHome, runtimeRoot, root, nil
}

func validateParentAncestry(runtimeRoot, root string) error {
	info, err := os.Lstat(runtimeRoot)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("ffmpeg portable runtime home is not a regular directory: %s", runtimeRoot)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect ffmpeg portable runtime home: %w", err)
	} else {
		return nil
	}
	parent := filepath.Dir(root)
	rel, err := filepath.Rel(runtimeRoot, parent)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errors.New("ffmpeg portable root escapes its runtime home")
	}
	current := runtimeRoot
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return errors.New("ffmpeg portable root ancestry is not canonical")
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect ffmpeg portable parent %s: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("ffmpeg portable parent is not a regular directory: %s", current)
		}
	}
	return nil
}

func hasManagedMarker(root string) bool {
	path := filepath.Join(root, "receipt.json")
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var marker struct {
		ProfileID string `json:"profile_id"`
		ToolName  string `json:"tool_name"`
	}
	if json.Unmarshal(data, &marker) != nil {
		return false
	}
	return marker.ProfileID == ProfileID && marker.ToolName == ToolName
}

// Inspect observes only the exact managed versioned root. It never consults PATH.
func Inspect(ctx context.Context, home string) (Inspection, error) {
	if ctx == nil {
		return Inspection{}, errors.New("ffmpeg portable inspection context is nil")
	}
	if err := ctx.Err(); err != nil {
		return Inspection{}, err
	}
	_, runtimeRoot, root, err := resolveRoot(home)
	if err != nil {
		return Inspection{}, err
	}
	artifact := PinnedArtifact()
	response := Inspection{
		ProfileID: artifact.ProfileID, ToolName: ToolName, Version: Version,
		Platform: PlatformOS, Architecture: PlatformArch, Root: root,
		State: StateMissing, Detail: "the managed portable FFmpeg root is not installed",
	}
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return response, nil
	}
	if err != nil {
		return Inspection{}, fmt.Errorf("inspect ffmpeg portable root: %w", err)
	}
	owned := hasManagedMarker(root)
	response.Owned = owned
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if owned {
			response.State = StateDrift
			response.Detail = "the managed root path is not a regular directory; preserved"
		} else {
			response.State = StateUnmanaged
			response.Detail = "the root path exists outside Vrooli ownership and is preserved"
		}
		return response, nil
	}
	if !owned {
		response.State = StateUnmanaged
		response.Detail = "the root path exists without a matching managed receipt; preserved"
		return response, nil
	}
	if err := validateParentAncestry(runtimeRoot, root); err != nil {
		response.State = StateDrift
		response.Detail = err.Error()
		return response, nil
	}
	if err := verifyInstalledRoot(ctx, root, artifact); err != nil {
		if ctx.Err() != nil {
			return Inspection{}, ctx.Err()
		}
		response.State = StateDrift
		response.Detail = err.Error()
		return response, nil
	}
	response.State = StateInstalled
	response.FFmpegPath = filepath.Join(root, "payload", filepath.FromSlash(artifact.FFmpegPath))
	response.FFprobePath = filepath.Join(root, "payload", filepath.FromSlash(artifact.FFprobePath))
	response.LicensePath = filepath.Join(root, "payload", filepath.FromSlash(artifact.LicensePath))
	response.TreeSHA256 = artifact.TreeSHA256
	response.Detail = "pinned ffmpeg.exe and ffprobe.exe verified from one managed root; license retained"
	return response, nil
}

// Lookup returns both ffmpeg.exe and ffprobe.exe only from one verified root.
func Lookup(ctx context.Context, home string) (LookupResult, error) {
	inspection, err := Inspect(ctx, home)
	if err != nil {
		return LookupResult{}, err
	}
	switch inspection.State {
	case StateInstalled:
		return LookupResult{
			ProfileID: inspection.ProfileID, Root: inspection.Root,
			FFmpegPath: inspection.FFmpegPath, FFprobePath: inspection.FFprobePath,
			LicensePath: inspection.LicensePath, Version: inspection.Version,
			TreeSHA256: inspection.TreeSHA256,
		}, nil
	case StateMissing:
		return LookupResult{}, fmt.Errorf("%w: %s", ErrNotInstalled, inspection.Detail)
	case StateUnmanaged:
		return LookupResult{}, fmt.Errorf("%w: %s", ErrUnmanaged, inspection.Detail)
	default:
		return LookupResult{}, fmt.Errorf("%w: %s", ErrDrift, inspection.Detail)
	}
}

func expectedPlanFiles(artifact Artifact) []PlanFile {
	return []PlanFile{
		{Role: "ffmpeg", Path: artifact.FFmpegPath, ArchiveMember: artifact.FFmpegMember, SHA256: artifact.FFmpegSHA256, SizeBytes: artifact.FFmpegSize},
		{Role: "ffprobe", Path: artifact.FFprobePath, ArchiveMember: artifact.FFprobeMember, SHA256: artifact.FFprobeSHA256, SizeBytes: artifact.FFprobeSize},
		{Role: "license", Path: artifact.LicensePath, ArchiveMember: artifact.LicenseMember, SHA256: artifact.LicenseSHA256, SizeBytes: artifact.LicenseSize},
		{Role: "readme", Path: artifact.ReadmePath, ArchiveMember: artifact.ReadmeMember, SHA256: artifact.ReadmeSHA256, SizeBytes: artifact.ReadmeSize},
	}
}

func sealPlan(plan InstallPlan) InstallPlan {
	plan.ReviewedDigest = ""
	data, _ := json.Marshal(plan)
	sum := sha256.Sum256(data)
	plan.ReviewedDigest = hex.EncodeToString(sum[:])
	return plan
}

func sealRemovalPlan(plan RemovalPlan) RemovalPlan {
	plan.ReviewedDigest = ""
	data, _ := json.Marshal(plan)
	sum := sha256.Sum256(data)
	plan.ReviewedDigest = hex.EncodeToString(sum[:])
	return plan
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func normalizeDigest(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// Plan is read-only and never downloads. It refuses drift/unmanaged roots and
// offers only the pinned HTTPS source or an exact local zip of the same identity.
func Plan(ctx context.Context, req PlanRequest) (InstallPlan, error) {
	if ctx == nil {
		return InstallPlan{}, errors.New("ffmpeg portable plan context is nil")
	}
	if err := ctx.Err(); err != nil {
		return InstallPlan{}, err
	}
	cleanHome, _, root, err := resolveRoot(req.Home)
	if err != nil {
		return InstallPlan{}, err
	}
	source, err := normalizeSource(req.Source)
	if err != nil {
		return InstallPlan{}, err
	}
	artifact := PinnedArtifact()
	inspection, err := Inspect(ctx, cleanHome)
	if err != nil {
		return InstallPlan{}, err
	}
	action := ActionInstall
	switch inspection.State {
	case StateMissing:
	case StateInstalled:
		action = ActionAlreadyPresent
	case StateUnmanaged:
		return InstallPlan{}, fmt.Errorf("%w: %s", ErrUnmanaged, inspection.Detail)
	default:
		return InstallPlan{}, fmt.Errorf("%w: %s", ErrDrift, inspection.Detail)
	}
	sourceURL, sourcePath := "", ""
	switch source.Kind {
	case SourceHTTPS:
		sourceURL = artifact.SourceURL
	case SourceLocalZip:
		sourcePath = source.Path
		if err := verifyArchiveFile(ctx, sourcePath, artifact.ArchiveSize, artifact.ArchiveSHA256); err != nil {
			return InstallPlan{}, fmt.Errorf("verify local ffmpeg archive: %w", err)
		}
		if _, err := inspectArchive(ctx, sourcePath, artifact); err != nil {
			return InstallPlan{}, fmt.Errorf("inspect local ffmpeg archive: %w", err)
		}
	}
	detail := "install the owner-pinned portable FFmpeg and FFprobe pair into the versioned user-only root; PATH, registry, system installs, and existing roots are unchanged"
	if action == ActionAlreadyPresent {
		detail = "a matching managed installation is already present; apply will verify it and make no file changes"
	}
	plan := sealPlan(InstallPlan{
		SchemaVersion: 1, Action: action,
		ProfileID: artifact.ProfileID, ToolName: ToolName, Version: artifact.Version,
		Platform: artifact.Platform, Architecture: artifact.Architecture,
		ArtifactIdentity: ArtifactIdentity(artifact), Root: root,
		SourceKind: string(source.Kind), SourceURL: sourceURL, SourcePath: sourcePath,
		ArchiveSHA256: artifact.ArchiveSHA256, ArchiveSizeBytes: artifact.ArchiveSize,
		ArchiveFormat: artifact.ArchiveFormat, ArchiveRoot: artifact.ArchiveRoot,
		ArchiveEntries: artifact.ArchiveEntries, ArchiveExpandedBytes: artifact.ArchiveExpandedBytes,
		TreeSHA256: artifact.TreeSHA256, TreeBytes: artifact.TreeBytes,
		LicenseID: artifact.LicenseID, LicenseSHA256: artifact.LicenseSHA256,
		Files: expectedPlanFiles(artifact),
		Bounds: PlanBounds{
			MaxArchiveBytes: artifact.ArchiveSize, MaxEntries: artifact.ArchiveEntries,
			MaxExpandedBytes: artifact.ArchiveExpandedBytes, MaxEntryBytes: artifact.ArchiveMaxEntryBytes,
		},
		ExistingState: string(inspection.State), ExistingPreserved: true,
		SystemPathChanges: false, ElevationRequired: false, Detail: detail,
	})
	return plan, nil
}

// Recheck recomputes the plan and requires the exact reviewed digest.
func Recheck(ctx context.Context, req PlanRequest, reviewedDigest string) (InstallPlan, error) {
	plan, err := Plan(ctx, req)
	if err != nil {
		return InstallPlan{}, err
	}
	reviewedDigest = normalizeDigest(reviewedDigest)
	if !validDigest(reviewedDigest) || reviewedDigest != plan.ReviewedDigest {
		return plan, fmt.Errorf("%w: reviewed digest does not match the current plan", ErrPlanChanged)
	}
	return plan, nil
}

func removeOwnedStage(stage string) {
	// Remove only the exact paths this package creates in its private staging
	// directory. Any unknown or planted entry remains and keeps its directory.
	for _, path := range []string{
		filepath.Join(stage, "archive.zip"),
		filepath.Join(stage, "receipt.json"),
		filepath.Join(stage, "payload", filepath.FromSlash(FFmpegPath)),
		filepath.Join(stage, "payload", filepath.FromSlash(FFprobePath)),
		filepath.Join(stage, "payload", filepath.FromSlash(LicensePath)),
		filepath.Join(stage, "payload", filepath.FromSlash(ReadmePath)),
	} {
		info, err := os.Lstat(path)
		if err == nil && info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() {
			_ = os.Remove(path)
		}
	}
	for _, dir := range []string{
		filepath.Join(stage, "payload", "bin"),
		filepath.Join(stage, "payload"),
		stage,
	} {
		_ = os.Remove(dir)
	}
}

// Apply requires explicit approval of the current reviewed digest. It never
// auto-installs, elevates, changes PATH/registry, overwrites an existing root,
// or falls back to a system installation.
func Apply(ctx context.Context, req ApplyRequest) (Receipt, error) {
	if ctx == nil {
		return Receipt{}, errors.New("ffmpeg portable apply context is nil")
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	approval := normalizeDigest(req.Approval.ReviewedDigest)
	if !validDigest(approval) {
		return Receipt{}, fmt.Errorf("%w: approval must carry the reviewed 64-hex digest", ErrApprovalRequired)
	}
	cleanHome, runtimeRoot, root, err := resolveRoot(req.Home)
	if err != nil {
		return Receipt{}, err
	}
	release, err := artifactlock.AcquireContext(ctx, ToolName)
	if err != nil {
		return Receipt{}, fmt.Errorf("lock ffmpeg portable installation: %w", err)
	}
	defer release()
	plan, err := Plan(ctx, PlanRequest{Home: cleanHome, Source: req.Source})
	if err != nil {
		return Receipt{}, err
	}
	if plan.ReviewedDigest != approval {
		return Receipt{}, fmt.Errorf("%w: approval digest does not match the current plan", ErrPlanChanged)
	}
	// Old releases recorded the whole version directory in the cliinstall
	// ledger, whose directory removal is recursive. Forget any legacy entry so
	// runtime uninstall can never recursively remove a user-modified folder;
	// ownership is now the exact receipt plus verified tree only.
	if err := cliinstall.ForgetInstallEntriesUnder(cleanHome, root); err != nil {
		return Receipt{}, fmt.Errorf("clear legacy ffmpeg portable ownership: %w", err)
	}
	if plan.Action == ActionAlreadyPresent {
		lookup, err := Lookup(ctx, cleanHome)
		if err != nil {
			return Receipt{}, err
		}
		return receiptFromPlan(plan, lookup, ActionAlreadyPresent, "verified existing installation preserved; no files changed"), nil
	}
	parent := filepath.Dir(root)
	if err := validateParentAncestry(runtimeRoot, root); err != nil {
		return Receipt{}, err
	}
	if _, err := config.EnsureOwnedDir(parent); err != nil {
		return Receipt{}, fmt.Errorf("create ffmpeg portable parent: %w", err)
	}
	if err := validateParentAncestry(runtimeRoot, root); err != nil {
		return Receipt{}, err
	}
	if _, err := os.Lstat(root); err == nil {
		return Receipt{}, fmt.Errorf("%w: destination appeared before staging", ErrExistingInstall)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, fmt.Errorf("inspect ffmpeg portable destination: %w", err)
	}
	stage, err := os.MkdirTemp(parent, "."+VersionDir+".stage-")
	if err != nil {
		return Receipt{}, fmt.Errorf("create ffmpeg portable staging root: %w", err)
	}
	defer removeOwnedStage(stage)
	artifact := PinnedArtifact()
	archivePath := ""
	switch plan.SourceKind {
	case string(SourceLocalZip):
		archivePath = plan.SourcePath
	case string(SourceHTTPS):
		archivePath = filepath.Join(stage, "archive.zip")
		if err := downloadArchive(ctx, req.HTTPClient, artifact.SourceURL, archivePath, artifact.ArchiveSize); err != nil {
			return Receipt{}, err
		}
	default:
		return Receipt{}, fmt.Errorf("%w: plan source kind %q is not supported", ErrUnsupportedSource, plan.SourceKind)
	}
	if err := verifyArchiveFile(ctx, archivePath, artifact.ArchiveSize, artifact.ArchiveSHA256); err != nil {
		return Receipt{}, fmt.Errorf("verify ffmpeg archive: %w", err)
	}
	if _, err := inspectArchive(ctx, archivePath, artifact); err != nil {
		return Receipt{}, fmt.Errorf("inspect ffmpeg archive: %w", err)
	}
	payload := filepath.Join(stage, "payload")
	if err := extractSelected(ctx, archivePath, payload, artifact); err != nil {
		return Receipt{}, err
	}
	if err := verifyPayload(ctx, payload, artifact); err != nil {
		return Receipt{}, fmt.Errorf("verify staged ffmpeg payload: %w", err)
	}
	if err := writeReceipt(filepath.Join(stage, "receipt.json"), newReceipt(artifact, plan.SourceKind)); err != nil {
		return Receipt{}, err
	}
	if _, err := os.Lstat(root); err == nil {
		return Receipt{}, fmt.Errorf("%w: destination appeared before publish", ErrExistingInstall)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, fmt.Errorf("inspect ffmpeg portable destination: %w", err)
	}
	if err := os.Rename(stage, root); err != nil {
		return Receipt{}, fmt.Errorf("publish ffmpeg portable root: %w", err)
	}
	lookup, err := Lookup(ctx, cleanHome)
	if err != nil {
		_ = cliinstall.ForgetInstallEntriesUnder(cleanHome, root)
		_ = removeExactInstalledRoot(ctx, root, artifact)
		return Receipt{}, fmt.Errorf("verify published ffmpeg portable root: %w", err)
	}
	return receiptFromPlan(plan, lookup, ActionInstalled, "installed pinned ffmpeg.exe and ffprobe.exe into a user-only versioned root; PATH and registry unchanged"), nil
}

func receiptFromPlan(plan InstallPlan, lookup LookupResult, action, detail string) Receipt {
	return Receipt{
		SchemaVersion: 1, Action: action, ProfileID: plan.ProfileID, Version: plan.Version,
		Root: lookup.Root, FFmpegPath: lookup.FFmpegPath, FFprobePath: lookup.FFprobePath,
		LicensePath: lookup.LicensePath, ArchiveSHA256: plan.ArchiveSHA256,
		ArchiveSizeBytes: plan.ArchiveSizeBytes, TreeSHA256: plan.TreeSHA256,
		LicenseID: plan.LicenseID, SourceKind: plan.SourceKind,
		ReviewedDigest: plan.ReviewedDigest, Verified: true, Detail: detail,
	}
}

func downloadArchive(ctx context.Context, client *http.Client, url, dest string, expectedSize int64) error {
	if url != SourceURL {
		return fmt.Errorf("%w: HTTPS source must be the exact owner-pinned URL without credentials", ErrUnsupportedSource)
	}
	parsed, err := neturl.Parse(url)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%w: HTTPS source must be the exact owner-pinned URL without credentials", ErrUnsupportedSource)
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	downloadClient := *client
	downloadClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return errors.New("pinned ffmpeg source redirects are refused")
	}
	if downloadClient.Timeout == 0 {
		downloadClient.Timeout = 10 * time.Minute
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create pinned ffmpeg source request: %w", err)
	}
	if request.URL.User != nil {
		return fmt.Errorf("%w: pinned ffmpeg source must not carry credentials", ErrUnsupportedSource)
	}
	response, err := downloadClient.Do(request)
	if err != nil {
		return fmt.Errorf("download pinned ffmpeg source: %w", err)
	}
	defer response.Body.Close()
	if response.Request != nil && response.Request.URL != nil {
		if response.Request.URL.Scheme != "https" || response.Request.URL.User != nil {
			return errors.New("pinned ffmpeg source response is not the approved HTTPS origin")
		}
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download pinned ffmpeg source: HTTP status %s", response.Status)
	}
	if response.ContentLength >= 0 && response.ContentLength != expectedSize {
		return fmt.Errorf("pinned ffmpeg source content length %d differs from expected %d", response.ContentLength, expectedSize)
	}
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create bounded ffmpeg archive file: %w", err)
	}
	written, copyErr := copyWithLimit(ctx, file, response.Body, expectedSize+1)
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("download pinned ffmpeg source: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("close ffmpeg archive file: %w", closeErr)
	}
	if written != expectedSize {
		_ = os.Remove(dest)
		return fmt.Errorf("pinned ffmpeg source length %d differs from expected %d", written, expectedSize)
	}
	return nil
}

func copyWithLimit(ctx context.Context, dst io.Writer, src io.Reader, max int64) (int64, error) {
	buffer := make([]byte, 64*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			total += int64(n)
			if total > max {
				return total, fmt.Errorf("input exceeds %d-byte bound", max)
			}
			if _, writeErr := dst.Write(buffer[:n]); writeErr != nil {
				return total, writeErr
			}
		}
		if errors.Is(readErr, io.EOF) {
			return total, nil
		}
		if readErr != nil {
			return total, readErr
		}
		if n == 0 {
			return total, errors.New("input made no progress")
		}
	}
}

// rootFingerprint observes the complete root, including receipt and payload.
func rootFingerprint(ctx context.Context, root string) (string, error) {
	return binaryfetch.TreeDigestContext(ctx, root)
}

// PlanRemoval freezes controlled removal of only the exact ledger-owned root.
func PlanRemoval(ctx context.Context, home string) (RemovalPlan, error) {
	if ctx == nil {
		return RemovalPlan{}, errors.New("ffmpeg portable removal plan context is nil")
	}
	if err := ctx.Err(); err != nil {
		return RemovalPlan{}, err
	}
	cleanHome, runtimeRoot, root, err := resolveRoot(home)
	if err != nil {
		return RemovalPlan{}, err
	}
	inspection, err := Inspect(ctx, cleanHome)
	if err != nil {
		return RemovalPlan{}, err
	}
	switch inspection.State {
	case StateMissing:
		return RemovalPlan{}, fmt.Errorf("%w: %s", ErrNotInstalled, inspection.Detail)
	case StateUnmanaged:
		return RemovalPlan{}, fmt.Errorf("%w: %s", ErrUnmanaged, inspection.Detail)
	case StateDrift:
		return RemovalPlan{}, fmt.Errorf("%w: refusing removal of drifted or modified root; all files are preserved", ErrDrift)
	}
	if !inspection.Owned {
		return RemovalPlan{}, fmt.Errorf("%w: %s", ErrUnmanaged, inspection.Detail)
	}
	if err := validateParentAncestry(runtimeRoot, root); err != nil {
		return RemovalPlan{}, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return RemovalPlan{}, fmt.Errorf("inspect ffmpeg portable root for removal: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return RemovalPlan{}, fmt.Errorf("%w: managed root is not a regular directory", ErrDrift)
	}
	fingerprint, err := rootFingerprint(ctx, root)
	if err != nil {
		return RemovalPlan{}, fmt.Errorf("fingerprint ffmpeg portable root: %w", err)
	}
	return sealRemovalPlan(RemovalPlan{
		SchemaVersion: 1, ProfileID: ProfileID, ToolName: ToolName, Root: root,
		State: string(inspection.State), ObservedTreeSHA256: fingerprint,
		Detail: "remove only the exact pinned files with the current verified receipt; extra, modified, linked, and unrelated paths are preserved",
	}), nil
}

// RecheckRemoval recomputes the removal plan and requires the exact digest.
func RecheckRemoval(ctx context.Context, home, reviewedDigest string) (RemovalPlan, error) {
	plan, err := PlanRemoval(ctx, home)
	if err != nil {
		return RemovalPlan{}, err
	}
	reviewedDigest = normalizeDigest(reviewedDigest)
	if !validDigest(reviewedDigest) || reviewedDigest != plan.ReviewedDigest {
		return plan, fmt.Errorf("%w: removal reviewed digest does not match the current plan", ErrPlanChanged)
	}
	return plan, nil
}

// ApplyRemoval removes only the exact approved, ledger-owned versioned root.
func ApplyRemoval(ctx context.Context, req RemovalRequest) (RemovalReceipt, error) {
	if ctx == nil {
		return RemovalReceipt{}, errors.New("ffmpeg portable removal context is nil")
	}
	if err := ctx.Err(); err != nil {
		return RemovalReceipt{}, err
	}
	approval := normalizeDigest(req.Approval.ReviewedDigest)
	if !validDigest(approval) {
		return RemovalReceipt{}, fmt.Errorf("%w: removal approval must carry the reviewed 64-hex digest", ErrApprovalRequired)
	}
	cleanHome, runtimeRoot, root, err := resolveRoot(req.Home)
	if err != nil {
		return RemovalReceipt{}, err
	}
	release, err := artifactlock.AcquireContext(ctx, ToolName)
	if err != nil {
		return RemovalReceipt{}, fmt.Errorf("lock ffmpeg portable removal: %w", err)
	}
	defer release()
	plan, err := PlanRemoval(ctx, cleanHome)
	if err != nil {
		return RemovalReceipt{}, err
	}
	if plan.ReviewedDigest != approval {
		return RemovalReceipt{}, fmt.Errorf("%w: removal approval digest does not match the current plan", ErrPlanChanged)
	}
	if err := validateParentAncestry(runtimeRoot, root); err != nil {
		return RemovalReceipt{}, err
	}
	if err := removeExactInstalledRoot(ctx, root, PinnedArtifact()); err != nil {
		return RemovalReceipt{}, err
	}
	if err := cliinstall.ForgetInstallEntriesUnder(cleanHome, root); err != nil {
		return RemovalReceipt{}, fmt.Errorf("forget ffmpeg portable ownership after removal: %w", err)
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		return RemovalReceipt{}, errors.New("ffmpeg portable root still exists after removal")
	}
	return RemovalReceipt{
		SchemaVersion: 1, Action: ActionRemoved, ProfileID: ProfileID, Root: root,
		ReviewedDigest: plan.ReviewedDigest, Removed: true,
		Detail: "removed only exact pinned files with the current verified receipt; extra, modified, linked, and unrelated paths were preserved",
	}, nil
}
