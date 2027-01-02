package storage

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// skippedInventoryDirs are directory names manifest discovery never descends
// into. They hold dependencies, build output, coverage, or VCS objects, none
// of which can contain a canonical owner manifest.
var skippedInventoryDirs = map[string]bool{
	"node_modules": true,
	".pnpm":        true,
	".git":         true,
	"dist":         true,
	"build":        true,
	"coverage":     true,
}

// OwnerKind identifies the repository artifact that owns a storage declaration.
// Keeping this vocabulary in api-core prevents each consumer from inventing a
// slightly different census or retention owner model.
type OwnerKind string

const (
	OwnerScenario     OwnerKind = "scenario"
	OwnerResource     OwnerKind = "resource"
	OwnerTool         OwnerKind = "tool"
	OwnerSafeguard    OwnerKind = "safeguard"
	OwnerPackage      OwnerKind = "package"
	OwnerControlPlane OwnerKind = "control-plane"
	OwnerProject      OwnerKind = "project"
)

// OwnerManifest is the normalized, owner-neutral view of one native manifest.
// The original manifest remains authoritative; this model exists so storage-
// manager, retention, placement, and health consumers read the same shape.
type OwnerManifest struct {
	Kind             OwnerKind                `json:"kind"`
	ID               string                   `json:"id"`
	Platforms        []Platform               `json:"platforms,omitempty"`
	ManifestPath     string                   `json:"manifest_path"`
	StorageDeclared  bool                     `json:"storage_declared"`
	StorageRationale string                   `json:"storage_rationale,omitempty"`
	StorageEntries   []StorageEntry           `json:"storage_entries,omitempty"`
	Retention        []RetentionDeclaration   `json:"retention,omitempty"`
	DurableData      []DurableDataDeclaration `json:"durable_data,omitempty"`
}

// StorageEntry is the common portable storage contract used by all owner
// kinds. Budget and durable data are retained alongside the location because
// those declarations answer different questions and must not be conflated.
type StorageEntry struct {
	Name      string     `json:"name"`
	Platforms []Platform `json:"platforms,omitempty"`
	Rung      Rung       `json:"rung,omitempty"`
	// Path is retained only for explicit pinned/byOS declarations and for the
	// incremental reader during the class migration. Class declarations use
	// Class + Subpath and are expanded by Resolver.
	Path        PortablePath           `json:"path,omitempty"`
	Kind        string                 `json:"kind"`
	Class       Class                  `json:"class,omitempty"`
	Subpath     string                 `json:"subpath,omitempty"`
	Format      string                 `json:"format,omitempty"`
	Regenerable bool                   `json:"regenerable,omitempty"`
	Sensitive   bool                   `json:"sensitive,omitempty"`
	Relocation  *RelocationDeclaration `json:"relocation,omitempty"`
	Reclaim     *ReclaimDeclaration    `json:"reclaim,omitempty"`
	// Reacquisition records a distinct recovery route for data that remains
	// non-regenerable for cleanup policy. It does not authorize deletion or
	// imply that the route is currently available without operator credentials.
	Reacquisition *ReacquisitionDeclaration `json:"reacquisition,omitempty"`
	Budget        *BudgetDeclaration        `json:"budget,omitempty"`
	Rationale     string                    `json:"rationale,omitempty"`
	// AgentRemoval is the owner's explicit answer to whether a coding agent
	// may delete here: allow, ask, or deny. Empty leaves the agent-policy
	// bridge to infer it from Regenerable and Sensitive, which answer a
	// different question (backup and reclaim), so owners set it where the
	// inference is wrong.
	AgentRemoval string `json:"agent_removal,omitempty"`
}

// EffectivePlatforms returns the platforms where an entry has a declared
// location. An entry-level declaration narrows its owner's scope; omitted
// declarations mean all supported platforms.
func EffectivePlatforms(owner OwnerManifest, entry StorageEntry) []Platform {
	if len(entry.Platforms) > 0 {
		return append([]Platform(nil), entry.Platforms...)
	}
	if len(owner.Platforms) > 0 {
		return append([]Platform(nil), owner.Platforms...)
	}
	return []Platform{PlatformLinux, PlatformMacOS, PlatformWindows}
}

type RelocationDeclaration struct {
	Key    string `json:"key,omitempty"`
	Scope  string `json:"scope,omitempty"`
	Config string `json:"config,omitempty"`
}

