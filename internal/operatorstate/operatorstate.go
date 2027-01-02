// Package operatorstate owns the mutable operator-state document.
//
// The document is intentionally written through a merge-patch boundary. A
// caller only names the decisions it owns, while fields introduced by a newer
// schema or another writer remain opaque and survive the round trip.
package operatorstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go"
	capacityengine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

const (
	SchemaPath                    = ".vrooli/schemas/operator-state.schema.json"
	StateFile                     = "operator-state.json"
	hostWorkloadPostureVrooliOnly = "vrooli_only"
	HostWorkloadPostureWholeHost  = "whole_host"
	capacityPostureBalanced       = "balanced"
	capacityPostureResponsive     = "responsive"
	capacityPostureThroughput     = "throughput"
	capacityPostureMinimal        = "minimal"
	trustPosturePersonal          = "personal"
	trustPostureShared            = "shared"
	trustPostureHosted            = "hosted"
	updateControlObserve          = "observe"
	updateControlGuard            = "guard"
	updateControlOwn              = "own"
	AccelPreferenceAuto           = "auto"
	AccelPreferencePreferGPU      = "prefer_gpu"
	AccelPreferenceForceCPU       = "force_cpu"
)

// ScenarioChoice is how a person wants one app to run.
type ScenarioChoice struct {
	Mode Mode `json:"mode,omitempty"`
}

type EnabledChoice struct {
	Enabled  *bool           `json:"enabled,omitempty"`
	Capacity *CapacityChoice `json:"capacity,omitempty"`
	// Source selects a resource's explicitly declared acquisition source. It is
	// empty unless that resource exposes a source choice; it never implies opt-in.
	Source *ResourceSourceChoice `json:"source,omitempty"`
}

// Resource source modes are persisted in the operator configuration.
const (
	ResourceSourceManaged = "managed"
	ResourceSourceHost    = "host"
)

