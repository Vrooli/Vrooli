package cliinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/tuning"
)

// NewUninstallService builds the safe orchestration layer around an injected
// remover. It does not construct or retain any production deletion primitive.
func NewUninstallService(root, home string, remover Remover, verify BoundBreakGlassVerifier) (Uninstaller, error) {
	if remover == nil {
		return nil, errors.New("uninstall: remover is required")
	}
	service, err := constructUninstallService(root, home, remover, verify)
	if err != nil {
		return nil, err
	}
	return service, nil
}

// UninstallPlanner is the read-only planning and confirmation seam. It can
// resolve a frozen removal plan and recheck it, but it has no removal method and
// never constructs a production remover.
type UninstallPlanner interface {
	Plan(UninstallRequest) (UninstallPlan, error)
	Preview(UninstallRequest) (UninstallPlan, error)
	Recheck(UninstallRequest) (UninstallPlan, error)
}

type uninstallPlanner struct {
	service *uninstallService
}

func (p uninstallPlanner) Plan(request UninstallRequest) (UninstallPlan, error) {
	return p.service.Plan(request)
}

func (p uninstallPlanner) Preview(request UninstallRequest) (UninstallPlan, error) {
	return p.service.Preview(request)
}

func (p uninstallPlanner) Recheck(request UninstallRequest) (UninstallPlan, error) {
	return p.service.Recheck(request)
}

// NewUninstallPlanner builds the safe planning layer without any deletion
// primitive. It is the path used by a user interface that prepares a guarded
// terminal command and never applies it itself.
func NewUninstallPlanner(root, home string) (UninstallPlanner, error) {
	service, err := constructUninstallService(root, home, nil, nil)
	if err != nil {
		return nil, err
	}
	return uninstallPlanner{service: service}, nil
}

// ManagedUninstaller is the owner-facing Cepheus seam. Planning stays
// read-only; ApplyApproved is the only mutation and requires explicit
// irreversible approval bound to one reviewed frozen plan. The terminal Apply
// method still requires break-glass and is unavailable on this interface.
type ManagedUninstaller interface {
	UninstallPlanner
	ApplyApproved(UninstallRequest) (RemovalReceipt, error)
	Verify(UninstallRequest) (UninstallVerification, error)
	IncompletePlan() (UninstallPlan, bool, error)
	ReviewVersion(plan UninstallPlan) string
}

// NewManagedUninstaller builds the managed removal path with the same frozen
// plan owner and remover as the CLI. It injects no terminal break-glass
// verifier; Apply remains refused and only ApplyApproved can remove after an
// explicit approval bound to ReviewVersion. Callers must enforce the
// onboarding authorization boundary (verified independent human, never an
// agent) before reaching this seam.
func NewManagedUninstaller(root, home string, remover Remover) (ManagedUninstaller, error) {
	if remover == nil {
		return nil, errors.New("uninstall: remover is required")
	}
	service, err := constructUninstallService(root, home, remover, nil)
	if err != nil {
		return nil, err
	}
	return service, nil
}

func constructUninstallService(root, home string, remover Remover, verify BoundBreakGlassVerifier) (*uninstallService, error) {
	if strings.TrimSpace(home) == "" {
		return nil, errors.New("uninstall: home is required")
	}
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "" || root == "." {
		return nil, errors.New("uninstall: repository root is required")
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return nil, fmt.Errorf("uninstall: load repository contract: %w", err)
	}
	state, err := contract.RuntimeHomeEntry(home, repocontract.HomeKeyState)
	if err != nil {
		return nil, fmt.Errorf("uninstall: resolve state directory: %w", err)
	}
	protected, err := customerWorkPaths(contract, home)
	if err != nil {
		return nil, fmt.Errorf("uninstall: resolve customer work folders: %w", err)
	}
	service := &uninstallService{
		root:      filepath.Clean(root),
		home:      filepath.Clean(home),
		planDir:   filepath.Join(state.AbsPath, "uninstall-plans"),
		remover:   remover,
		verify:    verify,
		hostname:  os.Hostname,
		now:       time.Now,
		protected: protected,
	}
	return service, nil
}

