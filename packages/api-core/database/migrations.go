package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pressly/goose/v3"
	goosedatabase "github.com/pressly/goose/v3/database"
)

// MigrationProvider owns one domain's ordered, embedded, forward-only SQL
// migrations. Domain IDs are stable storage identities and must be valid SQL
// identifier suffixes; they are not scenario or display names.
type MigrationProvider interface {
	DomainID() string
	MigrationMode() MigrationMode
	Migrations() fs.FS
}

// MigrationMode is the domain owner's candidate-bound statement about data
// evolution. A no-data-change declaration has no migration files; it still
// requires independent target schema observation before compatibility is
// established.
type MigrationMode string

const (
	MigrationModeNoDataChange MigrationMode = "no_data_change"
	MigrationModeVersioned    MigrationMode = "versioned_migrations"
)

// MigrationIdentity identifies the exact immutable migration set and its
// highest required version. It is safe to bind into a candidate manifest.
type MigrationIdentity struct {
	DomainID      string                  `json:"domain_id"`
	Mode          MigrationMode           `json:"mode"`
	SetDigest     string                  `json:"set_digest"`
	TargetVersion int64                   `json:"target_version"`
	Versions      []int64                 `json:"versions"`
	VersionTable  string                  `json:"version_table"`
	LineageTable  string                  `json:"lineage_table"`
	Files         []MigrationFileIdentity `json:"files"`
}

// MigrationFileIdentity binds one ordered migration version to its exact
// embedded filename and bytes. Targets persist its digest beside Goose's
// version row so later candidates cannot silently rewrite applied history.
type MigrationFileIdentity struct {
	Version int64  `json:"version"`
	Name    string `json:"name"`
	Digest  string `json:"digest"`
}

// MigrationObservation is read from a database that already has a migration
// history table. A missing or unreadable table is an error; observation never
// creates a baseline or stamps existing data.
type MigrationObservation struct {
	Identity          MigrationIdentity       `json:"identity"`
	CurrentVersion    int64                   `json:"current_version"`
	AppliedVersions   []int64                 `json:"applied_versions"`
	AppliedMigrations []MigrationFileIdentity `json:"applied_migrations"`
	PendingVersions   []int64                 `json:"pending_versions"`
	Pending           bool                    `json:"pending"`
}

