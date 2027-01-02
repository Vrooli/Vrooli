package resources

import (
	"bytes"
	"context"
	"crypto/rand"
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

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	runtimestorage "github.com/vrooli/vrooli/internal/resources/runtime/storage"
	"github.com/vrooli/vrooli/internal/tuning"
)

func (s *ManagedServiceSupervisor) LogsTail(out io.Writer, maxTailLines int) error {
	file, err := os.Open(s.logPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open managed-service log: %w", err)
	}
	defer file.Close()
	if maxTailLines <= 0 {
		maxTailLines = 200
	}
	if maxTailLines > 1000 {
		maxTailLines = 1000
	}
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat managed-service log: %w", err)
	}
	const maxTailBytes = 1 << 20
	start := info.Size() - maxTailBytes
	if start < 0 {
		start = 0
	}
	data := make([]byte, info.Size()-start)
	n, err := file.ReadAt(data, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read managed-service log tail: %w", err)
	}
	data = data[:n]
	bytesOmitted := start > 0
	if bytesOmitted {
		if newline := bytes.IndexByte(data, '\n'); newline >= 0 {
			data = data[newline+1:]
		}
	}
	lineStart := 0
	lines := 0
	for index := len(data) - 1; index >= 0; index-- {
		if data[index] != '\n' {
			continue
		}
		lines++
		if lines == maxTailLines {
			lineStart = index + 1
			break
		}
	}
	if lineStart > 0 {
		data = data[lineStart:]
	}
	if _, err := fmt.Fprintf(out, "--- last up to %d lines (bounded to %d bytes); full log: %s ---\n", maxTailLines, maxTailBytes, s.logPath); err != nil {
		return err
	}
	if bytesOmitted {
		if _, err := fmt.Fprintln(out, "[older log bytes omitted]"); err != nil {
			return err
		}
	}
	_, err = out.Write(data)
	return err
}

// Attest creates non-secret broker evidence only after checking the live
// process environment against the persisted token hash. A caller must supply
// the authenticated local control capability that will manage this instance.
func (s *ManagedServiceSupervisor) Attest(endpoint, controlCapability string) (OwnershipAttestation, error) {
	state, running, err := s.Status()
	if err != nil {
		return OwnershipAttestation{}, fmt.Errorf("attest managed-service ownership: %w", err)
	}
	if !running {
		return OwnershipAttestation{}, fmt.Errorf("attest managed-service ownership: service is not running")
	}
	if !isLoopbackManagedEndpoint(endpoint) || strings.TrimSpace(controlCapability) == "" {
		return OwnershipAttestation{}, fmt.Errorf("managed-service attestation requires loopback endpoint and local control capability")
	}
	now := s.now().UTC()
	proof := managedServiceAttestationProof(state, endpoint, controlCapability)
	return OwnershipAttestation{Generation: managedLaunchDataGeneration(state), SelectedData: state.SelectedData, InstanceID: state.InstanceID, ArtifactSHA256: state.ArtifactSHA256, Endpoint: endpoint, ControlCapability: controlCapability, IssuedAt: now, ExpiresAt: now.Add(tuning.ArtifactRetentionWindow()), Proof: proof}, nil
}

func managedServiceAttestationProof(state ManagedServiceState, endpoint, controlCapability string) string {
	fields := []string{state.InstanceID, state.ArtifactSHA256, endpoint, controlCapability, state.OwnershipTokenHash}
	if state.SelectedData != nil {
		fields = append(fields, managedLaunchDataGeneration(state), state.SelectedData.Name, state.SelectedData.SHA256)
	}
	return resourceenv.ManagedServiceTokenHash(strings.Join(fields, "\x00"))
}

func managedLaunchDataGeneration(state ManagedServiceState) string {
	if state.SelectedData == nil || state.Incarnation == "" {
		return ""
	}
	return resourceenv.ManagedServiceTokenHash(state.Incarnation + "\x00" + state.OwnershipTokenHash)
}

func matchesManagedSelectedData(state ManagedServiceState, attestation OwnershipAttestation) bool {
	if attestation.Generation != managedLaunchDataGeneration(state) {
		return false
	}
	if state.SelectedData == nil || attestation.SelectedData == nil {
		return state.SelectedData == nil && attestation.SelectedData == nil
	}
	return attestation.Generation != "" && *state.SelectedData == *attestation.SelectedData
}