// customerWorkKeys names the runtime-home entries that hold what a person
// made, saved, or needs to open their copies. Keep-data preserves them.
var customerWorkKeys = []string{
	repocontract.HomeKeyApps,
	repocontract.HomeKeyData,
	repocontract.HomeKeyBackups,
	repocontract.HomeKeyPlans,
	repocontract.HomeKeyPlanArtifacts,
	repocontract.HomeKeyPortfolio,
	repocontract.HomeKeyResearch,
	repocontract.HomeKeyEvidence,
	repocontract.HomeKeyConfig,
	repocontract.HomeKeySecrets,
	repocontract.HomeKeySecretsEnc,
	repocontract.HomeKeySecretsKey,
}

func customerWorkPaths(contract *repocontract.Contract, home string) ([]string, error) {
	entries, err := contract.RuntimeHomeEntries(home)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(customerWorkKeys))
	for _, key := range customerWorkKeys {
		wanted[key] = true
	}
	paths := make([]string, 0, len(customerWorkKeys))
	for _, entry := range entries {
		if wanted[entry.Key] {
			paths = append(paths, filepath.Clean(entry.AbsPath))
		}
	}
	return paths, nil
}

func InstallRecordPath(home string) (string, error) {
	state, err := repocontract.RuntimeHomeEntryPath(filepath.Clean(home), repocontract.HomeKeyState)
	if err != nil {
		return "", fmt.Errorf("resolve uninstall record directory: %w", err)
	}
	return filepath.Join(state, "install-record.json"), nil
}

func uninstallPlanPathIn(planDir, id string) (string, error) {
	planDir = filepath.Clean(strings.TrimSpace(planDir))
	if planDir == "" || planDir == "." {
		return "", errors.New("resolve uninstall plan directory: plan directory is required")
	}
	if !isPlanID(id) {
		return "", fmt.Errorf("invalid uninstall plan id %q", id)
	}
	return filepath.Join(planDir, id+".json"), nil
}

func (s *uninstallService) planPath(id string) (string, error) {
	return uninstallPlanPathIn(s.planDir, id)
}

func LoadInstallRecord(home string) (InstallRecord, error) {
	path, err := InstallRecordPath(home)
	if err != nil {
		return InstallRecord{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyInstallRecord(home), nil
	}
	if err != nil {
		return InstallRecord{}, fmt.Errorf("read install record %s: %w", path, err)
	}
	var record InstallRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return InstallRecord{}, fmt.Errorf("decode install record %s: %w", path, err)
	}

	record = normalizeRecord(record)
	if err := validateRecord(record, home); err != nil {
		return InstallRecord{}, err
	}
	return record, nil
}

func WriteInstallRecord(home string, record InstallRecord) error {
	release, err := lockInstallRecord(context.Background(), home)
	if err != nil {
		return err
	}
	defer release()
	return writeInstallRecordLocked(home, record)
}

// lockInstallRecord covers the whole read/merge/write transaction. Binary and
// unit locks protect their own subjects, not this shared ownership inventory.
func lockInstallRecord(ctx context.Context, home string) (func(), error) {
	path, err := InstallRecordPath(home)
	if err != nil {
		return nil, err
	}
	return artifactlock.AcquireWithPathContext(ctx, "install-record:"+path, func(string) (string, error) { return path + ".lock", nil })
}

func updateInstallRecord(ctx context.Context, home string, edit func(*InstallRecord) (bool, error)) error {
	release, err := lockInstallRecord(ctx, home)
	if err != nil {
		return err
	}
	defer release()
	record, err := LoadInstallRecord(home)
	if err != nil {
		return err
	}
	changed, err := edit(&record)
	if err != nil || !changed {
		return err
	}
	record.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return writeInstallRecordLocked(home, record)
}

// writeInstallRecordLocked requires the shared inventory lock. Whole-record
// replacement is separate from the merge APIs used by concurrent installers.
func writeInstallRecordLocked(home string, record InstallRecord) error {
	record = normalizeRecord(record)
	if err := validateRecord(record, home); err != nil {
		return err
	}
	path, err := InstallRecordPath(home)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode install record: %w", err)
	}
	return config.WriteOwnedFileDurable(path, append(data, '\n'), tuning.PermSecret)
}

// RecordInstallEntries merges explicit artifacts into the durable record. It
// never scans the host for possible Vrooli paths; callers must name what they
// created. That property is what makes an unrecorded install produce an empty
// uninstall plan instead of an unsafe guess.
func RecordInstallEntries(home string, entries ...InstallEntry) error {
	return recordInstallEntries(context.Background(), home, entries...)
}