var migrationDomainID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,44}$`)
var migrationFilename = regexp.MustCompile(`^([0-9]{14})_[a-z0-9][a-z0-9_]*\.sql$`)

// DescribeMigrations computes a stable digest over a provider's flat, versioned
// SQL migration files. Non-migration files do not affect identity; migration
// order is the numeric version parsed by Goose.
func DescribeMigrations(provider MigrationProvider) (MigrationIdentity, error) {
	if provider == nil {
		return MigrationIdentity{}, errors.New("migration provider is required")
	}
	domainID := strings.TrimSpace(provider.DomainID())
	if !migrationDomainID.MatchString(domainID) {
		return MigrationIdentity{}, fmt.Errorf("invalid migration domain ID %q", domainID)
	}
	mode := provider.MigrationMode()
	if mode != MigrationModeNoDataChange && mode != MigrationModeVersioned {
		return MigrationIdentity{}, fmt.Errorf("invalid migration mode %q for %s", mode, domainID)
	}
	migrations := provider.Migrations()
	if migrations == nil {
		return MigrationIdentity{}, errors.New("migration filesystem is required")
	}
	table := "schema_migrations_" + domainID
	files, err := fs.ReadDir(migrations, ".")
	if err != nil {
		return MigrationIdentity{}, fmt.Errorf("read migration set for %s: %w", domainID, err)
	}
	type source struct {
		version int64
		name    string
		body    []byte
		digest  string
	}
	sources := make([]source, 0, len(files))
	for _, file := range files {
		if file.IsDir() {
			return MigrationIdentity{}, fmt.Errorf("migration set for %s must contain only flat files", domainID)
		}
		if strings.HasSuffix(file.Name(), ".go") {
			return MigrationIdentity{}, fmt.Errorf("Go migrations are not supported for %s; use embedded SQL migrations", domainID)
		}
		if !strings.HasSuffix(file.Name(), ".sql") {
			continue
		}
		match := migrationFilename.FindStringSubmatch(file.Name())
		if match == nil {
			return MigrationIdentity{}, fmt.Errorf("invalid migration filename %q for %s", file.Name(), domainID)
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || version < 1 {
			return MigrationIdentity{}, fmt.Errorf("invalid migration version in %q for %s", file.Name(), domainID)
		}
		body, err := fs.ReadFile(migrations, file.Name())
		if err != nil {
			return MigrationIdentity{}, fmt.Errorf("read migration %q: %w", file.Name(), err)
		}
		if !hasGooseDirection(body, "Up") || hasGooseDirection(body, "Down") {
			return MigrationIdentity{}, fmt.Errorf("migration %q must have one up section and no down section", file.Name())
		}
		if hasGooseNoTransaction(body) {
			return MigrationIdentity{}, fmt.Errorf("migration %q cannot disable transactions because version and content lineage must commit atomically", file.Name())
		}
		sources = append(sources, source{version: version, name: file.Name(), body: body, digest: migrationFileDigest(file.Name(), body)})
	}
	if mode == MigrationModeVersioned && len(sources) == 0 {
		return MigrationIdentity{}, fmt.Errorf("versioned migration set for %s is empty", domainID)
	}
	if mode == MigrationModeNoDataChange && len(sources) != 0 {
		return MigrationIdentity{}, fmt.Errorf("no-data-change declaration for %s cannot contain migration files", domainID)
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].version == sources[j].version {
			return sources[i].name < sources[j].name
		}
		return sources[i].version < sources[j].version
	})
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", domainID, mode)
	versions := make([]int64, 0, len(sources))
	fileIdentities := make([]MigrationFileIdentity, 0, len(sources))
	var last int64
	for _, source := range sources {
		if source.version == last {
			return MigrationIdentity{}, fmt.Errorf("migration versions for %s must be unique positive integers", domainID)
		}
		last = source.version
		fmt.Fprintf(h, "%d\x00%s\x00%d\x00", source.version, path.Clean(source.name), len(source.body))
		_, _ = h.Write(source.body)
		versions = append(versions, source.version)
		fileIdentities = append(fileIdentities, MigrationFileIdentity{Version: source.version, Name: source.name, Digest: source.digest})
	}
	return MigrationIdentity{
		DomainID: domainID, Mode: mode, SetDigest: "sha256:" + hex.EncodeToString(h.Sum(nil)),
		TargetVersion: last, Versions: versions, VersionTable: table,
		LineageTable: "schema_migration_lineage_" + domainID, Files: fileIdentities,
	}, nil
}

func migrationFileDigest(name string, body []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s%d:", len(name), path.Clean(name), len(body))
	_, _ = h.Write(body)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func hasGooseDirection(contents []byte, direction string) bool {
	want := "-- +goose " + direction
	for _, line := range strings.Split(string(contents), "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}
	return false
}

func hasGooseNoTransaction(contents []byte) bool {
	for _, line := range strings.Split(string(contents), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "-- +goose NO TRANSACTION") {
			return true
		}
	}
	return false
}

func requireMigrationHistory(ctx context.Context, db *sql.DB, identity MigrationIdentity) error {
	// Domain IDs are constrained to lowercase SQL identifier characters and the
	// table name is constructed here, so it cannot carry caller SQL.
	rows, err := db.QueryContext(ctx, "SELECT 1 FROM "+identity.VersionTable+" WHERE 1=0")
	if err != nil {
		return fmt.Errorf("migration predecessor state is unknown for %s: version table %s is unavailable: %w", identity.DomainID, identity.VersionTable, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close migration history observation for %s: %w", identity.DomainID, err)
	}
	return nil
}

// ObserveMigrations reads the applied and target versions without creating or
// modifying the migration history table. Unknown predecessor state fails
// closed and must be established by an explicit owner-reviewed baseline step.
func ObserveMigrations(ctx context.Context, db *sql.DB, provider MigrationProvider) (MigrationObservation, error) {
	if db == nil {
		return MigrationObservation{}, errors.New("database is required")
	}
	identity, err := DescribeMigrations(provider)
	if err != nil {
		return MigrationObservation{}, err
	}
	if identity.Mode != MigrationModeVersioned {
		return MigrationObservation{}, fmt.Errorf("domain %s declares no data change; compare its target schema declaration to observe compatibility", identity.DomainID)
	}
	if err := requireMigrationHistory(ctx, db, identity); err != nil {
		return MigrationObservation{}, err
	}
	rows, err := db.QueryContext(ctx, "SELECT version_id, is_applied FROM "+identity.VersionTable)
	if err != nil {
		return MigrationObservation{}, fmt.Errorf("read migration history for %s: %w", identity.DomainID, err)
	}
	applied := map[int64]bool{}
	for rows.Next() {
		var version int64
		var isApplied bool
		if err := rows.Scan(&version, &isApplied); err != nil {
			_ = rows.Close()
			return MigrationObservation{}, fmt.Errorf("decode migration history for %s: %w", identity.DomainID, err)
		}
		if version < 0 {
			_ = rows.Close()
			return MigrationObservation{}, fmt.Errorf("migration predecessor state is unknown for %s: invalid version %d", identity.DomainID, version)
		}
		if _, exists := applied[version]; exists {
			_ = rows.Close()
			return MigrationObservation{}, fmt.Errorf("migration predecessor state is unknown for %s: duplicate version record %d", identity.DomainID, version)
		}
		applied[version] = isApplied
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return MigrationObservation{}, fmt.Errorf("read migration history for %s: %w", identity.DomainID, err)
	}
	if err := rows.Close(); err != nil {
		return MigrationObservation{}, fmt.Errorf("close migration history for %s: %w", identity.DomainID, err)
	}
	appliedMigrations, err := verifyAppliedMigrationLineage(ctx, db, identity, applied)
	if err != nil {
		return MigrationObservation{}, err
	}
	if !applied[0] {
		return MigrationObservation{}, fmt.Errorf("migration predecessor state is unknown for %s: explicit version-zero baseline is absent", identity.DomainID)
	}
	current := int64(0)
	appliedVersions := make([]int64, 0, len(identity.Versions))
	pendingVersions := make([]int64, 0, len(identity.Versions))
	for _, version := range identity.Versions {
		if applied[version] {
			appliedVersions = append(appliedVersions, version)
			current = version
		} else {
			pendingVersions = append(pendingVersions, version)
		}
	}
	for version, isApplied := range applied {
		if version == 0 || !isApplied {
			continue
		}
		if !containsVersion(identity.Versions, version) {
			return MigrationObservation{}, fmt.Errorf("migration predecessor state is unknown for %s: applied version %d is absent from the reviewed migration set", identity.DomainID, version)
		}
	}
	// Applied migrations must form an ordered prefix. A gap means the installed
	// database cannot be described by this candidate's migration lineage.
	seenPending := false
	for _, version := range identity.Versions {
		if !applied[version] {
			seenPending = true
			continue
		}
		if seenPending {
			return MigrationObservation{}, fmt.Errorf("migration predecessor state is unknown for %s: applied versions are not an ordered prefix", identity.DomainID)
		}
	}
	return MigrationObservation{
		Identity: identity, CurrentVersion: current, AppliedVersions: appliedVersions,
		AppliedMigrations: appliedMigrations, PendingVersions: pendingVersions, Pending: len(pendingVersions) > 0,
	}, nil
}

func verifyAppliedMigrationLineage(ctx context.Context, db *sql.DB, identity MigrationIdentity, applied map[int64]bool) ([]MigrationFileIdentity, error) {
	want := make(map[int64]string, len(identity.Files))
	for _, file := range identity.Files {
		want[file.Version] = file.Digest
	}
	rows, err := db.QueryContext(ctx, "SELECT version_id, migration_digest FROM "+identity.LineageTable)
	if err != nil {
		for version, isApplied := range applied {
			if isApplied && version > 0 {
				return nil, fmt.Errorf("migration predecessor state is unknown for %s: applied version %d has no readable content lineage: %w", identity.DomainID, version, err)
			}
		}
		// A zero-only baseline has no applied migration bytes to verify.
		return []MigrationFileIdentity{}, nil
	}
	defer rows.Close()
	observed := make(map[int64]string)
	for rows.Next() {
		var version int64
		var digest string
		if err := rows.Scan(&version, &digest); err != nil {
			return nil, fmt.Errorf("decode migration content lineage for %s: %w", identity.DomainID, err)
		}
		if version <= 0 || observed[version] != "" {
			return nil, fmt.Errorf("migration predecessor state is unknown for %s: invalid or duplicate content lineage version %d", identity.DomainID, version)
		}
		observed[version] = digest
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read migration content lineage for %s: %w", identity.DomainID, err)
	}
	verified := make([]MigrationFileIdentity, 0, len(observed))
	for version, isApplied := range applied {
		if !isApplied || version == 0 {
			continue
		}
		got, ok := observed[version]
		if !ok {
			return nil, fmt.Errorf("migration predecessor state is unknown for %s: applied version %d has no content digest", identity.DomainID, version)
		}
		if expected := want[version]; expected == "" || got != expected {
			return nil, fmt.Errorf("migration predecessor state is unknown for %s: applied version %d content differs from the reviewed migration set", identity.DomainID, version)
		}
		for _, file := range identity.Files {
			if file.Version == version {
				verified = append(verified, file)
				break
			}
		}
	}
	for version := range observed {
		if !applied[version] {
			return nil, fmt.Errorf("migration predecessor state is unknown for %s: content lineage exists for unapplied version %d", identity.DomainID, version)
		}
	}
	sort.Slice(verified, func(i, j int) bool { return verified[i].Version < verified[j].Version })
	return verified, nil
}

func containsVersion(versions []int64, candidate int64) bool {
	for _, version := range versions {
		if version == candidate {
			return true
		}
	}
	return false
}

// ApplyMigrations applies the exact reviewed migration set only when the
// target's observed predecessor version still matches the reviewed value.
// It is forward-only; recovery is owned by the configured recovery-point path.
// The caller must bind expectedSetDigest and expectedPredecessorVersion to the
// candidate and target review before invoking this function.
func ApplyMigrations(ctx context.Context, db *sql.DB, dialect goose.Dialect, provider MigrationProvider, expectedSetDigest string, expectedPredecessorVersion int64) (MigrationObservation, error) {
	if db == nil {
		return MigrationObservation{}, errors.New("database is required")
	}
	identity, err := DescribeMigrations(provider)
	if err != nil {
		return MigrationObservation{}, err
	}
	if identity.Mode != MigrationModeVersioned {
		return MigrationObservation{}, fmt.Errorf("domain %s declares no data change; no migrations can be applied", identity.DomainID)
	}
	if expectedSetDigest == "" || expectedSetDigest != identity.SetDigest {
		return MigrationObservation{}, fmt.Errorf("migration set changed after review for %s", identity.DomainID)
	}
	if err := requireMigrationHistory(ctx, db, identity); err != nil {
		return MigrationObservation{}, err
	}
	observed, err := ObserveMigrations(ctx, db, provider)
	if err != nil {
		return MigrationObservation{}, err
	}
	if observed.Identity.SetDigest != expectedSetDigest {
		return MigrationObservation{}, fmt.Errorf("migration set changed after review for %s", identity.DomainID)
	}
	if observed.CurrentVersion != expectedPredecessorVersion {
		return MigrationObservation{}, fmt.Errorf("migration predecessor changed for %s: reviewed %d, observed %d", identity.DomainID, expectedPredecessorVersion, observed.CurrentVersion)
	}
	if err := ensureMigrationLineageTable(ctx, db, dialect, identity.LineageTable); err != nil {
		return MigrationObservation{}, fmt.Errorf("prepare migration content lineage for %s: %w", identity.DomainID, err)
	}
	baseStore, err := goosedatabase.NewStore(dialect, identity.VersionTable)
	if err != nil {
		return MigrationObservation{}, fmt.Errorf("open migration history store for %s: %w", identity.DomainID, err)
	}
	gooseProvider, err := goose.NewProvider(
		goose.DialectCustom, db, provider.Migrations(),
		goose.WithStore(migrationLineageStore{delegate: baseStore, dialect: dialect, lineageTable: identity.LineageTable, digests: migrationDigests(identity)}),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		return MigrationObservation{}, fmt.Errorf("open migration applier for %s: %w", identity.DomainID, err)
	}
	if _, err := gooseProvider.Up(ctx); err != nil {
		return MigrationObservation{}, fmt.Errorf("apply migrations for %s: %w", identity.DomainID, err)
	}
	result, err := ObserveMigrations(ctx, db, provider)
	if err != nil {
		return MigrationObservation{}, fmt.Errorf("verify migrations for %s: %w", identity.DomainID, err)
	}
	if result.CurrentVersion != identity.TargetVersion || result.Pending {
		return MigrationObservation{}, fmt.Errorf("migration verification mismatch for %s: current=%d expected=%d pending=%t", identity.DomainID, result.CurrentVersion, identity.TargetVersion, result.Pending)
	}
	return result, nil
}