type ResourceSourceChoice struct {
	Mode       string `json:"mode"`
	Executable string `json:"executable,omitempty"`
	Version    string `json:"version,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
}

type CapacityChoice struct {
	Rung             string         `json:"rung,omitempty"`
	Tunables         map[string]any `json:"tunables,omitempty"`
	GPUIndex         *int           `json:"gpu_index,omitempty"`
	Priority         string         `json:"priority,omitempty"`
	YieldWhenIdle    *bool          `json:"yield_when_idle,omitempty"`
	IdleGraceSeconds *int           `json:"idle_grace_seconds,omitempty"`
}

type CapacitySettings struct {
	TransientHeadroomReserveBytes *int64 `json:"transient_headroom_reserve_bytes,omitempty"`
}

// ValidateCapacityChoices keeps manifest-backed capacity validation beside
// the operator-state write authority. Scenario clients should not import the
// capacity engine merely to validate this document's fields.
func ValidateCapacityChoices(repoRoot string, doc Document) error {
	manifests, err := capacityengine.LoadDeclaredResources(repoRoot)
	if err != nil {
		return err
	}
	return capacityengine.ValidateResourceCapacityChoices(manifests, doc.CapacityChoices())
}

// CapacityChoices projects the per-resource choices capacity reads: enabled,
// rung, tunables, priority and GPU. Fit, admission sizing and the footprint
// identity all read this one projection.
func (d Document) CapacityChoices() map[string]capacityengine.FitResourceChoice {
	choices := make(map[string]capacityengine.FitResourceChoice, len(d.Resources))
	for name, resource := range d.Resources {
		choice := capacityengine.FitResourceChoice{Enabled: resource.Enabled}
		if resource.Capacity != nil {
			choice.Rung, choice.Tunables = resource.Capacity.Rung, resource.Capacity.Tunables
			choice.Priority, choice.GPUIndex = resource.Capacity.Priority, resource.Capacity.GPUIndex
		}
		choices[name] = choice
	}
	return choices
}

// CapacityChoicesLoader reads the operator's effective document and projects
// its capacity choices. Capacity takes it as a loader because it cannot import
// this package; sizing calls it only when a footprint depends on a tunable.
func CapacityChoicesLoader(repoRoot, logicalHome string) func(context.Context) (map[string]capacityengine.FitResourceChoice, error) {
	return func(ctx context.Context) (map[string]capacityengine.FitResourceChoice, error) {
		doc, err := New(ConfigForOperator(repoRoot, logicalHome)).Effective(ctx)
		if err != nil {
			return nil, err
		}
		return doc.CapacityChoices(), nil
	}
}

type OptInChoice struct {
	OptedIn *bool          `json:"opted_in,omitempty"`
	Config  map[string]any `json:"config,omitempty"`
}

type Completion struct {
	SelectionDigest string `json:"selection_digest"`
	AppliedAt       string `json:"applied_at"`
}

// Handoff is a non-secret, target-bound onboarding continuation. It has
// an owner-issued identity and explicit fences for the cloud deployment that
// created it.
type Handoff struct {
	ID                   string           `json:"id"`
	RequestKey           string           `json:"request_key,omitempty"`
	DeploymentID         string           `json:"deployment_id"`
	Target               string           `json:"target"`
	MachineID            string           `json:"machine_id"`
	NodeID               string           `json:"node_id"`
	NodeKind             string           `json:"node_kind,omitempty"`
	EnrollmentGeneration uint64           `json:"enrollment_generation"`
	DesiredRevision      uint64           `json:"desired_revision"`
	ActorScope           string           `json:"actor_scope"`
	SelectionDigest      string           `json:"selection_digest"`
	ClosureDigest        string           `json:"closure_digest,omitempty"`
	Missing              []string         `json:"missing,omitempty"`
	Selection            HandoffSelection `json:"selection"`
	State                string           `json:"state"`
	CreatedAt            string           `json:"created_at"`
	UpdatedAt            string           `json:"updated_at"`
}

// HandoffSelection mirrors setup/v1 Selection without making the foundational
// operator-state package depend on generated protobuf code.
type HandoffSelection struct {
	SchemaVersion     string            `json:"schema_version"`
	Scenarios         []string          `json:"scenarios,omitempty"`
	OptionalResources []string          `json:"optional_resources,omitempty"`
	HostTools         []string          `json:"host_tools,omitempty"`
	HostSafeguards    []string          `json:"host_safeguards,omitempty"`
	OperatingMode     map[string]string `json:"operating_mode,omitempty"`
}

// NotificationsChoice names the person the host's notifications go to.
// notification-hub reads it at event intake; a host with no recipient records
// every incident notification as unroutable with this setting named.
type NotificationsChoice struct {
	Recipient string `json:"recipient,omitempty"`
}

// Document is the typed projection of operator-state.json. RawFields holds
// fields not yet understood by this binary. Their JSON bytes are retained so
// a patch from this version cannot erase a field owned by a newer version.
type Document struct {
	Schema              string `json:"$schema,omitempty"`
	Version             string `json:"version"`
	UpdatedAt           string `json:"updated_at"`
	TrustPosture        string `json:"trust_posture,omitempty"`
	HostWorkloadPosture string `json:"host_workload_posture,omitempty"`
	CapacityPosture     string `json:"capacity_posture,omitempty"`
	AccelPreference     string `json:"accel_preference,omitempty"`
	UpdateControl       string `json:"update_control,omitempty"`
	// Scenarios is stored as apps, a section older programs do not know and so
	// leave alone. Its presence, even empty, says that modes are in use here.
	Scenarios          map[string]ScenarioChoice  `json:"apps,omitzero"`
	ModesMove          *ModesMove                 `json:"modes_move,omitempty"`
	Resources          map[string]EnabledChoice   `json:"resources,omitempty"`
	Jobs               map[string]ClockJob        `json:"jobs,omitempty"`
	Capacity           *CapacitySettings          `json:"capacity,omitempty"`
	HostTools          map[string]OptInChoice     `json:"host_tools,omitempty"`
	HostSafeguards     map[string]OptInChoice     `json:"host_safeguards,omitempty"`
	Notifications      *NotificationsChoice       `json:"notifications,omitempty"`
	Completion         *Completion                `json:"completion,omitempty"`
	Handoffs           map[string]Handoff         `json:"handoffs,omitempty"`
	PermissionReceipts map[string]MutationReceipt `json:"permission_receipts,omitempty"`
	RawFields          map[string]json.RawMessage `json:"-"`
}

func (d Document) EffectiveAccelPreference() string {
	switch d.AccelPreference {
	case AccelPreferenceAuto, AccelPreferencePreferGPU, AccelPreferenceForceCPU:
		return d.AccelPreference
	}
	if d.CapacityPosture == capacityPostureMinimal {
		return AccelPreferenceForceCPU
	}
	return AccelPreferenceAuto
}

func (d Document) EffectiveUpdateControl() string {
	switch d.UpdateControl {
	case updateControlObserve, updateControlGuard, updateControlOwn:
		return d.UpdateControl
	default:
		return updateControlObserve
	}
}

// ConfigForOperator binds state to the invoking operator's logical home on
// platforms where setup may run under a different process identity.
func ConfigForOperator(repoRoot, logicalHome string) Config {
	cfg := Config{RepoRoot: repoRoot}
	platform := hostreqspec.Platform(hostreqspec.CurrentPlatform())
	if platform == hostreqspec.PlatformMacOS || platform == hostreqspec.PlatformWindows {
		cfg.LogicalOperatorHome = logicalHome
	}
	return cfg
}

type Config struct {
	// LogicalOperatorHome binds broker calls to the original operator namespace.
	LogicalOperatorHome string
	RepoRoot            string
	StorageRoot         string
	StateRoot           string
	SchemaPath          string
	Roots               *filerouting.RoutedRoots
	// StatePath is reserved for isolated tests and embedded callers that own
	// their storage seam. Production callers should provide Roots or let this
	// package resolve the contract-routed onboarding state namespace.
	StatePath func(context.Context) (string, error)
	Now       func() time.Time
	// MayMove replaces, for isolated tests, the rule that only the installed
	// control plane moves older settings to this version's.
	MayMove func() (bool, error)
}

type DocumentValidator func(Document) error

type Service struct {
	cfg  Config
	lock *sync.Mutex
}

var locks sync.Map

var ErrRevisionConflict = errors.New("operator state revision conflict")

func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	key := filepath.Clean(strings.TrimSpace(cfg.RepoRoot))
	if key == "." || key == "" {
		key = filepath.Clean(strings.TrimSpace(cfg.StorageRoot))
	}
	if key == "." || key == "" {
		key = "operator-state-default"
	}
	actual, _ := locks.LoadOrStore(key, &sync.Mutex{})
	return &Service{cfg: cfg, lock: actual.(*sync.Mutex)}
}

func (s *Service) Path(ctx context.Context) (string, error) {
	if s == nil {
		return "", errors.New("operator state service is nil")
	}
	if s.cfg.StatePath != nil && s.cfg.Roots == nil {
		return s.cfg.StatePath(ctx)
	}
	if s.cfg.Roots != nil {
		root, err := s.cfg.Roots.Pick(ctx, storage.ClassState)
		if err != nil {
			return "", err
		}
		return filepath.Join(root, StateFile), nil
	}
	if root := strings.TrimSpace(s.cfg.StateRoot); root != "" {
		return filepath.Join(root, StateFile), nil
	}
	if root := strings.TrimSpace(s.cfg.StorageRoot); root != "" {
		return filepath.Join(root, StateFile), nil
	}
	// Under go test the shared resolver refuses the operator's live storage, so
	// a test with only a temporary RepoRoot (which keys the writer lock but does
	// not place the document) fails instead of seeding the real file.
	// Under sudo HOME is root's. The choices are still the person's.
	resolverConfig := storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto, UserHomeDir: config.HomeDir}
	if home := s.cfg.LogicalOperatorHome; home != "" {
		if !filepath.IsAbs(home) || filepath.Clean(home) != home {
			return "", errors.New("operator state requires a canonical logical operator home")
		}
		resolverConfig.UserHomeDir = func() (string, error) { return home, nil }
		// Machine supervisor environment cannot redirect original operator state.
		resolverConfig.EnvGet = func(string) string { return "" }
	}
	resolver, err := storage.NewResolver(resolverConfig)
	if err != nil {
		return "", fmt.Errorf("create operator-state storage resolver: %w", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		return "", fmt.Errorf("resolve operator-state storage: %w", err)
	}
	return filepath.Join(paths.StateDir, StateFile), nil
}

func SchemaDir() string { return filepath.Dir(SchemaPath) }

func (s *Service) Load(ctx context.Context) (Document, error) {
	path, err := s.Path(ctx)
	if err != nil {
		return Document{}, err
	}
	if s.nativePrivateStorage() {
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return Default(), nil
		} else if statErr != nil {
			return Document{}, statErr
		}
	}
	if err := s.lockContext(ctx); err != nil {
		return Document{}, err
	}
	defer s.lock.Unlock()
	release, err := s.acquireStateFileLock(ctx, path)
	if err != nil {
		return Document{}, err
	}
	defer release()
	return s.loadLocked(path)
}

func (s *Service) Apply(ctx context.Context, patch []byte) (Document, error) {
	return s.applyAtRevision(ctx, "", patch, nil)
}

// ApplyAtRevision applies a field-scoped patch only when the durable document
// still has expectedRevision. The check and write share the same process and
// native file lock, so a stale caller cannot erase a newer choice.
func (s *Service) ApplyAtRevision(ctx context.Context, expectedRevision string, patch []byte) (Document, error) {
	return s.applyAtRevision(ctx, expectedRevision, patch, nil)
}

// ApplyValidated performs the read/merge/validate/write sequence while the
// path lock is held. Callers can add domain validation without creating a
// second, racy read-modify-write sequence.
func (s *Service) ApplyValidated(ctx context.Context, patch []byte, validate DocumentValidator) (Document, error) {
	return s.applyAtRevision(ctx, "", patch, validate)
}

// ApplyAtRevisionValidated combines optimistic concurrency with the domain
// validator while keeping the read/merge/validate/write sequence atomic.
func (s *Service) ApplyAtRevisionValidated(ctx context.Context, expectedRevision string, patch []byte, validate DocumentValidator) (Document, error) {
	return s.applyAtRevision(ctx, expectedRevision, patch, validate)
}

func (s *Service) applyAtRevision(ctx context.Context, expectedRevision string, patch []byte, validate DocumentValidator) (Document, error) {
	next, _, _, err := s.applyAtRevisionWithReceipt(ctx, expectedRevision, patch, validate, nil)
	return next, err
}

func nextRevisionTimestamp(previous string, now time.Time) time.Time {
	next := now.UTC()
	if prior, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(previous)); err == nil && !next.After(prior) {
		return prior.Add(time.Nanosecond)
	}
	return next
}

func (s *Service) lockContext(ctx context.Context) error {
	for !s.lock.TryLock() {
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func acquireStateFileLock(ctx context.Context, path string) (func(), error) {
	if _, err := config.EnsureOwnedDirMode(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("prepare operator state lock directory: %w", err)
	}
	lockPath := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".lock")
	release, err := platform.AcquireFileLockContext(ctx, lockPath)
	if err != nil {
		return nil, fmt.Errorf("lock operator state: %w", err)
	}
	if err := config.ChownToInvokingUser(lockPath); err != nil {
		release()
		return nil, fmt.Errorf("lock operator state: %w", err)
	}
	return release, nil
}

// Revision returns the durable optimistic-concurrency token for a document.
// UpdatedAt is the normal token; the version fallback keeps an untouched
// historical document addressable before its first write.
func Revision(doc Document) string {
	if value := strings.TrimSpace(doc.UpdatedAt); value != "" {
		return value
	}
	return strings.TrimSpace(doc.Version)
}

func (s *Service) MarkApplied(ctx context.Context, selectionDigest string, at time.Time) (Document, error) {
	if at.IsZero() {
		at = s.cfg.Now()
	}
	patch, err := json.Marshal(map[string]any{
		"completion": map[string]any{
			"selection_digest": selectionDigest,
			"applied_at":       at.UTC().Format(time.RFC3339),
		},
	})
	if err != nil {
		return Document{}, err
	}
	return s.Apply(ctx, patch)
}

// Effective returns the current operator choices. Manifest defaults are
// resolved by the catalog consumers; this method is the single read boundary
// for the durable override values.
func (s *Service) Effective(ctx context.Context) (Document, error) { return s.Load(ctx) }

func (s *Service) loadLocked(path string) (Document, error) {
	data, err := s.readStateFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Document{}, fmt.Errorf("read operator state: %w", err)
	}
	return decodeStoredDocument(data)
}

func decodeStoredDocument(data []byte) (Document, error) {
	var doc Document
	if err := unmarshalDocument(data, &doc); err != nil {
		return Document{}, fmt.Errorf("decode operator state: %w", err)
	}
	if strings.TrimSpace(doc.Version) == "" {
		return Document{}, errors.New("operator state version is required")
	}
	if strings.TrimSpace(doc.UpdatedAt) != "" {
		if _, err := time.Parse(time.RFC3339, doc.UpdatedAt); err != nil {
			return Document{}, fmt.Errorf("operator state updated_at must be RFC3339: %w", err)
		}
	}
	if doc.CapacityPosture == "" {
		doc.CapacityPosture = capacityPostureBalanced
	}
	if err := doc.readOlderSettings(data); err != nil {
		return Document{}, err
	}
	return doc, nil
}

func Default() Document {
	return Document{
		Schema: SchemaPath, Version: documentVersion,
		HostWorkloadPosture: hostWorkloadPostureVrooliOnly,
		CapacityPosture:     capacityPostureBalanced,
		Scenarios:           map[string]ScenarioChoice{}, Resources: map[string]EnabledChoice{},
		HostTools: map[string]OptInChoice{}, HostSafeguards: map[string]OptInChoice{},
		Handoffs:  map[string]Handoff{},
		RawFields: map[string]json.RawMessage{},
	}
}

const (
	appsField      = "apps"
	modesMoveField = "modes_move"
	// Older programs still write these. They are read as OlderSettings, and
	// never stored again.
	olderCoreField      = "core"
	olderScenariosField = repocontractmeta.ScenarioDir
)

var knownFields = map[string]bool{
	"$schema": true, "version": true, "updated_at": true, "trust_posture": true, "host_workload_posture": true, "capacity_posture": true, "accel_preference": true,
	"update_control": true,
	appsField:        true, modesMoveField: true, "resources": true, "capacity": true,
	"host_tools": true, "host_safeguards": true, "completion": true, "handoffs": true,
	"permission_receipts": true, "jobs": true, "notifications": true,
}

func unmarshalDocument(data []byte, doc *Document) error {
	type plain Document
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	raw := make(map[string]json.RawMessage)
	for key, value := range fields {
		if !knownFields[key] && key != olderCoreField && key != olderScenariosField {
			raw[key] = append(json.RawMessage(nil), value...)
		}
	}
	*doc = Document(decoded)
	if doc.HostWorkloadPosture == "" {
		doc.HostWorkloadPosture = hostWorkloadPostureVrooliOnly
	}
	doc.RawFields = raw
	return nil
}

func marshalDocument(doc Document) ([]byte, error) {
	type plain Document
	copyDoc := plain(doc)
	copyDoc.RawFields = nil
	data, err := json.Marshal(copyDoc)
	if err != nil {
		return nil, err
	}
	if len(doc.RawFields) == 0 {
		return data, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for key, value := range doc.RawFields {
		if _, owned := knownFields[key]; !owned {
			fields[key] = value
		}
	}
	return json.Marshal(fields)
}

func mergePatch(document, patch []byte) ([]byte, error) {
	var target any
	var patchValue any
	if err := json.Unmarshal(document, &target); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(patch, &patchValue); err != nil {
		return nil, err
	}
	merged := applyMerge(target, patchValue)
	return json.Marshal(merged)
}

func applyMerge(target, patch any) any {
	patchObject, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	targetObject, _ := target.(map[string]any)
	if targetObject == nil {
		targetObject = map[string]any{}
	}
	for key, value := range patchObject {
		if value == nil {
			delete(targetObject, key)
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			targetObject[key] = applyMerge(targetObject[key], nested)
			continue
		}
		targetObject[key] = value
	}
	return targetObject
}

func (s *Service) validate(doc Document) error {
	if doc.TrustPosture != "" && doc.TrustPosture != trustPosturePersonal && doc.TrustPosture != trustPostureShared && doc.TrustPosture != trustPostureHosted {
		return errors.New("operator state validation failed at /trust_posture: must be personal, shared, or hosted")
	}
	if doc.HostWorkloadPosture != "" && doc.HostWorkloadPosture != HostWorkloadPostureWholeHost && doc.HostWorkloadPosture != hostWorkloadPostureVrooliOnly {
		return errors.New("operator state validation failed at /host_workload_posture: must be whole_host or vrooli_only")
	}
	if doc.CapacityPosture != "" && doc.CapacityPosture != capacityPostureResponsive && doc.CapacityPosture != capacityPostureBalanced && doc.CapacityPosture != capacityPostureThroughput && doc.CapacityPosture != capacityPostureMinimal {
		return errors.New("operator state validation failed at /capacity_posture: must be responsive, balanced, throughput, or minimal")
	}
	if doc.AccelPreference != "" && doc.AccelPreference != AccelPreferenceAuto && doc.AccelPreference != AccelPreferencePreferGPU && doc.AccelPreference != AccelPreferenceForceCPU {
		return errors.New("operator state validation failed at /accel_preference: must be auto, prefer_gpu, or force_cpu")
	}
	for app, choice := range doc.Scenarios {
		if choice.Mode == "" {
			continue
		}
		if _, err := ParseMode(string(choice.Mode)); err != nil {
			return fmt.Errorf("operator state validation failed at /apps/%s/mode: %w", app, err)
		}
	}
	if err := validateClockJobs(doc.Jobs); err != nil {
		return fmt.Errorf("operator state validation failed at /jobs: %w", err)
	}
	schemaPath := strings.TrimSpace(s.cfg.SchemaPath)
	if schemaPath == "" && strings.TrimSpace(s.cfg.RepoRoot) != "" {
		schemaPath = filepath.Join(s.cfg.RepoRoot, SchemaPath)
	}
	if schemaPath == "" {
		return validateRequired(doc)
	}
	schemaBytes, err := os.ReadFile(schemaPath)
	if errors.Is(err, os.ErrNotExist) {
		return validateRequired(doc)
	}
	if err != nil {
		return fmt.Errorf("read operator state schema: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	if common, readErr := os.ReadFile(filepath.Join(filepath.Dir(schemaPath), "common.schema.json")); readErr == nil {
		if err := compiler.AddResource("common.schema.json", bytes.NewReader(common)); err != nil {
			return fmt.Errorf("compile operator state schema dependency: %w", err)
		}
		if err := compiler.AddResource("https://vrooli.com/schemas/common.schema.json", bytes.NewReader(common)); err != nil {
			return fmt.Errorf("compile operator state schema dependency: %w", err)
		}
	}
	if err := compiler.AddResource(filepath.Base(schemaPath), bytes.NewReader(schemaBytes)); err != nil {
		return fmt.Errorf("compile operator state schema: %w", err)
	}
	schema, err := compiler.Compile(filepath.Base(schemaPath))
	if err != nil {
		return fmt.Errorf("compile operator state schema: %w", err)
	}
	// Validate the fields owned by this version. RawFields are deliberately
	// excluded: they are future schema fields and must survive this writer.
	owned, err := marshalDocument(Document{Schema: doc.Schema, Version: doc.Version, UpdatedAt: doc.UpdatedAt, TrustPosture: doc.TrustPosture, HostWorkloadPosture: doc.HostWorkloadPosture, Scenarios: doc.Scenarios, ModesMove: doc.ModesMove, Jobs: doc.Jobs, Resources: doc.Resources, HostTools: doc.HostTools, HostSafeguards: doc.HostSafeguards, Completion: doc.Completion, Handoffs: doc.Handoffs})
	if err != nil {
		return err
	}
	if err := schema.Validate(mustJSON(owned)); err != nil {
		return fmt.Errorf("operator state validation failed: %w", err)
	}
	return nil
}

func validateRequired(doc Document) error {
	if strings.TrimSpace(doc.Version) == "" {
		return errors.New("operator state validation failed at /version: is required")
	}
	if _, err := time.Parse(time.RFC3339, doc.UpdatedAt); err != nil {
		return fmt.Errorf("operator state validation failed at /updated_at: %v", err)
	}
	return nil
}

func mustJSON(data []byte) any {
	var value any
	_ = json.Unmarshal(data, &value)
	return value
}

// WithTestMode is a small convenience for callers that use api-core's routed
// file roots. It keeps the service's write accounting explicit at the seam.
func WithTestMode(ctx context.Context) context.Context { return database.WithTestMode(ctx) }

func (s *Service) writeStateFile(path string, data []byte) error {
	if s.nativePrivateStorage() {
		return s.writeNativeStateFile(path, data)
	}
	if err := storage.WriteFileAtomic(path, data, storage.SecretFilePerm); err != nil {
		return err
	}
	return config.ChownToInvokingUser(path)
}