type ReclaimDeclaration struct {
	// GeneratedFiles names exact files, relative to the owned storage entry,
	// reconstructed by the custom owner beside acquired data. No globs.
	GeneratedFiles []string `json:"generated_files,omitempty"`
	ArtifactNames  []string `json:"artifact_names,omitempty"`
	Command        string   `json:"command,omitempty"`
	Pruner         string   `json:"pruner,omitempty"`
	// Operation is an owner API path (for example "/api/v1/storage/reclaim")
	// that storage-manager POSTs {"dry_run":false} to when a non-regenerable
	// entry stays over budget. Storage-manager never deletes such data itself;
	// this is how its backstop asks the owner to reclaim instead.
	Operation string `json:"operation,omitempty"`
}

// ReacquisitionDeclaration is owner evidence that a durable artifact can be
// reacquired after loss. It is a coverage decision only; cleanup still uses
// the separate reclaim policy and its owner-fenced safeguards.
type ReacquisitionDeclaration struct {
	Command                string `json:"command"`
	Evidence               string `json:"evidence"`
	RequiresAuthorization  bool   `json:"requires_authorization,omitempty"`
	AuthorizationRationale string `json:"authorization_rationale,omitempty"`
}

// BudgetDeclaration is the legacy/storage-surface budget shape. Retention's
// enforcement model is deliberately separate, but inventory must retain both
// forms so migration and parity reports can explain what was found.
type BudgetDeclaration struct {
	MaxAge    string `json:"max_age,omitempty"`
	MaxBytes  string `json:"max_bytes,omitempty"`
	Rationale string `json:"rationale,omitempty"`
}

type RetentionDeclaration struct {
	Name      string          `json:"name"`
	Target    RetentionTarget `json:"target"`
	MaxAge    string          `json:"max_age,omitempty"`
	MaxBytes  string          `json:"max_bytes,omitempty"`
	Pruner    string          `json:"pruner,omitempty"`
	Rationale string          `json:"rationale,omitempty"`
}

type RetentionTarget struct {
	Kind       string `json:"kind"`
	Class      Class  `json:"class,omitempty"`
	Database   string `json:"database,omitempty"`
	Table      string `json:"table,omitempty"`
	TimeColumn string `json:"time_column,omitempty"`
	Path       string `json:"path,omitempty"`
}

type DurableDataDeclaration struct {
	Name        string `json:"name"`
	Base        string `json:"base,omitempty"`
	Path        string `json:"path,omitempty"`
	Regenerable bool   `json:"regenerable"`
	HostOnly    bool   `json:"host_only"`
	Rationale   string `json:"rationale,omitempty"`
}

// InventoryFinding is a typed declaration gap. Findings are data, not errors:
// a fleet inventory should remain useful when one owner is malformed or lacks
// a manifest, while callers can still fail closed for strict validation.
type InventoryFinding struct {
	Code         string    `json:"code"`
	Severity     string    `json:"severity"`
	OwnerKind    OwnerKind `json:"owner_kind"`
	OwnerID      string    `json:"owner_id"`
	ManifestPath string    `json:"manifest_path"`
	Message      string    `json:"message"`
}

// OwnerInventory is deterministic: owners and findings are sorted by kind,
// id, and path. Counts therefore make stable baseline and drift comparisons.
type OwnerInventory struct {
	RepoRoot string             `json:"repo_root"`
	Owners   []OwnerManifest    `json:"owners"`
	Findings []InventoryFinding `json:"findings,omitempty"`
}

// InventoryOptions controls repository discovery and platform resolution.
type InventoryOptions struct {
	RepoRoot      string
	Platform      Platform
	PlatformSeams PlatformSeams
}

