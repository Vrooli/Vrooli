package componenttests

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	internalcomponents "react-component-library/internal/components"
	localdb "react-component-library/internal/database"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
)

func TestSQLiteRepositoryPersistsNormalizedReportsNewestFirst(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	repository := NewSQLiteRepository(database)
	older := Report{ID: "ctr_old", RootComponentID: "button", RootLibraryID: "rcl:Button", RootVersion: "1.0.0", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Verdict: VerdictPassed, Results: []Result{{Stage: StageClosure, Verdict: VerdictPassed}}}
	newer := older
	newer.ID = "ctr_new"
	newer.CreatedAt = older.CreatedAt.Add(time.Minute)
	newer.Verdict = VerdictFailed
	newer.Results = []Result{{Stage: StageContract, Verdict: VerdictFailed, Remediation: "fix contract"}}
	newer.ExecutorKey = "capture=7;harness=h;rendering=r;rows=m"
	newer.Artifacts = []Artifact{{Kind: "story-contract", Label: "Button story", AssetLibraryID: "rcl:Button", Version: "1.0.0", Reference: "rcl:Button@1.0.0:story.json"}}
	require.NoError(t, repository.Save(context.Background(), older))
	require.NoError(t, repository.Save(context.Background(), newer))
	got, err := repository.Get(context.Background(), "ctr_new")
	require.NoError(t, err)
	require.Equal(t, VerdictFailed, got.Verdict)
	require.Equal(t, "fix contract", got.Results[0].Remediation)
	require.Equal(t, newer.Artifacts, got.Artifacts)
	require.Equal(t, newer.ExecutorKey, got.ExecutorKey, "the key that says which input moved is stored with the report")
	list, err := repository.List(context.Background(), "button", "", 10)
	require.NoError(t, err)
	require.Equal(t, []string{"ctr_new", "ctr_old"}, []string{list[0].ID, list[1].ID})
}

func TestSQLiteRepositorySaveKeepsExactIDThroughRetention(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	declareVersions(t, database, "rcl:Button", "1.0.0")
	for i := 0; i < 5; i++ {
		_, err := database.ExecContext(context.Background(), `INSERT INTO component_test_reports (id, component_id, root_library_id, root_version, include_closure, created_at, verdict, results_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("newer-%d", i), "button", "rcl:Button", "1.0.0", false, time.Date(2026, 1, 2+i, 0, 0, 0, 0, time.UTC).Format(time.RFC3339), VerdictPassed, `{}`)
		require.NoError(t, err)
	}
	_, err := database.ExecContext(context.Background(), `INSERT INTO component_version_test_rollup (library_id, version, first_pass_report_id) VALUES ('rcl:Button', '1.0.0', 'newer-0')`)
	require.NoError(t, err)

	// An older, large report is the sixth row for its version and exceeds the
	// byte budget. Both retention passes used to be able to delete it in Save's
	// transaction, despite Save returning nil.
	report := Report{
		ID: "late-old-report", RootComponentID: "button", RootLibraryID: "rcl:Button", RootVersion: "1.0.0",
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Verdict: VerdictBlocked,
		Results: []Result{{Stage: StageEvidence, Verdict: VerdictBlocked, Message: strings.Repeat("large evidence ", 8)}},
	}
	repository := NewSQLiteRepository(database)
	require.NoError(t, repository.saveWithBudget(context.Background(), report, 1))

	got, err := repository.Get(context.Background(), report.ID)
	require.NoError(t, err, "a successful Save must leave its exact report ID readable")
	require.Equal(t, report.ID, got.ID)
	require.Equal(t, report.Results, got.Results)
	var count int
	require.NoError(t, database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM component_test_reports`).Scan(&count))
	require.Equal(t, 3, count, "the current write, pinned first-pass evidence and the version's newest report survive; other old payloads remain prunable")
}

