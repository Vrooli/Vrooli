package resources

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

	platform "github.com/vrooli/platform-go"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

const (
	managedUpdateSchemaVersion   = 1
	managedUpdateProofMaxAge     = 10 * time.Second
	managedUpdateRestoreAttempts = 4
	managedUpdateConfigMaxBytes  = 1 << 20
)

var (
	managedUpdateKey      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	managedUpdateResource = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

type ManagedUpdatePhase string

const (
	UpdatePrepared               ManagedUpdatePhase = "prepared"
	UpdateRollbackProbeStarting  ManagedUpdatePhase = "rollback_probe_starting"
	UpdateRollbackProbeVerifying ManagedUpdatePhase = "rollback_probe_verifying"
	UpdateCandidateStarting      ManagedUpdatePhase = "candidate_starting"
	UpdateCandidateVerifying     ManagedUpdatePhase = "candidate_verifying"
	UpdateCandidateReady         ManagedUpdatePhase = "candidate_ready"
	UpdatePrimaryStopping        ManagedUpdatePhase = "primary_stopping"
	UpdatePrimaryStarting        ManagedUpdatePhase = "primary_starting"
	UpdatePrimaryVerifying       ManagedUpdatePhase = "primary_verifying"
	UpdateCommitting             ManagedUpdatePhase = "committing"
	UpdatePreserving             ManagedUpdatePhase = "preserving"
	UpdatePreserveCommitting     ManagedUpdatePhase = "preserve_committing"
	UpdateRestoring              ManagedUpdatePhase = "restoring"
	UpdateRestoreStarting        ManagedUpdatePhase = "restore_starting"
	UpdateRestoreVerifying       ManagedUpdatePhase = "restore_verifying"
	UpdateRestoreCommitting      ManagedUpdatePhase = "restore_committing"
	UpdateRecoveryNeeded         ManagedUpdatePhase = "recovery_needed"
	UpdateSucceeded              ManagedUpdatePhase = "succeeded"
	UpdateFailedPreserved        ManagedUpdatePhase = "failed_preserved"
	UpdateFailedRestored         ManagedUpdatePhase = "failed_restored"
	UpdateAborted                ManagedUpdatePhase = "aborted"
	UpdateResourceDisabled       ManagedUpdatePhase = "resource_disabled"
)

// ManagedUpdateContract freezes source declarations and a verified artifact.
// It does not capture the caller's environment or resolve credential references.
// Legacy v1 file-backed contracts retain their original digest and resolve the
// declared resource asset when preparing a recovered role.
type ManagedUpdateContract struct {
	Manifest         ResourceManifest       `json:"manifest"`
	Artifact         ManagedServiceArtifact `json:"artifact"`
	ConfigFile       string                 `json:"config_file,omitempty"`
	ConfigSHA256     string                 `json:"config_sha256,omitempty"`
	ConfigBytes      []byte                 `json:"config_bytes,omitempty"`
	Digest           string                 `json:"digest"`
	legacyFileConfig bool                   `json:"-"`
}

func newManagedUpdateContract(m ResourceManifest, artifact ManagedServiceArtifact) (ManagedUpdateContract, error) {
	if m.ManagedService != nil && m.ManagedService.Config != nil && m.ManagedService.Config.ContentFile != "" {
		return ManagedUpdateContract{}, fmt.Errorf("file-backed update configuration must be frozen from its resource root")
	}
	return newManagedUpdateContractWithConfig(m, artifact, "", nil)
}

func newManagedUpdateContractForResource(m ResourceManifest, artifact ManagedServiceArtifact, resourceRoot string) (ManagedUpdateContract, error) {
	if m.ManagedService == nil || m.ManagedService.Config == nil || m.ManagedService.Config.ContentFile == "" {
		return newManagedUpdateContract(m, artifact)
	}
	content, err := readManagedUpdateConfigFile(resourceRoot, m.ManagedService.Config.ContentFile)
	if err != nil {
		return ManagedUpdateContract{}, err
	}
	return newManagedUpdateContractWithConfig(m, artifact, m.ManagedService.Config.ContentFile, content)
}

func newManagedUpdateContractWithConfig(m ResourceManifest, artifact ManagedServiceArtifact, configFile string, configBytes []byte) (ManagedUpdateContract, error) {
	encoded, err := json.Marshal(m)
	if err != nil {
		return ManagedUpdateContract{}, err
	}
	var frozen ResourceManifest
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		return ManagedUpdateContract{}, err
	}
	c := ManagedUpdateContract{Manifest: frozen, Artifact: artifact, ConfigFile: configFile, ConfigBytes: append([]byte(nil), configBytes...)}
	if len(c.ConfigBytes) > 0 {
		sum := sha256.Sum256(c.ConfigBytes)
		c.ConfigSHA256 = hex.EncodeToString(sum[:])
	}
	c.Digest = c.digest()
	return c, c.validate()
}