// LoadOwnerInventory discovers every native storage owner manifest. It does
// not require an owner to have storage entries; an empty declaration is an
// explicit adoption gap rather than an invisible owner. Apps that a person added
// or made outside the repository are scenario owners like any other.
func LoadOwnerInventory(opts InventoryOptions) (OwnerInventory, error) {
	root := strings.TrimSpace(opts.RepoRoot)
	if root == "" {
		return OwnerInventory{}, fmt.Errorf("owner inventory: repository root is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return OwnerInventory{}, fmt.Errorf("owner inventory: resolve repository root: %w", err)
	}
	platform := opts.Platform
	if platform == "" {
		platform = Platform(runtimePlatform())
	}

	type candidate struct {
		kind OwnerKind
		path string
	}
	candidates := make([]candidate, 0)
	addTree := func(kind OwnerKind, relativeRoot, manifestName string) error {
		base := filepath.Join(root, relativeRoot)
		if _, statErr := os.Stat(base); os.IsNotExist(statErr) {
			return nil
		} else if statErr != nil {
			return fmt.Errorf("owner inventory: inspect %s root: %w", kind, statErr)
		}
		walkErr := filepath.WalkDir(base, func(path string, entry os.DirEntry, entryErr error) error {
			if entryErr != nil {
				return fmt.Errorf("read %s: %w", path, entryErr)
			}
			if entry.IsDir() {
				if path == base {
					return nil
				}
				// Manifest discovery never needs dependency, build, or VCS
				// trees; descending into them made every inventory load a
				// walk of millions of node_modules entries.
				if skippedInventoryDirs[entry.Name()] {
					return fs.SkipDir
				}
				if kind == OwnerScenario {
					// Only scenarios/<name>/.vrooli/service.json is an owner
					// manifest, so nothing below scenarios/<name>/.vrooli needs
					// to be read.
					relative, relErr := filepath.Rel(base, path)
					if relErr != nil {
						return nil
					}
					parts := strings.Split(filepath.ToSlash(relative), "/")
					// Hidden work copies can carry a stale service.json with the
					// same owner ID and sort before the live scenario.
					if strings.HasPrefix(parts[0], ".") {
						return fs.SkipDir
					}
					if len(parts) >= 3 || (len(parts) == 2 && parts[1] != ".vrooli") {
						return fs.SkipDir
					}
				}
				return nil
			}
			if entry.Name() != manifestName {
				return nil
			}
			if kind == OwnerScenario && filepath.Base(filepath.Dir(path)) != ".vrooli" {
				return nil
			}
			if kind == OwnerScenario {
				relative, relErr := filepath.Rel(root, path)
				parts := strings.Split(filepath.ToSlash(relative), "/")
				// Only a canonical scenario root is an owner. Bundled scenario
				// catalogs under platforms/electron and dist trees are copies,
				// not independent owners and would otherwise inflate adoption and
				// generate false duplicate-owner findings.
				if relErr != nil || len(parts) != 4 || parts[0] != "scenarios" || parts[2] != ".vrooli" {
					return nil
				}
			}
			candidates = append(candidates, candidate{kind: kind, path: path})
			return nil
		})
		if walkErr != nil {
			return fmt.Errorf("owner inventory: discover %s: %w", kind, walkErr)
		}
		return nil
	}
	if err := addTree(OwnerScenario, "scenarios", "service.json"); err != nil {
		return OwnerInventory{}, err
	}
	// An app a person added runs in place of the one that came with Vrooli.
	apps, err := appFolders(root, opts.PlatformSeams)
	if err != nil {
		return OwnerInventory{}, err
	}
	outside := make(map[string]repocontract.AppLocation, len(apps))
	for _, app := range apps {
		if app.Shadowed != "" {
			candidates = slices.DeleteFunc(candidates, func(c candidate) bool {
				return filepath.Dir(filepath.Dir(c.path)) == filepath.Clean(app.Shadowed)
			})
		}
		candidates = append(candidates, candidate{kind: OwnerScenario, path: app.ServicePath()})
		outside[app.ServicePath()] = app
	}
	if err := addTree(OwnerResource, "resources", "resource.json"); err != nil {
		return OwnerInventory{}, err
	}
	if err := addTree(OwnerTool, filepath.Join("internal", "tools"), "tool.json"); err != nil {
		return OwnerInventory{}, err
	}
	if err := addTree(OwnerSafeguard, filepath.Join("internal", "safeguards"), "safeguard.json"); err != nil {
		return OwnerInventory{}, err
	}
	// Package, control-plane, and project are aggregate validation subjects;
	// they do not require a scenario-shaped native storage manifest.
	if entries, readErr := os.ReadDir(filepath.Join(root, "packages")); readErr == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				candidates = append(candidates, candidate{kind: OwnerPackage, path: filepath.Join(root, "packages", entry.Name(), "module.json")})
			}
		}
	}
	candidates = append(candidates,
		candidate{kind: OwnerControlPlane, path: filepath.Join(root, "internal", "control-plane.json")},
		candidate{kind: OwnerProject, path: filepath.Join(root, ".vrooli", "repo-contract.json")},
	)
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].kind != candidates[j].kind {
			return candidates[i].kind < candidates[j].kind
		}
		return candidates[i].path < candidates[j].path
	})

	result := OwnerInventory{RepoRoot: root}
	seen := make(map[string]string, len(candidates))
	for _, c := range candidates {
		owner, findings := parseOwnerManifest(c.kind, c.path, platform, opts.PlatformSeams)
		if app, ok := outside[c.path]; ok {
			entries, entriesErr := appFolderEntries(app)
			if entriesErr != nil {
				return OwnerInventory{}, entriesErr
			}
			owner.ID, owner.StorageDeclared = app.ID, true
			owner.StorageEntries = append(owner.StorageEntries, entries...)
		}
		if owner.ID != "" {
			key := string(owner.Kind) + "/" + owner.ID
			if prior, exists := seen[key]; exists {
				findings = append(findings, InventoryFinding{
					Code: "duplicate_owner", Severity: "error", OwnerKind: owner.Kind,
					OwnerID: owner.ID, ManifestPath: c.path,
					Message: fmt.Sprintf("owner also declared by %s", prior),
				})
			}
			seen[key] = c.path
		}
		result.Owners = append(result.Owners, owner)
		result.Findings = append(result.Findings, findings...)
	}

	// Safeguards are registered as directories, so a missing native manifest is
	// still an attributable finding instead of silently shrinking the denominator.
	if dirs, readErr := os.ReadDir(filepath.Join(root, "internal", "safeguards")); readErr == nil {
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			path := filepath.Join(root, "internal", "safeguards", dir.Name(), "safeguard.json")
			if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
				result.Findings = append(result.Findings, InventoryFinding{
					Code: "missing_manifest", Severity: "error", OwnerKind: OwnerSafeguard,
					OwnerID: dir.Name(), ManifestPath: path,
					Message: "safeguard directory has no safeguard.json manifest",
				})
			}
		}
	}
	sort.Slice(result.Owners, func(i, j int) bool {
		if result.Owners[i].Kind != result.Owners[j].Kind {
			return result.Owners[i].Kind < result.Owners[j].Kind
		}
		if result.Owners[i].ID != result.Owners[j].ID {
			return result.Owners[i].ID < result.Owners[j].ID
		}
		return result.Owners[i].ManifestPath < result.Owners[j].ManifestPath
	})
	sort.Slice(result.Findings, func(i, j int) bool {
		if result.Findings[i].OwnerKind != result.Findings[j].OwnerKind {
			return result.Findings[i].OwnerKind < result.Findings[j].OwnerKind
		}
		if result.Findings[i].OwnerID != result.Findings[j].OwnerID {
			return result.Findings[i].OwnerID < result.Findings[j].OwnerID
		}
		return result.Findings[i].Code < result.Findings[j].Code
	})
	return result, nil
}