func verifyManagedServiceAttestation(resource string, attestation OwnershipAttestation) error {
	if strings.TrimSpace(attestation.InstanceID) == "" || strings.TrimSpace(attestation.ArtifactSHA256) == "" || !isLoopbackManagedEndpoint(attestation.Endpoint) || strings.TrimSpace(attestation.ControlCapability) == "" || strings.TrimSpace(attestation.Proof) == "" || attestation.IssuedAt.IsZero() || attestation.ExpiresAt.IsZero() {
		return fmt.Errorf("managed-service ownership attestation is incomplete")
	}
	now := time.Now()
	if !attestation.ExpiresAt.After(now) || attestation.IssuedAt.After(now.Add(time.Minute)) || attestation.ExpiresAt.Sub(attestation.IssuedAt) > tuning.AttestationValidityWindow() {
		return fmt.Errorf("managed-service ownership attestation is stale or invalid")
	}
	supervisor, _, err := managedServiceSupervisorFor(resource)
	if err != nil {
		return err
	}
	state, running, err := supervisor.Status()
	if err != nil {
		return fmt.Errorf("attested managed-service is not running: %w", err)
	}
	if !running {
		return fmt.Errorf("attested managed-service is not running")
	}
	if state.InstanceID != attestation.InstanceID || state.ArtifactSHA256 != attestation.ArtifactSHA256 || !matchesManagedSelectedData(state, attestation) || managedServiceAttestationProof(state, attestation.Endpoint, attestation.ControlCapability) != attestation.Proof {
		return fmt.Errorf("managed-service ownership attestation does not match supervisor state")
	}
	return nil
}

func (s *ManagedServiceSupervisor) readState() (ManagedServiceState, error) {
	data, err := os.ReadFile(s.statePath)
	if err != nil {
		return ManagedServiceState{}, err
	}
	var state ManagedServiceState
	if err := json.Unmarshal(data, &state); err != nil {
		return ManagedServiceState{}, fmt.Errorf("parse managed-service state: %w", err)
	}
	// Host-tool artifacts are verified by executable presence/version rather
	// than a manifest digest. The supervisor still needs a stable artifact
	// identity for PID-reuse protection and ownership attestations, so derive
	// it from the verified executable when older state lacks a digest.
	if strings.TrimSpace(state.ArtifactSHA256) == "" && strings.TrimSpace(state.ArtifactPath) != "" {
		digest, digestErr := managedFileSHA256(state.ArtifactPath)
		if digestErr == nil {
			state.ArtifactSHA256 = digest
		}
	}
	if state.PID < 0 || strings.TrimSpace(state.InstanceID) == "" || strings.TrimSpace(state.OwnershipTokenHash) == "" || strings.TrimSpace(state.ArtifactSHA256) == "" || strings.TrimSpace(state.ArtifactVersion) == "" {
		return ManagedServiceState{}, fmt.Errorf("managed-service state is incomplete")
	}
	if state.InitialLaunch != nil {
		if err := validateManagedInitialServing(state); err != nil {
			return ManagedServiceState{}, err
		}
	}
	if state.UpdateLaunch != nil {
		if err := validateManagedUpdateServing(state); err != nil {
			return ManagedServiceState{}, err
		}
	}
	return state, nil
}

func newManagedServiceInstanceID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate managed-service identity: %w", err)
	}
	return fmt.Sprintf("ms-%x", value), nil
}

func newManagedServiceToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate managed-service ownership token: %w", err)
	}
	return fmt.Sprintf("mst-%x", value), nil
}

func verifyManagedServiceOwnership(state ManagedServiceState) error {
	if state.Incarnation != "" {
		actual, err := managedServiceProcessIncarnation(state.PID)
		if err != nil || actual != state.Incarnation {
			return fmt.Errorf("managed-service process incarnation is unavailable or does not match")
		}
	}
	env, err := readManagedServiceEnvironment(state.PID)
	if err != nil {
		// A host that cannot observe environments (not a denied or failed
		// read) still has the executable-identity proof below.
		if errors.Is(err, platform.ErrUnsupported) && state.Incarnation != "" && managedServiceExecutableMatchesArtifact(state) {
			return nil
		}
		return fmt.Errorf("verify managed-service process ownership: %w", err)
	}
	if token := env[managedServiceOwnershipTokenEnv]; token != "" && resourceenv.ManagedServiceTokenHash(token) == state.OwnershipTokenHash {
		return nil
	}
	// Some otherwise legitimate managed services deliberately clear their
	// environment after startup (Redis does this when proc-title rewriting is
	// enabled). In that case, retain a process-identity proof: the live
	// executable must still be the verified artifact recorded by the supervisor.
	// This does not accept an arbitrary PID, port, or process name, and it also
	// requires the launch's recorded OS incarnation: executable paths can be
	// reused by later processes. A nonempty contradictory token is never a
	// cleared environment and cannot be overruled by an executable match.
	if env[managedServiceOwnershipTokenEnv] == "" && state.Incarnation != "" && managedServiceExecutableMatchesArtifact(state) {
		return nil
	}
	return fmt.Errorf("managed-service process ownership token does not match")
}

func (s *ManagedServiceSupervisor) writeState(state ManagedServiceState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return runtimestorage.WriteFileAtomic(s.statePath, data, tuning.PermSecret)
}

