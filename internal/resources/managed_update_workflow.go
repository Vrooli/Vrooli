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

// Validate checks the checkpoint's invariants. Each check owns one kind of
// evidence, so a failure names the invariant that broke instead of a position
// in a 200-line sequence.
func (u ManagedServiceUpdate) Validate() error {
	for _, check := range []func() error{
		u.validateIdentity,
		u.validateContracts,
		u.validateOriginalOwnership,
		u.validateUpdatePolicy,
		u.validateRoleEvidence,
		u.validateQuiescenceOwnership,
		u.validateRetiredRestorations,
		u.validateRoleIdentityUniqueness,
		u.validateRollbackQualification,
		u.validatePhase,
		u.validateTerminalPhase,
	} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (u ManagedServiceUpdate) validateIdentity() error {
	if err := validateOpenRGBUpdateSnapshot(u); err != nil {
		return err
	}
	if u.RollbackOf != "" && (!managedUpdateKey.MatchString(u.RollbackOf) || u.RollbackOf == u.RequestID) {
		return fmt.Errorf("invalid retained rollback request identity")
	}
	if !validUpdateCheckpoint(u) {
		return fmt.Errorf("invalid update checkpoint identity, version or timestamps")
	}
	if u.Capacity != nil {
		if err := u.Capacity.validate(u); err != nil {
			return err
		}
	}
	return nil
}

func validUpdateCheckpoint(u ManagedServiceUpdate) bool {
	return u.SchemaVersion == managedUpdateSchemaVersion &&
		managedUpdateKey.MatchString(u.ID) &&
		managedUpdateKey.MatchString(u.RequestID) &&
		managedUpdateResource.MatchString(u.Resource) &&
		u.Revision != 0 &&
		!u.CreatedAt.IsZero() &&
		!u.UpdatedAt.Before(u.CreatedAt) &&
		updateDigest(u.SourceRevision)
}

func (u ManagedServiceUpdate) validateContracts() error {
	for _, c := range []ManagedUpdateContract{u.Target, u.Rollback} {
		if err := c.validate(); err != nil {
			return err
		}
		if c.Manifest.Name != u.Resource {
			return fmt.Errorf("update contract names a different resource")
		}
	}
	if u.Credentials != nil {
		if err := u.Credentials.validate(u); err != nil {
			return err
		}
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalOwnership() error {
	if !validOriginalUpdateState(u.Original, u.Rollback) {
		return fmt.Errorf("update requires the exact retained primary identity")
	}
	if err := u.validateOriginalScope(); err != nil {
		return err
	}
	if err := u.validateOriginalLaunch(); err != nil {
		return err
	}
	return u.validateOriginalInitialLaunch()
}

func (u ManagedServiceUpdate) validateOriginalScope() error {
	if u.OriginalScope == nil {
		return nil
	}
	ref := u.OriginalScope
	_, ticks, found := strings.Cut(u.Original.Incarnation, ":")
	if ref.ValidateIdentity() != nil || ref.RootPID != u.Original.PID || !found || ref.RootStartTime != ticks || ref.Scope.Name != resourceServiceScopeName(u.Resource, "service") {
		return fmt.Errorf("original native service scope differs from the retained primary")
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalLaunch() error {
	if u.Original.UpdateLaunch == nil {
		return nil
	}
	if u.OriginalScope != nil || validateManagedUpdateServing(u.Original) != nil || u.Original.UpdateLaunch.Contract.Artifact.SHA256 != u.Rollback.Artifact.SHA256 {
		return fmt.Errorf("original recorded native launch differs from rollback or has two owners")
	}
	return nil
}

func (u ManagedServiceUpdate) validateOriginalInitialLaunch() error {
	if u.Original.InitialLaunch == nil {
		return nil
	}
	if u.Resource != openRGBResourceName || u.OriginalScope != nil || u.Original.UpdateLaunch != nil || validateManagedInitialServing(u.Original) != nil {
		return fmt.Errorf("original initial native launch differs from its exact retained owner")
	}
	return nil
}

func (u ManagedServiceUpdate) validateUpdatePolicy() error {
	if u.Target.Manifest.ManagedService.UpdatePolicy == nil {
		return fmt.Errorf("update target has no explicit policy")
	}
	return u.Target.Manifest.ManagedService.ValidateUpdatePolicy()
}

func (u ManagedServiceUpdate) validateRoleEvidence() error {
	if exclusiveStopStart(u) && (u.Candidate.Intent != nil || u.RollbackProbe.Intent != nil) {
		return fmt.Errorf("exclusive update cannot contain parallel candidate or rollback-probe roles")
	}
	for _, p := range []struct {
		process  ManagedUpdateProcess
		contract ManagedUpdateContract
	}{{u.RollbackProbe, u.Rollback}, {u.Candidate, u.Target}, {u.Primary, u.Target}, {u.Restored, u.Rollback}} {
		if err := u.validateRoleEvidenceFor(p.process, p.contract); err != nil {
			return err
		}
	}
	if u.OriginalProof != nil && (!matchingUpdateProof(u.OriginalProof, u.Original) || !managedUpdateMetricsQualified(u.OriginalProof, u.Rollback)) {
		return fmt.Errorf("original proof differs from retained identity")
	}
	return nil
}

func (u ManagedServiceUpdate) validateRoleEvidenceFor(process ManagedUpdateProcess, contract ManagedUpdateContract) error {
	switch {
	case invalidUpdateIntent(process, contract):
		return fmt.Errorf("invalid update launch intent")
	case u.roleMemoryCeilingDiffers(process):
		return fmt.Errorf("update role memory ceiling exceeds or differs from its reserved budget")
	case invalidUpdateProcessState(process, contract):
		return fmt.Errorf("update process differs from its launch intent")
	case nativeReceiptWithoutObservation(process):
		return fmt.Errorf("native service receipt has no process observation")
	case invalidRoleProof(process, contract):
		return fmt.Errorf("update proof differs from its process")
	}
	return nil
}

func invalidUpdateIntent(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.Intent != nil && !validUpdateIntent(process.Intent, contract)
}

func (u ManagedServiceUpdate) roleMemoryCeilingDiffers(process ManagedUpdateProcess) bool {
	return u.Capacity != nil &&
		process.Intent != nil &&
		process.Intent.Runtime.Limits.MemoryMaxBytes != managedUpdateRoleMemory
}

func invalidUpdateProcessState(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.State != nil && !validUpdateProcess(process, contract)
}

func nativeReceiptWithoutObservation(process ManagedUpdateProcess) bool {
	return process.NativeRef != nil && process.State == nil
}

func invalidRoleProof(process ManagedUpdateProcess, contract ManagedUpdateContract) bool {
	return process.Proof != nil &&
		(process.State == nil ||
			!matchingUpdateProof(process.Proof, *process.State) ||
			!managedUpdateMetricsQualified(process.Proof, contract))
}

func (u ManagedServiceUpdate) validateQuiescenceOwnership() error {
	if u.Candidate.Quiescence != nil || u.Primary.Quiescence != nil || u.RollbackProbe.Quiescence != nil {
		return fmt.Errorf("restoration retirement evidence is attached to a different role")
	}
	if !validRestoredQuiescence(u) {
		return fmt.Errorf("restoration retirement lacks exact ownership evidence")
	}
	return nil
}

func validRestoredQuiescence(u ManagedServiceUpdate) bool {
	if u.Restored.Quiescence == nil {
		return true
	}
	if !matchingUpdateQuiescence(u.Restored) {
		return false
	}
	if u.Phase == UpdateRestoring || u.Phase == UpdateResourceDisabled {
		return true
	}
	return u.PrimaryStopVerified && u.PrimaryQuiescent && u.CandidateQuiescent
}

func (u ManagedServiceUpdate) validateRetiredRestorations() error {
	if len(u.RetiredRestores) >= managedUpdateRestoreAttempts {
		return fmt.Errorf("restoration attempt history exceeds its bound")
	}
	previousRetirement := u.CreatedAt
	for _, retired := range u.RetiredRestores {
		if invalidRetiredRestoration(u, retired, previousRetirement) {
			return fmt.Errorf("invalid retired restoration identity or quiescence")
		}
		if retired.Process.Proof != nil && (retired.Process.State == nil || !matchingUpdateProof(retired.Process.Proof, *retired.Process.State)) {
			return fmt.Errorf("retired restoration proof differs from its process")
		}
		previousRetirement = retired.RetiredAt
	}
	return nil
}

func invalidRetiredRestoration(u ManagedServiceUpdate, retired ManagedUpdateRetiredRestore, previousRetirement time.Time) bool {
	return retired.RetiredAt.Before(previousRetirement) ||
		retired.RetiredAt.After(u.UpdatedAt) ||
		!validUpdateIntent(retired.Process.Intent, u.Rollback) ||
		retired.Process.State != nil && !validUpdateProcess(retired.Process, u.Rollback) ||
		!freshUpdateQuiescence(retired.Process, retired.RetiredAt)
}

// validateRoleIdentityUniqueness keeps one role from accidentally stopping
// another: a reused process or ownership token would make that possible.
func (u ManagedServiceUpdate) validateRoleIdentityUniqueness() error {
	instances := map[string]bool{u.Original.InstanceID: true}
	tokens := map[string]bool{u.Original.OwnershipTokenHash: true}
	roles := []ManagedUpdateProcess{u.RollbackProbe, u.Candidate, u.Primary, u.Restored}
	for _, retired := range u.RetiredRestores {
		roles = append(roles, retired.Process)
	}
	for _, p := range roles {
		if p.Intent == nil {
			continue
		}
		if instances[p.Intent.InstanceID] || tokens[p.Intent.OwnershipTokenHash] {
			return fmt.Errorf("update process roles reuse an ownership identity")
		}
		instances[p.Intent.InstanceID], tokens[p.Intent.OwnershipTokenHash] = true, true
	}
	return nil
}

func (u ManagedServiceUpdate) validateRollbackQualification() error {
	if !u.RollbackQualificationRequired && (u.RollbackProbe.Intent != nil || u.RollbackQualifiedAt != nil || u.RollbackProbeQuiescent) {
		return fmt.Errorf("unexpected rollback qualification state")
	}
	if u.RollbackQualifiedAt != nil && !u.validRollbackQualification() {
		return fmt.Errorf("rollback qualification lacks its historical exact readiness proof")
	}
	if u.RollbackQualificationRequired && u.Candidate.Intent != nil && u.RollbackQualifiedAt == nil {
		return fmt.Errorf("target candidate precedes required rollback qualification")
	}
	return nil
}

func (u ManagedServiceUpdate) validRollbackQualification() bool {
	qualified := freshUpdateProof(u.RollbackProbe, u.Rollback, *u.RollbackQualifiedAt)
	if exclusiveStopStart(u) {
		qualified = freshStateUpdateProof(u.OriginalProof, u.Original, *u.RollbackQualifiedAt)
	}
	return !u.RollbackQualifiedAt.Before(u.CreatedAt) &&
		!u.RollbackQualifiedAt.After(u.UpdatedAt) &&
		qualified
}

func (u ManagedServiceUpdate) validatePhase() error {
	if validate, ok := managedUpdatePhaseValidators[u.Phase]; ok {
		return validate(u)
	}
	if terminalOnlyPhase(u.Phase) {
		return nil
	}
	return fmt.Errorf("unknown update phase %q", u.Phase)
}

func terminalOnlyPhase(phase ManagedUpdatePhase) bool {
	switch phase {
	case UpdateFailedPreserved, UpdateFailedRestored, UpdateAborted, UpdateResourceDisabled:
		return true
	}
	return false
}

var managedUpdatePhaseValidators = map[ManagedUpdatePhase]func(ManagedServiceUpdate) error{
	UpdateRollbackProbeStarting:  validateRollbackProbeStarting,
	UpdateRollbackProbeVerifying: validateRollbackProbeVerifying,
	UpdatePrepared:               validatePreparedPhase,
	UpdateCandidateStarting:      validateCandidateStarting,
	UpdateCandidateVerifying:     validateCandidateIdentity,
	UpdateCandidateReady:         validateCandidateIdentity,
	UpdatePrimaryStopping:        validatePromotionPhase,
	UpdatePrimaryStarting:        validatePromotionPhase,
	UpdatePrimaryVerifying:       validatePromotionPhase,
	UpdateCommitting:             validatePromotionPhase,
	UpdateSucceeded:              validatePromotionPhase,
	UpdatePreserving:             validateRecoveryCause,
	UpdatePreserveCommitting:     validateRecoveryCause,
	UpdateRestoring:              validateRecoveryCause,
	UpdateRestoreStarting:        validateRestorePhase,
	UpdateRestoreVerifying:       validateRestorePhase,
	UpdateRestoreCommitting:      validateRestorePhase,
	UpdateRecoveryNeeded:         validateRecoveryNeededPhase,
}

func validatePreparedPhase(ManagedServiceUpdate) error { return nil }

func validateCandidateStarting(u ManagedServiceUpdate) error {
	if u.Candidate.Intent == nil {
		return fmt.Errorf("candidate launch has no durable intent")
	}
	return nil
}

func validateCandidateIdentity(u ManagedServiceUpdate) error {
	if !validUpdateProcess(u.Candidate, u.Target) {
		return fmt.Errorf("candidate identity is absent")
	}
	return nil
}

func validateRollbackProbeStarting(u ManagedServiceUpdate) error {
	if !u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil || !validUpdateIntent(u.RollbackProbe.Intent, u.Rollback) {
		return fmt.Errorf("rollback qualification launch lacks intent")
	}
	return nil
}

func validateRollbackProbeVerifying(u ManagedServiceUpdate) error {
	if !u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil || !validUpdateProcess(u.RollbackProbe, u.Rollback) {
		return fmt.Errorf("rollback qualification lacks native process")
	}
	return nil
}

func validatePromotionPhase(u ManagedServiceUpdate) error {
	if u.Primary.Intent == nil {
		return fmt.Errorf("promotion lacks primary launch intent")
	}
	if err := validatePromotionCandidate(u); err != nil {
		return err
	}
	if u.Phase != UpdatePrimaryStopping && !u.PrimaryStopVerified {
		return fmt.Errorf("promotion lacks original stop evidence")
	}
	if u.Phase == UpdatePrimaryVerifying || u.Phase == UpdateCommitting || u.Phase == UpdateSucceeded {
		if !validUpdateProcess(u.Primary, u.Target) {
			return fmt.Errorf("promoted primary identity is absent")
		}
	}
	return nil
}

func validatePromotionCandidate(u ManagedServiceUpdate) error {
	if !exclusiveStopStart(u) {
		if !validUpdateProcess(u.Candidate, u.Target) {
			return fmt.Errorf("rolling promotion lacks its isolated candidate")
		}
		return nil
	}
	if u.Candidate.Intent != nil || u.RollbackProbe.Intent != nil || u.RollbackQualifiedAt == nil || !freshStateUpdateProof(u.OriginalProof, u.Original, *u.RollbackQualifiedAt) {
		return fmt.Errorf("exclusive promotion requires in-place rollback qualification and no shadow roles")
	}
	return nil
}

func validateRecoveryCause(u ManagedServiceUpdate) error {
	if u.Error == "" {
		return fmt.Errorf("recovery lacks a recorded cause")
	}
	return nil
}

func validateRestorePhase(u ManagedServiceUpdate) error {
	if !u.PrimaryStopVerified || !u.PrimaryQuiescent || u.Restored.Intent == nil || u.Error == "" {
		return fmt.Errorf("restoration lacks prior quiescence and durable intent")
	}
	if u.Phase != UpdateRestoreStarting && !validUpdateProcess(u.Restored, u.Rollback) {
		return fmt.Errorf("restoration process identity is absent")
	}
	return nil
}

func validateRecoveryNeededPhase(u ManagedServiceUpdate) error {
	if u.Error == "" || (u.RecoveryFrom != UpdatePreserving && u.RecoveryFrom != UpdateRestoring) {
		return fmt.Errorf("unresolved recovery has no continuation")
	}
	return nil
}

func (u ManagedServiceUpdate) validateTerminalPhase() error {
	// Terminal evidence is checked at its own commit time, not wall-clock now:
	// an old receipt remains readable without becoming a current-health claim.
	if !u.Phase.Terminal() {
		return nil
	}
	if u.RollbackProbe.Intent != nil && !u.RollbackProbeQuiescent {
		return fmt.Errorf("terminal update still has rollback qualification effects")
	}
	if !u.CandidateQuiescent {
		return fmt.Errorf("terminal update still has candidate effects")
	}
	if validate, ok := managedUpdateTerminalValidators[u.Phase]; ok {
		return validate(u)
	}
	return nil
}

var managedUpdateTerminalValidators = map[ManagedUpdatePhase]func(ManagedServiceUpdate) error{
	UpdateSucceeded:        validateSucceededTerminal,
	UpdateFailedPreserved:  validatePreservedFailure,
	UpdateFailedRestored:   validateRestoredFailure,
	UpdateAborted:          validateAbortedTerminal,
	UpdateResourceDisabled: validateDisabledTerminal,
}

func validateSucceededTerminal(u ManagedServiceUpdate) error {
	if u.AbortRequested || !freshUpdateProof(u.Primary, u.Target, u.UpdatedAt) {
		return fmt.Errorf("success lacks verified new primary")
	}
	return nil
}

func validatePreservedFailure(u ManagedServiceUpdate) error {
	if u.Error == "" || u.PrimaryStopVerified || !freshStateUpdateProof(u.OriginalProof, u.Original, u.UpdatedAt) {
		return fmt.Errorf("preserved failure lacks serving original")
	}
	return nil
}

func validateRestoredFailure(u ManagedServiceUpdate) error {
	if u.Error == "" || !u.PrimaryStopVerified || !u.PrimaryQuiescent || !freshUpdateProof(u.Restored, u.Rollback, u.UpdatedAt) {
		return fmt.Errorf("restored failure lacks serving rollback")
	}
	return nil
}

func validateAbortedTerminal(u ManagedServiceUpdate) error {
	if !u.AbortRequested || u.Error == "" {
		return fmt.Errorf("abort lacks operator intent")
	}
	if u.PrimaryStopVerified {
		if !u.PrimaryQuiescent || !freshUpdateProof(u.Restored, u.Rollback, u.UpdatedAt) {
			return fmt.Errorf("abort lacks restored service")
		}
		return nil
	}
	if !freshStateUpdateProof(u.OriginalProof, u.Original, u.UpdatedAt) {
		return fmt.Errorf("abort lacks preserved service")
	}
	return nil
}

func validateDisabledTerminal(u ManagedServiceUpdate) error {
	if u.Resource != openRGBResourceName || !u.AbortRequested || u.Error == "" || !u.PrimaryStopVerified || !u.PrimaryQuiescent || u.Restored.Intent != nil && !freshUpdateQuiescence(u.Restored, u.UpdatedAt) {
		return fmt.Errorf("disabled update lacks exact original and role quiescence")
	}
	return nil
}

type ManagedUpdateEvent string

const (
	UpdateLaunchCandidate       ManagedUpdateEvent = "launch_candidate"
	UpdateLaunchRollbackProbe   ManagedUpdateEvent = "launch_rollback_probe"
	UpdateRollbackProbeStarted  ManagedUpdateEvent = "rollback_probe_started"
	UpdateRollbackProbeVerified ManagedUpdateEvent = "rollback_probe_verified"
	UpdateCandidateStarted      ManagedUpdateEvent = "candidate_started"
	UpdateCandidateVerified     ManagedUpdateEvent = "candidate_verified"
	UpdateStopPrimary           ManagedUpdateEvent = "stop_primary"
	UpdatePrimaryStopped        ManagedUpdateEvent = "primary_stopped"
	UpdatePrimaryStarted        ManagedUpdateEvent = "primary_started"
	UpdatePrimaryVerified       ManagedUpdateEvent = "primary_verified"
	UpdateFinishSuccess         ManagedUpdateEvent = "finish_success"
	UpdateFailure               ManagedUpdateEvent = "failure"
	UpdateOriginalVerified      ManagedUpdateEvent = "original_verified"
	UpdateFinishPreserved       ManagedUpdateEvent = "finish_preserved"
	UpdateRestoreRequired       ManagedUpdateEvent = "restore_required"
	UpdateLaunchRestore         ManagedUpdateEvent = "launch_restore"
	UpdateRestoreStarted        ManagedUpdateEvent = "restore_started"
	UpdateRestoreVerified       ManagedUpdateEvent = "restore_verified"
	UpdateFinishRestored        ManagedUpdateEvent = "finish_restored"
	UpdateRecoveryFailed        ManagedUpdateEvent = "recovery_failed"
	UpdateRetryRecovery         ManagedUpdateEvent = "retry_recovery"
	UpdateRetireRestore         ManagedUpdateEvent = "retire_restore"
	UpdateBeginAbort            ManagedUpdateEvent = "begin_abort"
	UpdateFinishDisabled        ManagedUpdateEvent = "finish_disabled"
)

func beforeUpdatePromotion(p ManagedUpdatePhase) bool {
	switch p {
	case UpdatePrepared, UpdateRollbackProbeStarting, UpdateRollbackProbeVerifying, UpdateCandidateStarting, UpdateCandidateVerifying, UpdateCandidateReady:
		return true
	}
	return false
}

func duringUpdatePromotion(p ManagedUpdatePhase) bool {
	switch p {
	case UpdatePrimaryStopping, UpdatePrimaryStarting, UpdatePrimaryVerifying, UpdateCommitting:
		return true
	}
	return false
}

// transitionManagedUpdate is pure. The state owner must perform compare-and-swap
// and preserve contracts/intent identity when committing its observations.
// updateTransitionResult is one transition rule's outcome. An empty phase means
// the event was not admissible; retiredRestore marks the one admissible
// transition that deliberately keeps the current phase.
type updateTransitionResult struct {
	phase          ManagedUpdatePhase
	retiredRestore bool
}

type updateTransition func(*ManagedServiceUpdate, time.Time) updateTransitionResult

func transitionManagedUpdate(u ManagedServiceUpdate, event ManagedUpdateEvent, at time.Time) (ManagedServiceUpdate, error) {
	if err := u.Validate(); err != nil {
		return ManagedServiceUpdate{}, err
	}
	if u.Phase.Terminal() || at.Before(u.UpdatedAt) || u.Revision == ^uint64(0) {
		return ManagedServiceUpdate{}, fmt.Errorf("terminal, stale or exhausted update checkpoint")
	}
	transition, ok := managedUpdateTransitions[event]
	if !ok {
		return ManagedServiceUpdate{}, fmt.Errorf("update event %q is not admissible in phase %q or lacks required evidence", event, u.Phase)
	}
	result := transition(&u, at)
	if result.phase == u.Phase && !result.retiredRestore {
		return ManagedServiceUpdate{}, fmt.Errorf("update event %q is not admissible in phase %q or lacks required evidence", event, u.Phase)
	}
	u.Phase = result.phase
	u.Revision++
	u.UpdatedAt = at
	if err := u.Validate(); err != nil {
		return ManagedServiceUpdate{}, err
	}
	return u, nil
}

var managedUpdateTransitions = map[ManagedUpdateEvent]updateTransition{
	UpdateFinishDisabled:        transitionFinishDisabled,
	UpdateLaunchRollbackProbe:   transitionLaunchRollbackProbe,
	UpdateRollbackProbeStarted:  transitionRollbackProbeStarted,
	UpdateRollbackProbeVerified: transitionRollbackProbeVerified,
	UpdateLaunchCandidate:       transitionLaunchCandidate,
	UpdateCandidateStarted:      transitionCandidateStarted,
	UpdateCandidateVerified:     transitionCandidateVerified,
	UpdateStopPrimary:           transitionStopPrimary,
	UpdatePrimaryStopped:        transitionPrimaryStopped,
	UpdatePrimaryStarted:        transitionPrimaryStarted,
	UpdatePrimaryVerified:       transitionPrimaryVerified,
	UpdateFinishSuccess:         transitionFinishSuccess,
	UpdateFailure:               transitionFailure,
	UpdateBeginAbort:            transitionBeginAbort,
	UpdateOriginalVerified:      transitionOriginalVerified,
	UpdateFinishPreserved:       transitionFinishPreserved,
	UpdateRestoreRequired:       transitionRestoreRequired,
	UpdateLaunchRestore:         transitionLaunchRestore,
	UpdateRestoreStarted:        transitionRestoreStarted,
	UpdateRestoreVerified:       transitionRestoreVerified,
	UpdateFinishRestored:        transitionFinishRestored,
	UpdateRecoveryFailed:        transitionRecoveryFailed,
	UpdateRetryRecovery:         transitionRetryRecovery,
	UpdateRetireRestore:         transitionRetireRestore,
}

func transitionFinishDisabled(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Resource == openRGBResourceName && u.PrimaryStopVerified && u.PrimaryQuiescent && u.CandidateQuiescent && (u.RollbackProbe.Intent == nil || u.RollbackProbeQuiescent) && (u.Restored.Intent == nil || freshUpdateQuiescence(u.Restored, at)) {
		u.AbortRequested = true
		u.Error = "resource disabled after exact native original and role retirement"
		return updateTransitionResult{phase: UpdateResourceDisabled}
	}
	return updateTransitionResult{}
}

func transitionLaunchRollbackProbe(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrepared && u.RollbackQualificationRequired && u.RollbackQualifiedAt == nil && validUpdateIntent(u.RollbackProbe.Intent, u.Rollback) {
		return updateTransitionResult{phase: UpdateRollbackProbeStarting}
	}
	return updateTransitionResult{}
}

func transitionRollbackProbeStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRollbackProbeStarting && validUpdateProcess(u.RollbackProbe, u.Rollback) {
		return updateTransitionResult{phase: UpdateRollbackProbeVerifying}
	}
	return updateTransitionResult{}
}

func transitionRollbackProbeVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateRollbackProbeVerifying && freshUpdateProof(u.RollbackProbe, u.Rollback, at) {
		u.RollbackQualifiedAt = &at
		return updateTransitionResult{phase: UpdatePrepared}
	}
	return updateTransitionResult{}
}

func transitionLaunchCandidate(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrepared && (!u.RollbackQualificationRequired || u.RollbackQualifiedAt != nil) && validUpdateIntent(u.Candidate.Intent, u.Target) {
		return updateTransitionResult{phase: UpdateCandidateStarting}
	}
	return updateTransitionResult{}
}

func transitionCandidateStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateStarting && validUpdateProcess(u.Candidate, u.Target) {
		return updateTransitionResult{phase: UpdateCandidateVerifying}
	}
	return updateTransitionResult{}
}

func transitionCandidateVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateVerifying && freshUpdateProof(u.Candidate, u.Target, at) {
		return updateTransitionResult{phase: UpdateCandidateReady}
	}
	return updateTransitionResult{}
}

func transitionStopPrimary(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCandidateReady && validUpdateIntent(u.Primary.Intent, u.Target) && freshUpdateProof(u.Candidate, u.Target, at) {
		return updateTransitionResult{phase: UpdatePrimaryStopping}
	}
	if u.Phase == UpdatePrepared && exclusiveStopStart(*u) && validUpdateIntent(u.Primary.Intent, u.Target) && freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		u.RollbackQualifiedAt = &at
		u.CandidateQuiescent = true
		return updateTransitionResult{phase: UpdatePrimaryStopping}
	}
	return updateTransitionResult{}
}