// ForgetInstallEntriesUnder removes runtime-scope ownership entries whose path
// is one of the named roots or beneath them. A specialized owner uses it after
// verifying and removing exact artifacts it recorded, so the inventory does
// not retain stale claims about paths that no longer exist.
func ForgetInstallEntriesUnder(home string, roots ...string) error {
	cleaned := make([]string, 0, len(roots))
	for _, root := range roots {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "" || root == "." || !filepath.IsAbs(root) {
			return fmt.Errorf("forget install entries: roots must be absolute: %q", root)
		}
		cleaned = append(cleaned, root)
	}
	if len(cleaned) == 0 {
		return errors.New("forget install entries: at least one root is required")
	}
	return updateInstallRecord(context.Background(), home, func(record *InstallRecord) (bool, error) {
		kept := make([]InstallEntry, 0, len(record.Entries))
		changed := false
		for _, entry := range record.Entries {
			if entry.Scope == ScopeRuntime && overlapsAny(entry.Path, cleaned) {
				changed = true
				continue
			}
			kept = append(kept, entry)
		}
		record.Entries = kept
		return changed, nil
	})
}

func recordInstallEntries(ctx context.Context, home string, entries ...InstallEntry) error {
	return updateInstallRecord(ctx, home, func(record *InstallRecord) (bool, error) {
		// The snapshot is already normalized and validated under the inventory
		// lock. An exact subset needs no durable rewrite. Any discrepancy still
		// goes through the normal merge and validation path.
		missing := make(map[InstallEntry]struct{}, len(entries))
		for _, entry := range entries {
			missing[entry] = struct{}{}
		}
		for _, entry := range record.Entries {
			delete(missing, entry)
			if len(missing) == 0 {
				return false, nil
			}
		}
		record.Entries = append(record.Entries, entries...)
		return len(entries) > 0, nil
	})
}

// RecordToolArtifacts is the single recording seam used by fetched and
// language-specific tool installers. Keeping the write here prevents each
// handler from growing its own ledger semantics while still allowing the
// handler to name the exact paths it created.
func RecordToolArtifacts(home string, entries ...InstallEntry) error {
	if len(entries) == 0 {
		return errors.New("record tool artifacts: at least one artifact is required")
	}
	return RecordInstallEntries(home, entries...)
}

// RecordContainerRuntime records a selected container-runtime provider in
// the durable ledger. It is intentionally metadata rather than an install
// entry, so uninstall cannot mistake a provider label or endpoint for a path
// or a command to remove.
func RecordContainerRuntime(home, provider, endpoint, node string, before ObservedBefore, action InstallAction) error {
	provider = strings.TrimSpace(provider)
	endpoint = strings.TrimSpace(endpoint)
	if provider == "" || endpoint == "" {
		return errors.New("record container runtime: provider and endpoint are required")
	}
	if before != ObservedPresent && before != ObservedAbsent && before != ObservedUnknown {
		return fmt.Errorf("record container runtime: invalid observed-before state %q", before)
	}
	if action != ActionInstalled && action != ActionAdopted && action != ActionUpgraded && action != ActionNoOp {
		return fmt.Errorf("record container runtime: invalid action %q", action)
	}
	entry := RuntimeProviderProvenance{
		Capability: "container-runtime", Provider: provider, Endpoint: endpoint,
		ObservedBefore: before, Action: action, OwningNode: strings.TrimSpace(node),
		RecordedAt: time.Now().UTC().Format(time.RFC3339), Attributable: before != ObservedUnknown,
	}
	return updateInstallRecord(context.Background(), home, func(record *InstallRecord) (bool, error) {
		for _, existing := range record.RuntimeProviders {
			if existing.Capability == entry.Capability && existing.Provider == entry.Provider && existing.Endpoint == entry.Endpoint {
				return false, nil
			}
		}
		record.RuntimeProviders = append(record.RuntimeProviders, entry)
		return true, nil
	})
}