func managedServiceArtifactPath(controller *Controller, manifest ResourceManifest) (string, error) {
	if manifest.ManagedService == nil {
		return "", fmt.Errorf("managed_service is required")
	}
	artifact := manifest.ManagedService.Artifact
	if err := artifact.Validate(); err != nil {
		return "", err
	}
	if strings.EqualFold(strings.TrimSpace(artifact.Verification), "host-tool") {
		path, err := exec.LookPath(strings.TrimSpace(artifact.Path))
		if err != nil {
			return "", fmt.Errorf("locate managed-service host tool %q: %w", artifact.Path, err)
		}
		return filepath.Abs(path)
	}
	if manifest.ManagedService.SourceSelectionRequired || manifest.ManagedService.HostToolExecutable != "" {
		choice, selected, err := controller.ManagedServiceSource(context.Background(), manifest.Name)
		if err != nil {
			return "", err
		}
		if manifest.ManagedService.SourceSelectionRequired && !selected {
			return "", fmt.Errorf("resource %s requires an explicit source choice; run `vrooli resource source %s managed` or `vrooli resource source %s host`", manifest.Name, manifest.Name, manifest.Name)
		}
		if selected && choice.Mode == "host" {
			if manifest.Name == openRGBResourceName {
				profile, err := openRGBReleaseProfileForCurrentHost()
				if err != nil || profile.validate() != nil || choice.Executable == "" || !filepath.IsAbs(choice.Executable) || choice.Version != openRGBAppImageVersion || !profile.acceptsArtifactSHA256(choice.SHA256) {
					return "", errors.Join(errors.New("OpenRGB adopted source record differs from its exact native release profile"), err)
				}
				return choice.Executable, nil
			}
			if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
				return "", fmt.Errorf("resource %s host-tool adoption is only qualified for linux-amd64; this host is %s-%s", manifest.Name, runtime.GOOS, runtime.GOARCH)
			}
			if choice.Executable == "" || !filepath.IsAbs(choice.Executable) || choice.Version != manifest.ManagedService.HostToolVersion || choice.SHA256 == "" {
				return "", fmt.Errorf("resource %s adopted host source record is incomplete or no longer matches its declaration", manifest.Name)
			}
			return choice.Executable, nil
		}
		if selected && choice.Mode != "managed" {
			return "", fmt.Errorf("resource %s has unsupported source selection %q", manifest.Name, choice.Mode)
		}
	}
	return managedServiceArtifactStorePath(controller, manifest)
}

// managedServiceArtifactStorePath resolves managed storage without consulting
// mutable source-selection state. Admission uses it before acquiring a lease.
func managedServiceArtifactStorePath(controller *Controller, manifest ResourceManifest) (string, error) {
	artifact := manifest.ManagedService.Artifact
	// Acquired servers live in the immutable per-user artifact store. This is
	// also the default when a manifest does not need a separate desktop bundle
	// filename; the resource checkout is never treated as an install location.
	if manifest.ManagedService.Acquisition != nil && artifact.BundleArtifact == "" {
		root, err := managedServiceArtifactStoreRoot(controller.Home)
		if err != nil {
			return "", err
		}
		name := filepath.Base(filepath.FromSlash(artifact.Path))
		if name == "." || name == string(filepath.Separator) || name == "" {
			return "", fmt.Errorf("managed-service artifact path has no install name")
		}
		return filepath.Join(root, manifest.Name, artifact.Version, name), nil
	}
	// A bundled server is delivered with the signed Vrooli release, rather
	// than the source checkout. This keeps an installed control plane usable
	// with VROOLI_INSTALL_SOURCE=0 and makes the launch path independent of a
	// mutable working tree. The checksum is still verified immediately before
	// execution by the driver and supervisor.
	if artifact.BundleArtifact != "" {
		name, err := artifact.BundleArtifactForPlatform(runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return "", err
		}
		return BundledServiceArtifactPath(controller.Home, manifest.Name, artifact.Version, name)
	}
	root := filepath.Join(controller.Root, "resources", manifest.Name)
	path := filepath.Join(root, filepath.FromSlash(artifact.Path))
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("managed-service artifact path escapes resource root")
	}
	return path, nil
}

// BundledServiceArtifactPath locates a versioned file in the immutable store.
// Consumers still have to verify the file against the manifest before use.
func BundledServiceArtifactPath(home, resource, version, filename string) (string, error) {
	for _, part := range []string{resource, version, filename} {
		if !filepath.IsLocal(part) || part == "." || strings.ContainsAny(part, `/\`) {
			return "", fmt.Errorf("invalid managed-service artifact coordinate")
		}
	}
	root, err := managedServiceArtifactStoreRoot(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, resource, version, filename), nil
}

func managedServiceArtifactStoreRoot(home string) (string, error) {
	root := strings.TrimSpace(os.Getenv("VROOLI_RESOURCE_ARTIFACT_DIR"))
	if root == "" {
		runtimeHome, err := repocontract.VrooliUserRoot(home)
		if err != nil {
			return "", fmt.Errorf("resolve runtime home: %w", err)
		}
		root = filepath.Join(runtimeHome, "artifacts")
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("managed-service artifact root must be absolute")
	}
	if err := runtimestorage.RefusePersonsRuntimeFolder(root); err != nil {
		return "", err
	}
	return filepath.Clean(root), nil
}

func managedServiceStopContext(parent context.Context, manifest ResourceManifest) (context.Context, context.CancelFunc) {
	seconds := manifest.Lifecycle.StopTimeoutSeconds
	if seconds <= 0 {
		seconds = 30
	}
	return context.WithTimeout(parent, tuning.ManagedServiceConfiguredTimeout(time.Duration(seconds)*time.Second))
}
