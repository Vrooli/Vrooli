package validation

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/retention"
	corestorage "github.com/vrooli/api-core/storage"
)

type sqliteMaintenance struct{}

const (
	sqliteMaintenanceAnalyzer = "storage.sqlite-maintenance"
	sqliteMaintenanceRequired = "STORAGE_SQLITE_MAINTENANCE_REQUIRED"
	sqliteMaintenanceLegacy   = "STORAGE_SQLITE_MAINTENANCE_LEGACY"
	sqliteMaintenanceInvalid  = "STORAGE_SQLITE_MAINTENANCE_INVALID"
)

// An exact surface baseline ratchets legacy debt without depending on the
// current branch, a remote ref, or Git metadata in a packaged source tree.
// Changing an entry's location or storage contract requires choosing a policy.
//
//go:embed sqlite_maintenance_legacy.json
var sqliteLegacyJSON []byte

var sqliteLegacyEntries = loadSQLiteLegacyEntries(sqliteLegacyJSON)

func loadSQLiteLegacyEntries(data []byte) map[string]map[string]string {
	var entries map[string]map[string]string
	if err := json.Unmarshal(data, &entries); err != nil {
		panic(fmt.Sprintf("decode SQLite maintenance legacy baseline: %v", err))
	}
	return entries
}

func init() { register(sqliteMaintenance{}) }

func (sqliteMaintenance) Name() string                   { return sqliteMaintenanceAnalyzer }
func (sqliteMaintenance) Kinds() []corestorage.OwnerKind { return nil }

func (sqliteMaintenance) Applies(ac AnalyzerContext) bool {
	return ac.Owner != nil && ac.Owner.ManifestPath != "" && (ac.Owner.StorageDeclared || len(ac.Owner.StorageEntries) > 0)
}

type sqliteMaintenanceEntry struct {
	corestorage.StorageEntry
	Policy json.RawMessage `json:"sqlite_maintenance"`
}

type sqliteMaintenancePolicy struct {
	Mode      string `json:"mode"`
	Rationale string `json:"rationale"`
	Owner     string `json:"owner"`
}

func (sqliteMaintenance) Analyze(_ context.Context, ac AnalyzerContext) ([]Finding, error) {
	location := relTo(ac.RepoRoot, ac.Owner.ManifestPath)
	data, err := os.ReadFile(ac.Owner.ManifestPath)
	if err != nil {
		return []Finding{sqlitePolicyFinding(sqliteMaintenanceInvalid, SeverityError, location, "", fmt.Sprintf("cannot read storage manifest: %v", err))}, nil
	}
	var manifest struct {
		Storage struct {
			Entries map[string]json.RawMessage `json:"entries"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return []Finding{sqlitePolicyFinding(sqliteMaintenanceInvalid, SeverityError, location, "", fmt.Sprintf("cannot decode storage manifest: %v", err))}, nil
	}
	var findings []Finding
	for _, name := range slices.Sorted(maps.Keys(manifest.Storage.Entries)) {
		raw := manifest.Storage.Entries[name]
		var entry sqliteMaintenanceEntry
		// Unmarshal retains fields it decoded before or after a malformed
		// value, so an invalid budget cannot hide the file from this gate.
		if err := json.Unmarshal(raw, &entry); err != nil {
			if entry.Format == "sqlite" || len(entry.Policy) > 0 || entry.IsSQLiteDatabase() {
				findings = append(findings, sqlitePolicyFinding(sqliteMaintenanceInvalid, SeverityError, location, name, err.Error()))
			}
			continue
		}
		if len(entry.Policy) > 0 {
			if err := validateSQLitePolicy(ac.RepoRoot, entry); err != nil {
				findings = append(findings, sqlitePolicyFinding(sqliteMaintenanceInvalid, SeverityError, location, name, err.Error()))
			}
			continue
		}
		if entry.Format == "sqlite" && entry.Kind != "file" {
			findings = append(findings, sqlitePolicyFinding(sqliteMaintenanceInvalid, SeverityError, location, name, "format sqlite requires a file entry"))
			continue
		}
		if !entry.IsSQLiteDatabase() || entry.Rung == corestorage.RungPinned || entry.Rung == corestorage.RungRelocatable {
			continue
		}
		code, severity := sqliteMaintenanceRequired, SeverityError
		if old := sqliteLegacyEntries[location][name]; old != "" && old == sqliteEntryFingerprint(raw) {
			code, severity = sqliteMaintenanceLegacy, SeverityWarning
		}
		findings = append(findings, sqlitePolicyFinding(code, severity, location, name, "the SQLite file has no declared maintenance policy"))
	}
	return findings, nil
}

func validateSQLitePolicy(repoRoot string, entry sqliteMaintenanceEntry) error {
	if entry.Format != "sqlite" || !entry.IsSQLiteDatabase() {
		return fmt.Errorf("sqlite_maintenance belongs on a main file entry with format sqlite")
	}
	var policy sqliteMaintenancePolicy
	dec := json.NewDecoder(bytes.NewReader(entry.Policy))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&policy); err != nil {
		return fmt.Errorf("invalid sqlite_maintenance: %w", err)
	}
	if strings.TrimSpace(policy.Rationale) == "" {
		return fmt.Errorf("sqlite_maintenance.rationale must explain why the mode fits this workload")
	}
	switch policy.Mode {
	case "incremental":
		if err := validateSQLiteOwnerReference(repoRoot, policy.Owner); err != nil {
			return err
		}
	case "reuse":
		if entry.Budget == nil {
			return fmt.Errorf("reuse requires a positive storage entry budget.max_bytes")
		}
		if size, err := retention.ParseBytes(entry.Budget.MaxBytes); err != nil || size <= 0 {
			return fmt.Errorf("reuse requires a positive storage entry budget.max_bytes")
		}
	case "external":
		// The rationale identifies the upstream writer or read-only boundary.
	default:
		return fmt.Errorf("sqlite_maintenance.mode must be incremental, reuse, or external")
	}
	return nil
}

func validateSQLiteOwnerReference(repoRoot, owner string) error {
	if owner == "." || !filepath.IsLocal(filepath.FromSlash(owner)) || strings.ContainsAny(owner, "\\:") || path.Clean(owner) != owner {
		return fmt.Errorf("incremental requires sqlite_maintenance.owner to name a repository-relative implementation file")
	}
	root, err := os.OpenRoot(repoRoot)
	if err != nil {
		return fmt.Errorf("open repository to verify SQLite maintenance owner: %w", err)
	}
	defer root.Close()
	info, err := root.Stat(filepath.FromSlash(owner))
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("sqlite_maintenance.owner %q must name an existing implementation file inside the repository", owner)
	}
	return nil
}

func sqliteEntryFingerprint(raw json.RawMessage) string {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ""
	}
	delete(fields, "rationale")
	if budget, ok := fields["budget"].(map[string]any); ok {
		delete(budget, "rationale")
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func sqlitePolicyFinding(code string, severity Severity, location, name, message string) Finding {
	title := "SQLite maintenance policy"
	if name != "" {
		title += " for " + name
	}
	return Finding{
		Code: code, Severity: severity, Title: title, Message: message, Location: location,
		Remediation: "Declare sqlite_maintenance on the main storage.entries file with a workload rationale. Use incremental with an owner implementation, reuse with a positive byte budget, or external for upstream-managed or read-only access.",
		Analyzer:    sqliteMaintenanceAnalyzer,
	}
}