// RecordPackageInstall is the shared recording helper for every host package
// install path. The caller supplies the state probe captured immediately before
// the command and the observed version after it returns; no uninstall-time
// inference is permitted.
func RecordPackageInstall(home, manager, packageName string, before ObservedBefore, action InstallAction, versionBefore, versionAfter, node string, shared bool) error {
	manager = strings.TrimSpace(manager)
	packageName = strings.TrimSpace(packageName)
	if manager == "" || packageName == "" {
		return errors.New("record package install: package manager and package name are required")
	}
	return RecordInstallEntries(home, InstallEntry{
		Scope: ScopeRuntime,
		Kind:  EntryPackage,
		Path:  packageName,
		Provenance: InstallProvenance{
			PackageManager: manager,
			PackageName:    packageName,
			ObservedBefore: before,
			Action:         action,
			VersionBefore:  strings.TrimSpace(versionBefore),
			VersionAfter:   strings.TrimSpace(versionAfter),
			OwningNode:     strings.TrimSpace(node),
			Shared:         shared,
			Attributable:   before != ObservedUnknown && action != "",
		},
	})
}

// RecordContainerArtifact records a named Docker artifact without introducing
// a filesystem discovery path. Container artifacts are removed in the
// network, container, volume, image order by the frozen plan.
func RecordContainerArtifact(home string, scope InstallScope, kind InstallEntryKind, name, resource, node string, shared bool) error {
	return RecordContainerArtifactWithProvenance(home, scope, kind, name, resource, node, shared, ObservedAbsent, ActionInstalled)
}

// RecordContainerArtifactWithProvenance records the observation made before a
// container operation.  A pre-existing artifact is recorded as adopted so it
// remains visible in the uninstall plan without becoming removable ownership.
// Unknown observations are deliberately unattributable.
func RecordContainerArtifactWithProvenance(home string, scope InstallScope, kind InstallEntryKind, name, resource, node string, shared bool, before ObservedBefore, action InstallAction) error {
	if !isContainerEntry(kind) || strings.TrimSpace(name) == "" {
		return errors.New("record container artifact: kind and name are required")
	}
	if before != ObservedPresent && before != ObservedAbsent && before != ObservedUnknown {
		return fmt.Errorf("record container artifact: invalid observed-before state %q", before)
	}
	if action != ActionInstalled && action != ActionAdopted && action != ActionUpgraded && action != ActionNoOp {
		return fmt.Errorf("record container artifact: invalid action %q", action)
	}
	return RecordInstallEntries(home, InstallEntry{
		Scope:    scope,
		Kind:     kind,
		Path:     strings.TrimSpace(name),
		Resource: strings.TrimSpace(resource),
		Provenance: InstallProvenance{
			ObservedBefore: before,
			Action:         action,
			OwningNode:     strings.TrimSpace(node),
			Shared:         shared,
			Attributable:   before != ObservedUnknown,
		},
	})
}

// RecordProjectSetup closes a setup transaction by recording the project
// checkout that setup owns and ensuring the durable record exists. Individual
// CLI installers record their exact binary and sidecar at the point of
// creation; this function deliberately does not scan an existing install
// directory and misclassify pre-existing tools as Vrooli-owned.
func RecordProjectSetup(root, home string) error {
	root = filepath.Clean(strings.TrimSpace(root))
	if root == "." || root == "" || !filepath.IsAbs(root) {
		return errors.New("record project setup: absolute project root is required")
	}
	if info, err := os.Stat(root); err != nil {
		return fmt.Errorf("record project setup root %s: %w", root, err)
	} else if !info.IsDir() {
		return fmt.Errorf("record project setup root %s is not a directory", root)
	}
	return RecordInstallEntries(home, InstallEntry{
		Scope:  ScopeRuntime,
		Kind:   EntryDirectory,
		Path:   root,
		Prefix: filepath.Dir(root),
	})
}

// RecordServiceInstall is shared by setup-owned service installers. The path
// remains explicit and the service manager metadata lets the platform remover
// unload it without a second discovery pass.
func RecordServiceInstall(home string, scope InstallScope, path, manager, name, domain string) error {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "." || path == "" {
		return errors.New("record service install: path is required")
	}
	return RecordInstallEntries(home, InstallEntry{
		Scope: scope, Kind: EntryService, Path: path, Prefix: filepath.Dir(path),
		ServiceManager: strings.TrimSpace(manager), ServiceName: strings.TrimSpace(name), ServiceDomain: strings.TrimSpace(domain),
	})
}