func TestSQLiteRepositoryReadsLegacyResultsArray(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	_, err := database.ExecContext(context.Background(), `INSERT INTO component_test_reports (id, component_id, root_library_id, root_version, include_closure, created_at, verdict, results_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"ctr_legacy", "button", "rcl:Button", "1.0.0", false, "2026-01-01T00:00:00Z", VerdictPassed, `[{"stage":"contract_validation","verdict":"passed"}]`)
	require.NoError(t, err)

	reports, err := NewSQLiteRepository(database).List(context.Background(), "button", "", 10)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.Equal(t, StageContract, reports[0].Results[0].Stage)
	require.Empty(t, reports[0].Artifacts)
}

// declareVersions makes versions exist in the library, as the version index
// does once an asset is indexed.
func declareVersions(t *testing.T, database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, libraryID string, versions ...string,
) {
	t.Helper()
	for _, version := range versions {
		_, err := database.ExecContext(context.Background(), `INSERT INTO component_versions (id, component_id, library_id, version, status, source_path, content_sha256, indexed_at) VALUES (?, ?, ?, ?, 'released', '', '', '2026-01-01T00:00:00Z')`,
			libraryID+"@"+version, libraryID, libraryID, version)
		require.NoError(t, err)
	}
}

// retentionFixture saves reports through the real Save path under a small
// budget, so every rule is exercised the way production exercises it.
type retentionFixture struct {
	t          *testing.T
	database   *sql.DB
	repository *SQLiteRepository
	budget     int64
	minute     int
}

func newRetentionFixture(t *testing.T, budget int64) *retentionFixture {
	t.Helper()
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	return &retentionFixture{t: t, database: database, repository: NewSQLiteRepository(database), budget: budget}
}

// save stores a report whose payload is about 400 bytes.
func (f *retentionFixture) save(id, library, version string, closure bool, verdict Verdict) {
	f.t.Helper()
	f.minute++
	report := Report{ID: id, RootComponentID: library, RootLibraryID: library, RootVersion: version, IncludeClosure: closure, CreatedAt: time.Date(2026, 1, 1, 0, f.minute, 0, 0, time.UTC), Verdict: verdict,
		Results: []Result{{Stage: StageClosure, Verdict: verdict, Message: strings.Repeat("x", 400)}}}
	require.NoError(f.t, f.repository.saveWithBudget(context.Background(), report, f.budget))
}

func (f *retentionFixture) exists(id string) bool {
	f.t.Helper()
	_, err := f.repository.Get(context.Background(), id)
	return err == nil
}

func (f *retentionFixture) requireKept(ids ...string) {
	f.t.Helper()
	for _, id := range ids {
		require.True(f.t, f.exists(id), "%s should be kept", id)
	}
}

func (f *retentionFixture) requireGone(ids ...string) {
	f.t.Helper()
	for _, id := range ids {
		require.False(f.t, f.exists(id), "%s should be evicted", id)
	}
}

// Kept evidence is never traded against the budget: when the anchors alone
// exceed it, another version's save must not delete this version's newest
// report. (It used to: the budget counted pinned rows and then deleted every
// unpinned one on each save, including the report a run had just produced.)
func TestRetentionKeptEvidenceOverTheBudgetDoesNotEvictOtherVersionsHeads(t *testing.T) {
	f := newRetentionFixture(t, 500)
	declareVersions(t, f.database, "rcl:Button", "1.0.0", "1.0.1")
	f.save("anchor-1.0.0", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.save("anchor-1.0.1", "rcl:Button", "1.0.1", false, VerdictPassed)
	f.save("v100-a", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.save("v101-a", "rcl:Button", "1.0.1", false, VerdictPassed)
	f.save("v101-closure", "rcl:Button", "1.0.1", true, VerdictPassed)
	f.requireKept("v100-a", "v101-a", "v101-closure", "anchor-1.0.0", "anchor-1.0.1")
	f.save("v100-b", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.requireKept("v100-b")
	f.requireGone("v100-a") // replaced head: ordinary history, over the budget
	f.requireKept("anchor-1.0.0", "anchor-1.0.1", "v101-a", "v101-closure")
}

// The first passing and the first failing report are anchors; nothing else of
// an old run is.
func TestRetentionAnchorsFirstPassAndFirstFail(t *testing.T) {
	f := newRetentionFixture(t, 1)
	declareVersions(t, f.database, "rcl:Button", "1.0.0")
	f.save("first-fail", "rcl:Button", "1.0.0", false, VerdictFailed)
	f.save("first-pass", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.save("middle-pass", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.save("later-fail", "rcl:Button", "1.0.0", false, VerdictFailed)
	f.save("head", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.requireKept("first-fail", "first-pass", "head")
	f.requireGone("middle-pass", "later-fail")
}

// Reports of a version that is no longer in the library keep nothing: not the
// anchors, not the newest.
func TestRetentionKeepsNothingForVersionsOutsideTheLibrary(t *testing.T) {
	f := newRetentionFixture(t, 1)
	declareVersions(t, f.database, "rcl:Button", "1.0.0")
	f.save("ghost-anchor", "rcl:Button", "9.9.9-draft.1", false, VerdictPassed)
	f.save("ghost-head", "rcl:Button", "9.9.9-draft.1", false, VerdictFailed)
	f.save("live", "rcl:Button", "1.0.0", false, VerdictPassed)
	f.requireGone("ghost-anchor", "ghost-head")
	f.requireKept("live")
}

// A draft's history belongs to its release once the release has reports of its
// own, even while the draft is still in the library.
func TestRetentionDraftGivesWayToItsRelease(t *testing.T) {
	f := newRetentionFixture(t, 1<<20)
	declareVersions(t, f.database, "rcl:Button", "1.0.1-draft.1", "1.0.1")
	f.save("draft-anchor", "rcl:Button", "1.0.1-draft.1", false, VerdictPassed)
	f.save("draft-head", "rcl:Button", "1.0.1-draft.1", false, VerdictPassed)
	f.requireKept("draft-anchor", "draft-head")
	f.save("release", "rcl:Button", "1.0.1", false, VerdictPassed)
	f.requireGone("draft-anchor", "draft-head")
	f.requireKept("release")
}

// Beyond the newest few, a version's reports are evictable even under budget.
func TestRetentionKeepsTheNewestFivePerVersion(t *testing.T) {
	f := newRetentionFixture(t, 1<<20)
	declareVersions(t, f.database, "rcl:Button", "1.0.0")
	for i := 0; i < 8; i++ {
		f.save(fmt.Sprintf("r%d", i), "rcl:Button", "1.0.0", false, VerdictPassed)
	}
	f.requireGone("r1", "r2") // r0 is the anchor
	f.requireKept("r0", "r3", "r4", "r5", "r6", "r7")
}

// A report's snapshots are stored apart and compressed: the plain row carries
// none, the stored bytes shrink, and the report reads back identical.
func TestReportPayloadSplitsAndRestoresAccessibilitySnapshots(t *testing.T) {
	f := newRetentionFixture(t, reportEvictableBudget)
	declareVersions(t, f.database, "rcl:Button", "1.0.0")
	snapshot := `{"contract":"bas-accessibility-snapshot/v1","nodes":"` + strings.Repeat("role=button name=Save;", 400) + `"}`
	report := Report{ID: "r", RootComponentID: "rcl:Button", RootLibraryID: "rcl:Button", RootVersion: "1.0.0", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Verdict: VerdictPassed,
		Results: []Result{
			{Stage: StageClosure, Verdict: VerdictPassed},
			{Stage: StageDeclared, Verdict: VerdictPassed, Evidence: []Evidence{{Kind: "console"}, {Kind: "accessibility", AccessibilityJSON: snapshot}}},
			{Stage: StageDeclared, Verdict: VerdictPassed, Evidence: []Evidence{{Kind: "accessibility", AccessibilityJSON: snapshot + " "}}},
		}}
	require.NoError(t, f.repository.Save(context.Background(), report))
	var plain string
	var gz []byte
	require.NoError(t, f.database.QueryRow(`SELECT results_json, accessibility_gz FROM component_test_reports WHERE id='r'`).Scan(&plain, &gz))
	require.NotContains(t, plain, "accessibilityJson", "gates that scan results_json never read snapshots")
	require.Less(t, len(plain)+len(gz), len(snapshot)/4, "stored size is a fraction of the snapshots")
	require.Equal(t, snapshot, report.Results[1].Evidence[1].AccessibilityJSON, "saving does not alter the caller's report")
	got, err := f.repository.Get(context.Background(), "r")
	require.NoError(t, err)
	require.Equal(t, report.Results, got.Results)
}

// Rows written before the split are converted once, keep their content, and a
// second pass changes nothing.
func TestCompactLegacyReportsMovesInlineSnapshotsOnce(t *testing.T) {
	f := newRetentionFixture(t, reportEvictableBudget)
	snapshot := `{"nodes":"` + strings.Repeat("a", 5000) + `"}`
	legacy, err := json.Marshal(persistedEnvelope{Results: []Result{{Stage: StageDeclared, Verdict: VerdictPassed, Evidence: []Evidence{{Kind: "accessibility", AccessibilityJSON: snapshot}}}}})
	require.NoError(t, err)
	for _, id := range []string{"legacy-a", "legacy-b"} {
		_, err = f.database.Exec(`INSERT INTO component_test_reports (id, component_id, root_library_id, root_version, include_closure, created_at, verdict, results_json) VALUES (?, 'c', 'rcl:c', '1.0.0', 0, '2026-01-01T00:00:00Z', 'passed', ?)`, id, string(legacy))
		require.NoError(t, err)
	}
	before, err := f.repository.Get(context.Background(), "legacy-a")
	require.NoError(t, err)
	require.NoError(t, compactLegacyReports(context.Background(), f.database))
	require.NoError(t, compactLegacyReports(context.Background(), f.database))
	var stored int
	require.NoError(t, f.database.QueryRow(`SELECT SUM(length(results_json) + length(accessibility_gz)) FROM component_test_reports`).Scan(&stored))
	require.Less(t, stored, len(legacy), "two reports of 5 KB snapshots now take less than one of them did")
	after, err := f.repository.Get(context.Background(), "legacy-a")
	require.NoError(t, err)
	require.Equal(t, before.Results, after.Results)
}
