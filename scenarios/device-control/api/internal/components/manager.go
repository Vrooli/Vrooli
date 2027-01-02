package components

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	defaultMaxArtifactBytes = 512 << 20
	maxExtractedFileBytes   = 512 << 20
)

// InstallSupport says whether the app can install or repair this component on
// this host from a reviewed, pinned artifact. A missing pin or a host-package
// artifact remains a guided action rather than a download.
type InstallSupport struct {
	Installable bool
	Reason      string
	Artifact    *strategy.ComponentArtifact
}

// ManagedInstallSupport resolves the declared artifact for one host and checks
// that it is safe to deliver automatically. It performs no network or disk I/O.
func ManagedInstallSupport(component strategy.Component, hostOS, arch string) InstallSupport {
	artifact := component.ComponentForHost(hostOS, arch)
	if artifact == nil {
		return InstallSupport{Reason: "no artifact is declared for " + hostOS + "-" + arch}
	}
	if strings.TrimSpace(artifact.URL) == "" {
		return InstallSupport{Artifact: artifact, Reason: "this component is host-provided; use its guided package action"}
	}
	if !artifact.Pinned() {
		return InstallSupport{Artifact: artifact, Reason: "the artifact has no reviewed SHA-256 pin"}
	}
	if !supportedArchive(*artifact) {
		return InstallSupport{Artifact: artifact, Reason: "unsupported archive format " + artifact.Archive}
	}
	if !allowedArtifactURL(artifact.URL) {
		return InstallSupport{Artifact: artifact, Reason: "the artifact URL must use HTTPS (or loopback HTTP for a local fixture)"}
	}
	return InstallSupport{Installable: true, Artifact: artifact}
}

func supportedArchive(artifact strategy.ComponentArtifact) bool {
	if artifact.Archive == "zip" {
		return true
	}
	if artifact.Archive == "" && len(artifact.Files) == 1 {
		return true
	}
	return false
}

func allowedArtifactURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	if strings.EqualFold(parsed.Scheme, "https") {
		return true
	}
	if !strings.EqualFold(parsed.Scheme, "http") {
		return false
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// InstallResult is the honest outcome of one managed component install or
// repair. Status "guided" means no artifact was pinned or applicable and the
// caller should show the declared ActionSpec instructions.
type InstallResult struct {
	Component  string                      `json:"component"`
	ActionID   string                      `json:"action_id,omitempty"`
	Status     string                      `json:"status"`
	Reason     string                      `json:"reason,omitempty"`
	NextAction string                      `json:"next_action,omitempty"`
	Artifact   *strategy.ComponentArtifact `json:"artifact,omitempty"`
	Staged     *hosttools.StagedTool       `json:"staged,omitempty"`
}

// ActionOutcome is the result of one component lifecycle action. Status is
// "verified", "installed", "guided" or the health status when verification
// failed; Readiness is the resolved component after the action.
type ActionOutcome struct {
	Component  string     `json:"component"`
	ActionID   string     `json:"action_id"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	NextAction string     `json:"next_action,omitempty"`
	Health     *Health    `json:"health,omitempty"`
	Readiness  *Readiness `json:"readiness,omitempty"`
}

// Manager installs verified host components into the app-managed component
// root. It never installs an unpinned artifact.
type Manager struct {
	Root   string
	HostOS substrate.HostOS
	Arch   string
	Client *http.Client
	// MaxBytes bounds a downloaded artifact. Zero uses the default 512 MiB.
	MaxBytes int64
}

// NewManager builds a manager for one host. The component root is resolved at
// install time so an explicit DEVICE_CONTROL_COMPONENT_DIR override is honored.
func NewManager(hostOS substrate.HostOS, arch string) *Manager {
	return &Manager{HostOS: hostOS, Arch: arch}
}

func (m *Manager) root() string {
	if m != nil && strings.TrimSpace(m.Root) != "" {
		return strings.TrimSpace(m.Root)
	}
	return hosttools.ComponentRoot()
}

func (m *Manager) maxBytes() int64 {
	if m != nil && m.MaxBytes > 0 {
		return m.MaxBytes
	}
	return defaultMaxArtifactBytes
}

// Install downloads, verifies, extracts and atomically publishes one component
// under <root>/<component>. The returned manifest is also written beside the
// files as release.json, so Readiness can report where the binary came from.
func (m *Manager) Install(ctx context.Context, component strategy.Component, actionID string) (InstallResult, error) {
	support := ManagedInstallSupport(component, string(m.HostOS), m.Arch)
	if !support.Installable {
		return InstallResult{
			Component: component.Name, ActionID: actionID, Status: "guided",
			Reason: support.Reason, Artifact: support.Artifact,
		}, nil
	}
	artifact := *support.Artifact
	root := m.root()
	if root == "" {
		return InstallResult{}, errors.New("no app-managed component directory is available")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create component root: %w", err)
	}
	workDir, err := os.MkdirTemp(root, ".install-"+component.Name+"-")
	if err != nil {
		return InstallResult{}, fmt.Errorf("create install workspace: %w", err)
	}
	defer os.RemoveAll(workDir)

	archivePath := filepath.Join(workDir, "artifact")
	downloaded, err := m.download(ctx, artifact, archivePath)
	if err != nil {
		return InstallResult{}, err
	}
	if artifact.SizeBytes > 0 && downloaded.Size != artifact.SizeBytes {
		return InstallResult{}, fmt.Errorf("downloaded artifact size %d does not match declared %d", downloaded.Size, artifact.SizeBytes)
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(downloaded.SHA256)), []byte(strings.ToLower(artifact.SHA256))) != 1 {
		return InstallResult{}, fmt.Errorf("downloaded artifact SHA-256 %s does not match declared %s", downloaded.SHA256, artifact.SHA256)
	}

	stageDir := filepath.Join(workDir, "stage")
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create staging directory: %w", err)
	}
	files, executable, err := m.extract(component, artifact, archivePath, stageDir)
	if err != nil {
		return InstallResult{}, err
	}
	tool := hosttools.StagedTool{
		Files: files, Executable: executable, Source: artifact.Source,
		Archive: artifact.Archive, URL: artifact.URL, ArchiveSHA256: artifact.SHA256,
		License: artifact.License, Notice: component.Notice,
	}
	if tool.License == "" {
		tool.License = component.License
	}
	manifest := hosttools.StagedBundle{
		Schema: hosttools.StagedManifestSchema, Release: true,
		Platform: hosttools.StagedPlatform{OS: string(m.HostOS), Arch: m.Arch},
		Tools:    map[string]hosttools.StagedTool{component.Name: tool},
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return InstallResult{}, fmt.Errorf("encode component manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, "release.json"), append(encoded, '\n'), 0o644); err != nil {
		return InstallResult{}, fmt.Errorf("write component manifest: %w", err)
	}

	destination := filepath.Join(root, component.Name)
	if err := publishDirectory(stageDir, destination); err != nil {
		return InstallResult{}, err
	}
	hosttools.Invalidate()
	return InstallResult{
		Component: component.Name, ActionID: actionID, Status: "installed",
		Reason: "verified and installed from the pinned artifact", Artifact: &artifact, Staged: &tool,
	}, nil
}

type downloadedArtifact struct {
	Size   int64
	SHA256 string
}

func (m *Manager) download(ctx context.Context, artifact strategy.ComponentArtifact, destination string) (downloadedArtifact, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, artifact.URL, nil)
	if err != nil {
		return downloadedArtifact{}, fmt.Errorf("build artifact request: %w", err)
	}
	client := m.Client
	if client == nil {
		client = &http.Client{
			Timeout: 2 * time.Minute,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many artifact redirects")
				}
				if !allowedArtifactURL(req.URL.String()) {
					return fmt.Errorf("artifact redirect uses an unapproved URL %s", req.URL.Redacted())
				}
				return nil
			},
		}
	}
	response, err := client.Do(request)
	if err != nil {
		return downloadedArtifact{}, fmt.Errorf("download artifact: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return downloadedArtifact{}, fmt.Errorf("download artifact: HTTP %d", response.StatusCode)
	}
	limit := m.maxBytes()
	if response.ContentLength > limit {
		return downloadedArtifact{}, fmt.Errorf("artifact is larger than the %d byte limit", limit)
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return downloadedArtifact{}, fmt.Errorf("create artifact file: %w", err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hasher), io.LimitReader(response.Body, limit+1))
	closeErr := file.Close()
	if copyErr != nil {
		return downloadedArtifact{}, fmt.Errorf("download artifact: %w", copyErr)
	}
	if closeErr != nil {
		return downloadedArtifact{}, fmt.Errorf("close artifact file: %w", closeErr)
	}
	if written > limit {
		return downloadedArtifact{}, fmt.Errorf("artifact is larger than the %d byte limit", limit)
	}
	return downloadedArtifact{Size: written, SHA256: hex.EncodeToString(hasher.Sum(nil))}, nil
}

func (m *Manager) extract(component strategy.Component, artifact strategy.ComponentArtifact, archivePath, destination string) ([]hosttools.StagedFile, string, error) {
	if len(artifact.Files) == 0 {
		return nil, "", fmt.Errorf("%s artifact declares no files", component.Name)
	}
	expected := make(map[string]string, len(artifact.Files))
	for _, declared := range artifact.Files {
		name := diskName(declared, string(m.HostOS))
		if name == "" || name == "." || name != filepath.Base(name) {
			return nil, "", fmt.Errorf("artifact file %q is not a plain filename", declared)
		}
		expected[strings.ToLower(name)] = name
	}
	found := map[string]hosttools.StagedFile{}
	if artifact.Archive == "" && len(expected) == 1 {
		for _, name := range expected {
			file, err := writeStagedFileFromPath(archivePath, filepath.Join(destination, name), string(m.HostOS))
			if err != nil {
				return nil, "", err
			}
			found[strings.ToLower(name)] = file
		}
	} else if artifact.Archive == "zip" {
		reader, err := zip.OpenReader(archivePath)
		if err != nil {
			return nil, "", fmt.Errorf("open artifact archive: %w", err)
		}
		defer reader.Close()
		seen := map[string]bool{}
		for _, entry := range reader.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			clean := path.Clean(strings.ReplaceAll(entry.Name, "\\", "/"))
			if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
				return nil, "", fmt.Errorf("artifact contains an unsafe path %q", entry.Name)
			}
			base := path.Base(clean)
			lower := strings.ToLower(base)
			declared, wanted := expected[lower]
			if !wanted {
				continue
			}
			if seen[declared] {
				return nil, "", fmt.Errorf("artifact contains duplicate entries for %s", declared)
			}
			seen[declared] = true
			file, err := writeStagedFileFromZip(entry, filepath.Join(destination, declared), string(m.HostOS))
			if err != nil {
				return nil, "", err
			}
			found[lower] = file
		}
	} else {
		return nil, "", fmt.Errorf("unsupported artifact archive %q", artifact.Archive)
	}
	files := make([]hosttools.StagedFile, 0, len(expected))
	for _, name := range artifact.Files {
		disk := diskName(name, string(m.HostOS))
		file, ok := found[strings.ToLower(disk)]
		if !ok {
			return nil, "", fmt.Errorf("artifact is missing declared file %s", disk)
		}
		files = append(files, file)
	}
	executable := files[0].Name
	for _, file := range files {
		if strings.TrimSuffix(strings.ToLower(file.Name), ".exe") == strings.ToLower(component.Name) {
			executable = file.Name
			break
		}
	}
	return files, executable, nil
}

func writeStagedFileFromPath(source, destination, hostOS string) (hosttools.StagedFile, error) {
	input, err := os.Open(source)
	if err != nil {
		return hosttools.StagedFile{}, fmt.Errorf("open artifact file: %w", err)
	}
	defer input.Close()
	return copyStagedFile(input, destination, filepath.Base(destination), hostOS)
}

func writeStagedFileFromZip(entry *zip.File, destination, hostOS string) (hosttools.StagedFile, error) {
	if entry.UncompressedSize64 > maxExtractedFileBytes {
		return hosttools.StagedFile{}, fmt.Errorf("artifact file %s exceeds the extraction limit", entry.Name)
	}
	input, err := entry.Open()
	if err != nil {
		return hosttools.StagedFile{}, fmt.Errorf("open archive entry: %w", err)
	}
	defer input.Close()
	return copyStagedFile(io.LimitReader(input, maxExtractedFileBytes+1), destination, filepath.Base(destination), hostOS)
}

func copyStagedFile(input io.Reader, destination, name, hostOS string) (hosttools.StagedFile, error) {
	mode := os.FileMode(0o644)
	if !strings.EqualFold(hostOS, "windows") {
		mode = 0o755
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return hosttools.StagedFile{}, fmt.Errorf("create staged file %s: %w", name, err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hasher), input)
	closeErr := file.Close()
	if copyErr != nil {
		return hosttools.StagedFile{}, fmt.Errorf("extract %s: %w", name, copyErr)
	}
	if closeErr != nil {
		return hosttools.StagedFile{}, fmt.Errorf("close %s: %w", name, closeErr)
	}
	if written > maxExtractedFileBytes {
		return hosttools.StagedFile{}, fmt.Errorf("artifact file %s exceeds the extraction limit", name)
	}
	return hosttools.StagedFile{Name: name, SHA256: hex.EncodeToString(hasher.Sum(nil)), SizeBytes: written}, nil
}

func diskName(name, hostOS string) string {
	name = strings.TrimSpace(name)
	if strings.EqualFold(hostOS, "windows") && name != "" && !strings.Contains(filepath.Base(name), ".") {
		return name + ".exe"
	}
	return name
}

func publishDirectory(stage, destination string) error {
	backup := destination + ".previous-" + fmt.Sprint(time.Now().UnixNano())
	hadExisting := false
	if _, err := os.Stat(destination); err == nil {
		if err := os.Rename(destination, backup); err != nil {
			return fmt.Errorf("preserve existing component: %w", err)
		}
		hadExisting = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect component destination: %w", err)
	}
	if err := os.Rename(stage, destination); err != nil {
		if hadExisting {
			_ = os.Rename(backup, destination)
		}
		return fmt.Errorf("publish component: %w", err)
	}
	if hadExisting {
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("remove previous component: %w", err)
		}
	}
	return nil
}