func readManagedUpdateConfigFile(resourceRoot, relative string) ([]byte, error) {
	if resourceRoot == "" || filepath.IsAbs(relative) || filepath.Clean(relative) != relative || strings.ContainsRune(relative, 0) {
		return nil, fmt.Errorf("update config asset requires a canonical resource-relative path")
	}
	base, err := filepath.EvalSymlinks(resourceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve update config resource root: %w", err)
	}
	asset, err := filepath.EvalSymlinks(filepath.Join(base, filepath.FromSlash(relative)))
	if err != nil {
		return nil, fmt.Errorf("resolve update config asset: %w", err)
	}
	rel, err := filepath.Rel(base, asset)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("update config asset escapes its resource root")
	}
	f, err := os.Open(asset)
	if err != nil {
		return nil, fmt.Errorf("open update config asset: %w", err)
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > managedUpdateConfigMaxBytes {
		return nil, fmt.Errorf("update config asset must be a nonempty regular file no larger than %d bytes", managedUpdateConfigMaxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, managedUpdateConfigMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > managedUpdateConfigMaxBytes || strings.ContainsRune(string(data), 0) {
		return nil, fmt.Errorf("update config asset is unreadable, empty, oversized or contains NUL")
	}
	after, err := f.Stat()
	if err != nil || before.Size() != after.Size() || before.ModTime() != after.ModTime() || !os.SameFile(before, after) || int64(len(data)) != after.Size() {
		return nil, fmt.Errorf("update config asset changed while it was frozen")
	}
	return data, nil
}

func (c ManagedUpdateContract) digest() string {
	data, _ := json.Marshal(struct {
		Manifest     ResourceManifest       `json:"manifest"`
		Artifact     ManagedServiceArtifact `json:"artifact"`
		ConfigFile   string                 `json:"config_file,omitempty"`
		ConfigSHA256 string                 `json:"config_sha256,omitempty"`
	}{c.Manifest, c.Artifact, c.ConfigFile, c.ConfigSHA256})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func updateDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(s)
	return err == nil && hex.EncodeToString(decoded) == s
}

func (c ManagedUpdateContract) validate() error {
	if err := manifestpkg.ValidateManagedServiceUpdate(c.Manifest); err != nil {
		return err
	}
	if c.Manifest.ManagedService == nil || !managedUpdateResource.MatchString(c.Manifest.Name) || c.Artifact.Resource != c.Manifest.Name || c.Artifact.Version == "" || c.Manifest.ManagedService.Artifact.Version != c.Artifact.Version || !filepath.IsAbs(c.Artifact.Path) || filepath.Clean(c.Artifact.Path) != c.Artifact.Path || !updateDigest(c.Artifact.SHA256) {
		return fmt.Errorf("update contract requires a retained resource artifact identity")
	}
	config := c.Manifest.ManagedService.Config
	if config != nil && config.ContentFile != "" {
		legacyConfig := c.legacyFileConfig && c.ConfigFile == "" && c.ConfigSHA256 == "" && len(c.ConfigBytes) == 0 && c.Digest == c.digest()
		if !legacyConfig && (c.ConfigFile != config.ContentFile || !updateDigest(c.ConfigSHA256) || len(c.ConfigBytes) == 0 || len(c.ConfigBytes) > managedUpdateConfigMaxBytes || strings.ContainsRune(string(c.ConfigBytes), 0)) {
			return fmt.Errorf("update contract requires frozen bytes for its declared config asset")
		}
		if !legacyConfig {
			sum := sha256.Sum256(c.ConfigBytes)
			if c.ConfigSHA256 != hex.EncodeToString(sum[:]) {
				return fmt.Errorf("frozen update config digest mismatch")
			}
		}
	} else if c.ConfigFile != "" || c.ConfigSHA256 != "" || len(c.ConfigBytes) != 0 {
		return fmt.Errorf("update contract contains undeclared config asset bytes")
	}
	if !updateDigest(c.Digest) || c.Digest != c.digest() {
		return fmt.Errorf("update launch contract digest mismatch")
	}
	selected, err := c.Manifest.ManagedService.Artifact.ForCurrentPlatform()
	if err != nil || selected.SHA256 != c.Artifact.SHA256 {
		return fmt.Errorf("update launch artifact differs from the frozen platform contract")
	}
	return nil
}

// markLegacyFileConfig permits only pre-freeze contracts whose old digest still
// matches. New constructors never set this in-memory compatibility marker.
func (c *ManagedUpdateContract) markLegacyFileConfig() {
	if c == nil || c.Manifest.ManagedService == nil || c.Manifest.ManagedService.Config == nil || c.Manifest.ManagedService.Config.ContentFile == "" ||
		c.ConfigFile != "" || c.ConfigSHA256 != "" || len(c.ConfigBytes) != 0 {
		return
	}
	c.legacyFileConfig = c.Digest == c.digest()
}

func (c ManagedUpdateContract) withArtifact(artifact ManagedServiceArtifact) (ManagedUpdateContract, error) {
	c.Artifact = artifact
	c.Digest = c.digest()
	return c, c.validate()
}

func (c ManagedUpdateContract) withConfigBytes(file string, data []byte) (ManagedUpdateContract, error) {
	c.ConfigFile = file
	c.ConfigBytes = append([]byte(nil), data...)
	c.ConfigSHA256 = ""
	if len(c.ConfigBytes) > 0 {
		sum := sha256.Sum256(c.ConfigBytes)
		c.ConfigSHA256 = hex.EncodeToString(sum[:])
	}
	c.Digest = c.digest()
	return c, c.validate()
}

func exclusiveStopStart(u ManagedServiceUpdate) bool {
	return u.Target.Manifest.ManagedService != nil && u.Target.Manifest.ManagedService.UpdatePolicy != nil &&
		u.Target.Manifest.ManagedService.UpdatePolicy.Strategy == resourcedeployment.UpdateStrategyExclusiveStopStart
}

// ManagedUpdateProof records an observation for one exact process. The effect
// owner must probe native identity and listener ownership again before a stop;
// serializing these fields alone does not prove anything about a live process.
type ManagedUpdateProof struct {
	PID            int                        `json:"pid"`
	Incarnation    string                     `json:"incarnation"`
	InstanceID     string                     `json:"instance_id"`
	ArtifactSHA256 string                     `json:"artifact_sha256"`
	ObservedAt     time.Time                  `json:"observed_at"`
	OwnedListener  bool                       `json:"owned_listener"`
	Ready          bool                       `json:"ready"`
	Metrics        []ManagedUpdateMetricProof `json:"metrics,omitempty"`
}

// ManagedUpdateLaunchIntent is persisted before a resource service dispatch.
// Its identity is independent of a bounded job's deadline: the only working
// connector must remain alive even if rollback needs operator intervention.
// The native service owner must bind this identity to its durable service unit.
// Only the token hash is retained here; the token is never a receipt field.
type ManagedUpdateLaunchIntent struct {
	InstanceID         string                 `json:"instance_id"`
	OwnershipTokenHash string                 `json:"ownership_token_hash"`
	ContractDigest     string                 `json:"contract_digest"`
	NativeIntent       platform.ServiceIntent `json:"native_intent"`
	Runtime            ManagedUpdateRuntime   `json:"runtime"`
}

type ManagedUpdateProcess struct {
	Intent     *ManagedUpdateLaunchIntent `json:"intent,omitempty"`
	State      *ManagedServiceState       `json:"state,omitempty"`
	Proof      *ManagedUpdateProof        `json:"proof,omitempty"`
	Quiescence *ManagedUpdateQuiescence   `json:"quiescence,omitempty"`
	NativeRef  *platform.ServiceRef       `json:"native_ref,omitempty"`
}

// Quiescence is an exact-identity observation, not a failed readiness probe.
// A dispatched intent without a process receipt still needs native unit and
// process exclusion before its identity may be retired.
type ManagedUpdateQuiescence struct {
	InstanceID         string    `json:"instance_id"`
	OwnershipTokenHash string    `json:"ownership_token_hash"`
	PID                int       `json:"pid,omitempty"`
	Incarnation        string    `json:"incarnation,omitempty"`
	ObservedAt         time.Time `json:"observed_at"`
	NativeAbsent       bool      `json:"native_absent"`
	ProcessesAbsent    bool      `json:"processes_absent"`
	ListenerAbsent     bool      `json:"listener_absent"`
}

type ManagedUpdateRetiredRestore struct {
	Process   ManagedUpdateProcess `json:"process"`
	RetiredAt time.Time            `json:"retired_at"`
}

// ManagedServiceUpdate is the durable checkpoint. Intent phases precede their
// effect. Reconciliation must observe the exact persisted launch identity,
// never redispatch because the caller failed to receive an acknowledgement.
type ManagedServiceUpdate struct {
	SchemaVersion                 int                              `json:"schema_version"`
	ID                            string                           `json:"id"`
	RequestID                     string                           `json:"request_id"`
	Resource                      string                           `json:"resource"`
	Revision                      uint64                           `json:"revision"`
	Phase                         ManagedUpdatePhase               `json:"phase"`
	CreatedAt                     time.Time                        `json:"created_at"`
	UpdatedAt                     time.Time                        `json:"updated_at"`
	SourceRevision                string                           `json:"source_revision"`
	RollbackOf                    string                           `json:"rollback_of,omitempty"`
	Target                        ManagedUpdateContract            `json:"target"`
	Rollback                      ManagedUpdateContract            `json:"rollback"`
	Credentials                   *ManagedUpdateCredentialSnapshot `json:"credentials,omitempty"`
	Capacity                      *ManagedUpdateCapacityBudget     `json:"capacity,omitempty"`
	OpenRGBPolicies               *openRGBManagedUpdatePolicies    `json:"openrgb_policies,omitempty"`
	RollbackQualificationRequired bool                             `json:"rollback_qualification_required"`
	RollbackQualifiedAt           *time.Time                       `json:"rollback_qualified_at,omitempty"`
	RollbackProbe                 ManagedUpdateProcess             `json:"rollback_probe"`
	RollbackProbeQuiescent        bool                             `json:"rollback_probe_quiescent"`
	Original                      ManagedServiceState              `json:"original"`
	OriginalScope                 *platform.ServiceScopeRef        `json:"original_scope,omitempty"`
	OriginalProof                 *ManagedUpdateProof              `json:"original_proof,omitempty"`
	Candidate                     ManagedUpdateProcess             `json:"candidate"`
	Primary                       ManagedUpdateProcess             `json:"primary"`
	Restored                      ManagedUpdateProcess             `json:"restored"`
	RetiredRestores               []ManagedUpdateRetiredRestore    `json:"retired_restores,omitempty"`
	Error                         string                           `json:"error,omitempty"`
	CandidateQuiescent            bool                             `json:"candidate_quiescent"`
	PrimaryStopVerified           bool                             `json:"primary_stop_verified"`
	PrimaryQuiescent              bool                             `json:"primary_quiescent"`
	AbortRequested                bool                             `json:"abort_requested"`
	RecoveryFrom                  ManagedUpdatePhase               `json:"recovery_from,omitempty"`
}

func (p ManagedUpdatePhase) Terminal() bool {
	switch p {
	case UpdateSucceeded, UpdateFailedPreserved, UpdateFailedRestored, UpdateAborted, UpdateResourceDisabled:
		return true
	}
	return false
}