func parseOwnerManifest(kind OwnerKind, path string, platform Platform, seams PlatformSeams) (OwnerManifest, []InventoryFinding) {
	owner := OwnerManifest{Kind: kind, ManifestPath: path}
	if kind == OwnerPackage || kind == OwnerControlPlane || kind == OwnerProject {
		id := filepath.Base(filepath.Dir(path))
		if kind == OwnerControlPlane || kind == OwnerProject {
			id = string(kind)
		}
		owner.ID = id
		return owner, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return owner, []InventoryFinding{{Code: "manifest_unreadable", Severity: "error", OwnerKind: kind, ManifestPath: path, Message: err.Error()}}
	}
	var raw struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Platforms json.RawMessage `json:"platforms"`
		Service   struct {
			Name string `json:"name"`
		} `json:"service"`
		Storage *struct {
			Entries   map[string]json.RawMessage `json:"entries"`
			Rationale string                     `json:"rationale"`
		} `json:"storage"`
		Retention *struct {
			Budgets map[string]json.RawMessage `json:"budgets"`
		} `json:"retention"`
		DurableData *struct {
			Base     string                     `json:"base"`
			HostOnly *bool                      `json:"host_only"`
			Entries  map[string]json.RawMessage `json:"entries"`
		} `json:"durable_data"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return owner, []InventoryFinding{{Code: "malformed_manifest", Severity: "error", OwnerKind: kind, ManifestPath: path, Message: err.Error()}}
	}
	owner.ID = firstNonEmpty(raw.ID, raw.Name, raw.Service.Name)
	var findings []InventoryFinding
	owner.Platforms, findings = decodePlatforms(owner, raw.Platforms, "manifest")
	if owner.ID == "" {
		findings = append(findings, InventoryFinding{Code: "missing_owner_id", Severity: "error", OwnerKind: kind, ManifestPath: path, Message: "manifest has no id, name, or service.name"})
	}
	if raw.Storage != nil {
		owner.StorageDeclared = true
		owner.StorageRationale = strings.TrimSpace(raw.Storage.Rationale)
		names := sortedRawKeys(raw.Storage.Entries)
		for _, name := range names {
			var entry struct {
				Platforms     []string                  `json:"platforms"`
				Rung          Rung                      `json:"rung"`
				Path          json.RawMessage           `json:"path"`
				Subpath       string                    `json:"subpath"`
				Kind          string                    `json:"kind"`
				Class         Class                     `json:"class"`
				Format        string                    `json:"format"`
				Regenerable   bool                      `json:"regenerable"`
				Sensitive     bool                      `json:"sensitive"`
				Relocation    *RelocationDeclaration    `json:"relocation"`
				Reclaim       *ReclaimDeclaration       `json:"reclaim"`
				Reacquisition *ReacquisitionDeclaration `json:"reacquisition"`
				Budget        *BudgetDeclaration        `json:"budget"`
				Rationale     string                    `json:"rationale"`
				AgentRemoval  string                    `json:"agent_removal"`
			}
			if err := json.Unmarshal(raw.Storage.Entries[name], &entry); err != nil {
				findings = append(findings, ownerFinding(owner, "malformed_storage_entry", "storage entry "+name+": "+err.Error()))
				continue
			}
			entryPlatforms, platformFindings := normalizePlatforms(owner, entry.Platforms, "storage entry "+name)
			findings = append(findings, platformFindings...)
			if len(owner.Platforms) > 0 {
				for _, declared := range entryPlatforms {
					if !platformIncluded(owner.Platforms, declared) {
						findings = append(findings, ownerFinding(owner, "contradictory_storage_platforms", fmt.Sprintf("storage entry %s declares platform %s outside the owner's platforms %v", name, declared, owner.Platforms)))
					}
				}
			}
			var portable PortablePath
			classDeclaration := entry.Class != "" && (len(entry.Path) == 0 || string(entry.Path) == "null" || string(entry.Path) == `""`)
			if !classDeclaration {
				if len(entry.Path) == 0 || string(entry.Path) == "null" {
					findings = append(findings, ownerFinding(owner, "missing_storage_path", "storage entry "+name+" has neither a class declaration nor a path"))
					continue
				}
				if err := json.Unmarshal(entry.Path, &portable); err != nil {
					findings = append(findings, ownerFinding(owner, "invalid_storage_path", "storage entry "+name+": "+err.Error()))
					continue
				}
			}
			if strings.TrimSpace(entry.Kind) == "" {
				findings = append(findings, ownerFinding(owner, "missing_storage_kind", "storage entry "+name+" has no kind"))
			}
			if entry.Rung == "" {
				findings = append(findings, ownerFinding(owner, "missing_storage_rung", "storage entry "+name+" has no rung"))
			}
			if entry.Class == "" && entry.Rung == RungOwned {
				findings = append(findings, ownerFinding(owner, "missing_storage_class", "owned storage entry "+name+" has no class"))
			}
			if entry.Rung == RungRelocatable && entry.Relocation == nil {
				findings = append(findings, ownerFinding(owner, "missing_relocation", "relocatable storage entry "+name+" has no relocation lever"))
			}
			if entry.Reacquisition != nil {
				entry.Reacquisition.Command = strings.TrimSpace(entry.Reacquisition.Command)
				entry.Reacquisition.Evidence = strings.TrimSpace(entry.Reacquisition.Evidence)
				entry.Reacquisition.AuthorizationRationale = strings.TrimSpace(entry.Reacquisition.AuthorizationRationale)
				if entry.Reacquisition.Command == "" || entry.Reacquisition.Evidence == "" || (entry.Reacquisition.RequiresAuthorization && entry.Reacquisition.AuthorizationRationale == "") {
					findings = append(findings, ownerFinding(owner, "invalid_reacquisition", "storage entry "+name+" must declare an owner command, pin evidence, and an authorization rationale when authorization is required"))
					entry.Reacquisition = nil
				}
			}
			switch entry.AgentRemoval {
			case "", "allow", "ask", "deny":
			default:
				findings = append(findings, ownerFinding(owner, "invalid_agent_removal", fmt.Sprintf("storage entry %s declares agent_removal %q; want allow, ask, or deny", name, entry.AgentRemoval)))
				// An unreadable answer must not open the location.
				entry.AgentRemoval = "deny"
			}
			storageEntry := StorageEntry{Name: name, Platforms: entryPlatforms, Rung: entry.Rung, Path: portable, Kind: entry.Kind, Class: entry.Class, Subpath: entry.Subpath, Format: entry.Format, Regenerable: entry.Regenerable, Sensitive: entry.Sensitive, Relocation: entry.Relocation, Reclaim: entry.Reclaim, Reacquisition: entry.Reacquisition, Budget: entry.Budget, Rationale: entry.Rationale, AgentRemoval: entry.AgentRemoval}
			if platform != "" && platformIncluded(EffectivePlatforms(owner, storageEntry), platform) {
				if _, resolveErr := ResolveOwnerStoragePath(filepath.Dir(filepath.Dir(path)), owner, storageEntry, platform, seams); resolveErr != nil {
					if _, notApplicable := resolveErr.(*NotApplicable); !notApplicable {
						findings = append(findings, ownerFinding(owner, "unresolvable_storage_path", "storage entry "+name+": "+resolveErr.Error()))
					}
				}
			}
			owner.StorageEntries = append(owner.StorageEntries, storageEntry)
		}
	}
	if raw.Retention != nil {
		for _, name := range sortedRawKeys(raw.Retention.Budgets) {
			var budget RetentionDeclaration
			if err := json.Unmarshal(raw.Retention.Budgets[name], &budget); err != nil {
				findings = append(findings, ownerFinding(owner, "malformed_retention_budget", "retention budget "+name+": "+err.Error()))
				continue
			}
			budget.Name = name
			owner.Retention = append(owner.Retention, budget)
		}
	}
	if raw.DurableData != nil {
		hostOnly := true
		if raw.DurableData.HostOnly != nil {
			hostOnly = *raw.DurableData.HostOnly
		}
		for _, name := range sortedRawKeys(raw.DurableData.Entries) {
			var entry struct {
				Path        string `json:"path"`
				Regenerable bool   `json:"regenerable"`
				Rationale   string `json:"rationale"`
			}
			if err := json.Unmarshal(raw.DurableData.Entries[name], &entry); err != nil {
				findings = append(findings, ownerFinding(owner, "malformed_durable_data", "durable_data entry "+name+": "+err.Error()))
				continue
			}
			owner.DurableData = append(owner.DurableData, DurableDataDeclaration{Name: name, Base: raw.DurableData.Base, Path: entry.Path, Regenerable: entry.Regenerable, HostOnly: hostOnly, Rationale: entry.Rationale})
		}
	}
	return owner, findings
}

func decodePlatforms(owner OwnerManifest, raw json.RawMessage, scope string) ([]Platform, []InventoryFinding) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		// Resource manifests use a separate platform-status object. It is not an
		// applicability declaration and must not narrow storage entries.
		return nil, nil
	}
	return normalizePlatforms(owner, values, scope)
}

func normalizePlatforms(owner OwnerManifest, values []string, scope string) ([]Platform, []InventoryFinding) {
	platforms := make([]Platform, 0, len(values))
	var findings []InventoryFinding
	for _, value := range values {
		platform := NormalizePlatform(value)
		if platform == "" {
			findings = append(findings, ownerFinding(owner, "invalid_storage_platform", fmt.Sprintf("%s declares unsupported platform %q", scope, value)))
			continue
		}
		if !platformIncluded(platforms, platform) {
			platforms = append(platforms, platform)
		}
	}
	return platforms, findings
}

func ownerFinding(owner OwnerManifest, code, message string) InventoryFinding {
	return InventoryFinding{Code: code, Severity: "error", OwnerKind: owner.Kind, OwnerID: owner.ID, ManifestPath: owner.ManifestPath, Message: message}
}

func sortedRawKeys(values map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// runtimePlatform is kept in one small seam so inventory tests do not need to
// mutate process-wide GOOS state. The platform option should be preferred by
// callers that need deterministic cross-platform reports.
func runtimePlatform() string {
	if override := strings.TrimSpace(os.Getenv("VROOLI_STORAGE_PLATFORM")); override != "" {
		return override
	}
	return runtime.GOOS
}