func transitionPrimaryStopped(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryStopping && u.PrimaryStopVerified {
		return updateTransitionResult{phase: UpdatePrimaryStarting}
	}
	return updateTransitionResult{}
}

func transitionPrimaryStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryStarting && validUpdateProcess(u.Primary, u.Target) {
		return updateTransitionResult{phase: UpdatePrimaryVerifying}
	}
	return updateTransitionResult{}
}

func transitionPrimaryVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdatePrimaryVerifying && freshUpdateProof(u.Primary, u.Target, at) {
		return updateTransitionResult{phase: UpdateCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishSuccess(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateCommitting && u.CandidateQuiescent && freshUpdateProof(u.Primary, u.Target, at) {
		return updateTransitionResult{phase: UpdateSucceeded}
	}
	return updateTransitionResult{}
}

func transitionBeginAbort(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	u.AbortRequested = true
	u.Error = "operator requested abort"
	return transitionFailure(u, at)
}

func transitionFailure(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Error == "" {
		return updateTransitionResult{}
	}
	if beforeUpdatePromotion(u.Phase) {
		return updateTransitionResult{phase: UpdatePreserving}
	}
	if duringUpdatePromotion(u.Phase) {
		return updateTransitionResult{phase: UpdateRestoring}
	}
	return updateTransitionResult{}
}

func transitionOriginalVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdatePreserving && !u.PrimaryStopVerified && freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		return updateTransitionResult{phase: UpdatePreserveCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishPreserved(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdatePreserveCommitting || u.PrimaryStopVerified || !u.CandidateQuiescent || !freshStateUpdateProof(u.OriginalProof, u.Original, at) {
		return updateTransitionResult{}
	}
	next := UpdateFailedPreserved
	if u.AbortRequested {
		next = UpdateAborted
	}
	return updateTransitionResult{phase: next}
}

func transitionRestoreRequired(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdatePreserving || u.Phase == UpdatePreserveCommitting {
		return updateTransitionResult{phase: UpdateRestoring}
	}
	return updateTransitionResult{}
}

func transitionLaunchRestore(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoring && u.PrimaryStopVerified && u.PrimaryQuiescent && validUpdateIntent(u.Restored.Intent, u.Rollback) {
		return updateTransitionResult{phase: UpdateRestoreStarting}
	}
	return updateTransitionResult{}
}

func transitionRestoreStarted(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoreStarting && validUpdateProcess(u.Restored, u.Rollback) {
		return updateTransitionResult{phase: UpdateRestoreVerifying}
	}
	return updateTransitionResult{}
}

func transitionRestoreVerified(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase == UpdateRestoreVerifying && freshUpdateProof(u.Restored, u.Rollback, at) {
		return updateTransitionResult{phase: UpdateRestoreCommitting}
	}
	return updateTransitionResult{}
}

func transitionFinishRestored(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdateRestoreCommitting || !u.CandidateQuiescent || !freshUpdateProof(u.Restored, u.Rollback, at) {
		return updateTransitionResult{}
	}
	next := UpdateFailedRestored
	if u.AbortRequested {
		next = UpdateAborted
	}
	return updateTransitionResult{phase: next}
}

func transitionRecoveryFailed(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	switch u.Phase {
	case UpdatePreserving, UpdatePreserveCommitting:
		u.RecoveryFrom = UpdatePreserving
		return updateTransitionResult{phase: UpdateRecoveryNeeded}
	case UpdateRestoring, UpdateRestoreStarting, UpdateRestoreVerifying, UpdateRestoreCommitting:
		u.RecoveryFrom = UpdateRestoring
		return updateTransitionResult{phase: UpdateRecoveryNeeded}
	}
	return updateTransitionResult{}
}

func transitionRetryRecovery(u *ManagedServiceUpdate, _ time.Time) updateTransitionResult {
	if u.Phase != UpdateRecoveryNeeded {
		return updateTransitionResult{}
	}
	next := u.RecoveryFrom
	u.RecoveryFrom = ""
	return updateTransitionResult{phase: next}
}

func transitionRetireRestore(u *ManagedServiceUpdate, at time.Time) updateTransitionResult {
	if u.Phase != UpdateRestoring || len(u.RetiredRestores) >= managedUpdateRestoreAttempts-1 || !freshUpdateQuiescence(u.Restored, at) || u.Restored.Quiescence.ObservedAt.Before(u.UpdatedAt) {
		return updateTransitionResult{}
	}
	u.RetiredRestores = append(u.RetiredRestores, ManagedUpdateRetiredRestore{Process: u.Restored, RetiredAt: at})
	u.Restored = ManagedUpdateProcess{}
	return updateTransitionResult{phase: u.Phase, retiredRestore: true}
}

func validUpdateIntent(i *ManagedUpdateLaunchIntent, c ManagedUpdateContract) bool {
	return i != nil && managedUpdateKey.MatchString(i.InstanceID) && updateDigest(i.OwnershipTokenHash) && i.ContractDigest == c.Digest && i.NativeIntent.ValidateIdentity() == nil && i.NativeIntent.Owner == "resource-update" && i.NativeIntent.AttemptID == i.InstanceID && i.Runtime.validate() == nil
}

// The retained copy can have a different path from the running executable.
// Its bytes and version must still match the original witnessed launch.
func validOriginalUpdateState(s ManagedServiceState, c ManagedUpdateContract) bool {
	if !filepath.IsAbs(s.ArtifactPath) || filepath.Clean(s.ArtifactPath) != s.ArtifactPath {
		return false
	}
	c.Artifact.Path = s.ArtifactPath
	return validRetainedUpdateState(s, c)
}

func validRetainedUpdateState(s ManagedServiceState, c ManagedUpdateContract) bool {
	return s.PID > 0 && s.Incarnation != "" && managedUpdateKey.MatchString(s.InstanceID) && updateDigest(s.OwnershipTokenHash) && s.ArtifactSHA256 == c.Artifact.SHA256 && s.ArtifactVersion == c.Artifact.Version && s.ArtifactPath == c.Artifact.Path && !s.StartedAt.IsZero() && s.StoppedAt == nil
}

func validUpdateProcess(p ManagedUpdateProcess, c ManagedUpdateContract) bool {
	if !validUpdateIntent(p.Intent, c) || p.State == nil || !validRetainedUpdateState(*p.State, c) || p.State.InstanceID != p.Intent.InstanceID || p.State.OwnershipTokenHash != p.Intent.OwnershipTokenHash || p.NativeRef == nil || p.NativeRef.ValidateIdentity() != nil {
		return false
	}
	return p.NativeRef.MatchesIncarnation(p.State.Incarnation) && p.NativeRef.Intent == platform.OperationIntent(p.Intent.NativeIntent) && p.NativeRef.RootPID == p.State.PID
}

func matchingUpdateProof(p *ManagedUpdateProof, s ManagedServiceState) bool {
	return p != nil && p.PID == s.PID && p.Incarnation == s.Incarnation && p.InstanceID == s.InstanceID && p.ArtifactSHA256 == s.ArtifactSHA256 && !p.ObservedAt.IsZero()
}

func freshStateUpdateProof(p *ManagedUpdateProof, s ManagedServiceState, at time.Time) bool {
	return matchingUpdateProof(p, s) && p.Ready && p.OwnedListener && !p.ObservedAt.Before(s.StartedAt) && !p.ObservedAt.After(at) && at.Sub(p.ObservedAt) <= managedUpdateProofMaxAge
}

func freshUpdateProof(p ManagedUpdateProcess, c ManagedUpdateContract, at time.Time) bool {
	return validUpdateProcess(p, c) && freshStateUpdateProof(p.Proof, *p.State, at) && managedUpdateMetricsQualified(p.Proof, c)
}

func matchingUpdateQuiescence(p ManagedUpdateProcess) bool {
	q := p.Quiescence
	if p.Intent == nil || q == nil || q.InstanceID != p.Intent.InstanceID || q.OwnershipTokenHash != p.Intent.OwnershipTokenHash || q.ObservedAt.IsZero() {
		return false
	}
	if p.State == nil {
		return q.PID == 0 && q.Incarnation == ""
	}
	return q.PID == p.State.PID && q.Incarnation == p.State.Incarnation && !q.ObservedAt.Before(p.State.StartedAt)
}

func freshUpdateQuiescence(p ManagedUpdateProcess, at time.Time) bool {
	return matchingUpdateQuiescence(p) && p.Quiescence.NativeAbsent && p.Quiescence.ProcessesAbsent && p.Quiescence.ListenerAbsent && !p.Quiescence.ObservedAt.After(at) && at.Sub(p.Quiescence.ObservedAt) <= managedUpdateProofMaxAge
}
