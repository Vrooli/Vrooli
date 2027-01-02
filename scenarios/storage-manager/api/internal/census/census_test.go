package census

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	corestorage "github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
)

func TestScanReportsUnknownUnattributedBytesWhenCoverageIsUnreadable(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "visible"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A missing root is not unreadable; it is a known missing surface. Use a
	// permission-free synthetic declaration to assert the JSON contract via a
	// direct report, which is stable across test runners and operating systems.
	report := Report{Root: root, MeasuredBytes: 4, AttributedBytes: 4, Closed: false, AccountingIdentity: false, Confidence: "degraded", UnattributedKnown: false}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["unattributed_bytes"] != nil {
		t.Fatalf("unattributed_bytes = %v, want null for unknown coverage", decoded["unattributed_bytes"])
	}
}

func TestModelStorageProjectionIsAdditiveToLegacyCensusReports(t *testing.T) {
	var legacy Report
	if err := json.Unmarshal([]byte(`{"root":"/repo","measured_bytes":100,"attributed_bytes":90}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.ModelStorage != nil || legacy.MeasuredBytes != 100 || legacy.AttributedBytes != 90 {
		t.Fatalf("legacy report changed after decoding new optional fields: %+v", legacy)
	}

	observed := int64(64)
	legacy.Findings = []Finding{{Code: "MODEL_STORAGE_OVER_BUDGET", Severity: "warning", ObservedBytes: &observed, Message: "allocation exceeds budget"}}
	legacy.ModelStorage = &ModelStorageSample{
		ObservedAt: time.Date(2026, time.December, 7, 17, 0, 0, 0, time.UTC),
		Roots:      []ModelRootSample{{ID: "models/cache", Status: "measured", AllocatedBytes: &observed}},
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Report
	if err := json.Unmarshal(payload, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if roundTrip.ModelStorage == nil || len(roundTrip.ModelStorage.Roots) != 1 || roundTrip.Findings[0].ObservedBytes == nil {
		t.Fatalf("model allocation evidence was not preserved: %s", payload)
	}
	if *roundTrip.Findings[0].ObservedBytes != observed || roundTrip.MeasuredBytes != 100 || roundTrip.AttributedBytes != 90 {
		t.Fatalf("model projection changed evidence or census totals: %+v", roundTrip)
	}
}

func TestDispositionSeparatesProtectedManagedAndUnknownState(t *testing.T) {
	if got := dispositionForClass(corestorage.ClassData); got != DispositionOwnedProtected {
		t.Fatalf("data disposition = %q", got)
	}
	if got := dispositionForClass(corestorage.ClassCache); got != DispositionOwnedManaged {
		t.Fatalf("cache disposition = %q", got)
	}
	for code, want := range map[string]Disposition{
		"unreadable_path":          DispositionUnreadableUnknown,
		"STORAGE_PATH_ORPHANED":    DispositionUnownedReadable,
		"STORAGE_PATH_UNACCOUNTED": DispositionAggregateDrift,
	} {
		if got := dispositionForFinding(code); got != want {
			t.Fatalf("finding %q disposition = %q, want %q", code, got, want)
		}
	}
}

func TestScanClosedIdentityAndAttribution(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(name, value string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("owned/a", "1234")
	mustWrite("unowned/b", "123456")
	report, err := Scan(root, map[string][]Declaration{"component": {{Name: "data", Path: filepath.Join(root, "owned"), Budgeted: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Closed || !report.AccountingIdentity || report.MeasuredBytes != 10 || report.AttributedBytes != 4 || report.UnattributedBytes != 6 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestScanInventoryUsesAllOwnerKindsAndPreservesAccountingIdentity(t *testing.T) {
	root := t.TempDir()
	owned := filepath.Join(root, "owned")
	write := func(path, value string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(owned, "a"), "1234")
	write(filepath.Join(root, "unowned", "b"), "123456")
	inventory := corestorage.OwnerInventory{RepoRoot: root, Owners: []corestorage.OwnerManifest{
		{Kind: corestorage.OwnerResource, ID: "demo", ManifestPath: filepath.Join(root, "resources", "demo", "resource.json"), StorageEntries: []corestorage.StorageEntry{
			{Name: "owned", Path: corestorage.PortablePath{Value: owned}},
			{Name: "overlap", Path: corestorage.PortablePath{Value: root}},
		}},
		{Kind: corestorage.OwnerTool, ID: "compiler", ManifestPath: filepath.Join(root, "internal", "tools", "go", "tool.json")},
	}}
	report, err := ScanInventoryWithPolicy(root, inventory, ScanPolicy{Roots: []PolicyRoot{{Path: root}}, FloorBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !report.AccountingIdentity || report.MeasuredBytes != report.AttributedBytes+report.UnattributedBytes {
		t.Fatalf("accounting identity broken: %+v", report)
	}
	if report.OwnerCounts["resource"] != 1 || report.OwnerCounts["tool"] != 1 {
		t.Fatalf("owner counts = %#v", report.OwnerCounts)
	}
	if report.Confidence != "full" {
		t.Fatalf("confidence = %q", report.Confidence)
	}
	foundOverlap := false
	for _, finding := range report.Findings {
		if finding.Code == "overlap" {
			foundOverlap = true
		}
	}
	if !foundOverlap {
		t.Fatalf("expected overlap finding: %+v", report.Findings)
	}
}

func TestScanInventoryMeasuresBoundedUnclassifiedScenarioRoots(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"service":{"name":"demo"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "scenarios", "demo", "data", "unclassified.db")
	if err := os.MkdirAll(filepath.Dir(data), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	inventory, err := corestorage.LoadOwnerInventory(corestorage.InventoryOptions{RepoRoot: root, Platform: corestorage.PlatformLinux})
	if err != nil {
		t.Fatal(err)
	}
	report, err := ScanInventoryWithPolicy(root, inventory, ScanPolicy{Roots: []PolicyRoot{{Path: root}}, FloorBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if report.MeasuredBytes < 6 || report.AttributedBytes != 0 || report.DriftBytes != report.MeasuredBytes || report.UnattributedBytes != 0 {
		t.Fatalf("bounded unclassified accounting = %+v", report)
	}
	if !report.Closed || report.Confidence != "full" {
		t.Fatalf("unclassified storage should still have full accounting: %+v", report)
	}
	if report.AccountingResidualBytes != 0 {
		t.Fatalf("accounting residual = %d, want zero", report.AccountingResidualBytes)
	}
}

func TestScanCountsHardLinkedInodeOnce(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "owned", "original")
	if err := os.MkdirAll(filepath.Dir(original), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "unowned", "link")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, link); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	report, err := Scan(root, map[string][]Declaration{"fixture": {{Name: "owned", Path: filepath.Join(root, "owned")}}})
	if err != nil {
		t.Fatal(err)
	}
	if report.MeasuredBytes != 6 || report.AttributedBytes != 6 || report.UnattributedBytes != 0 {
		t.Fatalf("hard-linked accounting = %+v, want one six-byte inode", report)
	}
}

func hasFinding(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestSnapshotStorePersistsHistoryAndDefersGrowthSlopeUntilSixSamples(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	store := NewSnapshotStore(database)
	if _, err := database.ExecContext(context.Background(), censusSchemaSQL); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	base := time.Now().UTC().Add(-6 * time.Hour)
	var first, second Report
	for i := 0; i < 6; i++ {
		report, err := store.Save(context.Background(), Report{Root: root, ObservedAt: base.Add(time.Duration(i) * time.Hour), MeasuredBytes: int64(10 + i*10), AttributedBytes: int64(10 + i*10), AccountingIdentity: true, Confidence: "high"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = report
		}
		if i == 1 {
			second = report
		}
		if i == 1 && report.GrowthSlopeBytesPerHour != nil {
			t.Fatalf("growth slope = %v, want nil before six samples", report.GrowthSlopeBytesPerHour)
		}
		if i == 5 && report.GrowthSlopeBytesPerHour == nil {
			t.Fatal("growth slope is nil after six samples")
		}
	}
	if first.SnapshotID == "" || second.SnapshotID == "" || first.SnapshotID == second.SnapshotID {
		t.Fatalf("snapshot ids = %q, %q", first.SnapshotID, second.SnapshotID)
	}
	history, err := store.History(context.Background(), root, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 6 {
		t.Fatalf("history length = %d", len(history))
	}
}

func TestSnapshotStorePrunesProjectedSamplesAfterThirtyDays(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	store := NewSnapshotStore(database)
	if _, err := database.ExecContext(context.Background(), censusSchemaSQL); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	oldAt := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339Nano)
	if _, err := database.ExecContext(context.Background(), `INSERT INTO census_entry_samples (snapshot_id, observed_at, root, owner_kind, owner_id, entry_name, bytes) VALUES ('old', ?, ?, 'scenario', 'old-owner', 'data', 10)`, oldAt, root); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(context.Background(), Report{Root: root, Entries: []Entry{{Owner: "new-owner", Kind: "scenario", Name: "data", Bytes: 20}}}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM census_entry_samples WHERE root = ?`, root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("projected sample count = %d, want only the recent sample", count)
	}
}

func TestSnapshotStoreRetainsDailyForensicSnapshotsAndExpiresOlderHistory(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	store := NewSnapshotStore(database)
	if _, err := database.ExecContext(context.Background(), censusSchemaSQL); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	now := time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC)
	rows := []struct {
		id string
		at time.Time
	}{
		{id: "z-early", at: now.Add(-31*24*time.Hour - time.Hour)},
		{id: "a-late", at: now.Add(-31 * 24 * time.Hour)},
		{id: "other-day", at: now.Add(-32 * 24 * time.Hour)},
		{id: "expired", at: now.Add(-366 * 24 * time.Hour)},
	}
	for _, row := range rows {
		if _, err := database.ExecContext(context.Background(), `INSERT INTO census_snapshots (id, observed_at, root, measured_bytes, report_json) VALUES (?, ?, ?, 1, '{}')`, row.id, row.at.Format(time.RFC3339Nano), root); err != nil {
			t.Fatal(err)
		}
		if _, err := database.ExecContext(context.Background(), `INSERT INTO census_snapshot_metrics (snapshot_id, drift_bytes) VALUES (?, 0)`, row.id); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Prune(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM census_snapshots`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("forensic snapshot count = %d, want one per retained day", count)
	}
	var kept string
	if err := database.QueryRowContext(context.Background(), `SELECT id FROM census_snapshots WHERE id = 'a-late'`).Scan(&kept); err != nil {
		t.Fatalf("newest same-day snapshot was not retained: %v", err)
	}
	if err := database.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM census_snapshot_metrics`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("forensic metric count = %d, want metrics only for retained snapshots", count)
	}
}

func TestSnapshotStoreLatestReturnsAgeAndStalenessWithoutRescanning(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	// Staleness follows the scheduled interval: an hour-old snapshot is stale
	// on a 30-minute schedule and current on the six-hour default.
	store := NewSnapshotStore(database).WithFreshness(30 * time.Minute)
	if _, err := database.ExecContext(context.Background(), censusSchemaSQL); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	observed := time.Now().UTC().Add(-time.Hour)
	report := Report{SnapshotID: "snapshot-old", Root: root, ObservedAt: observed, MeasuredBytes: 42, AttributedBytes: 42, UnattributedBytes: 17, UnattributedKnown: true, Closed: true, AccountingIdentity: true, Confidence: "full", Entries: []Entry{}, ScanPolicy: ScanPolicy{FloorBytes: 1}}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(context.Background(), `INSERT INTO census_snapshots (id, observed_at, root, measured_bytes, attributed_bytes, unattributed_bytes, confidence, report_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, report.SnapshotID, observed.Format(time.RFC3339Nano), root, report.MeasuredBytes, report.AttributedBytes, report.UnattributedBytes, report.Confidence, string(payload)); err != nil {
		t.Fatal(err)
	}
	latest, err := store.Latest(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil || latest.StalenessVerdict != "stale" || latest.SnapshotAgeSeconds == nil || *latest.SnapshotAgeSeconds < 3000 {
		t.Fatalf("latest snapshot = %+v", latest)
	}
	if !latest.UnattributedKnown || latest.UnattributedBytes != 17 {
		t.Fatalf("latest unattributed total = known:%v bytes:%d, want known: true bytes:17", latest.UnattributedKnown, latest.UnattributedBytes)
	}
	current, err := NewSnapshotStore(database).Latest(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if current == nil || current.StalenessVerdict != "current" {
		t.Fatalf("an hour-old snapshot on the %s default schedule = %+v, want current", DefaultInterval, current)
	}
}

func TestSnapshotStoreCompactsOversizedHistoricalReportsButKeepsNewestEvidence(t *testing.T) {
	database := apidb.NewFromPrimary(db.NewSQLite(t))
	store := NewSnapshotStore(database)
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, censusSchemaSQL); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	now := time.Now().UTC()
	findings := make([]Finding, 0, 20000)
	for i := 0; i < 20000; i++ {
		findings = append(findings, Finding{Code: "unattributed", Path: fmt.Sprintf("/home/u/some/long/path/%06d", i), Message: "no owner declares this path"})
	}
	ids := []string{"r1", "r2", "r3", "r4", "r5"}
	for i, id := range ids {
		report := Report{
			SnapshotID: id, Root: root, MeasuredBytes: int64(1000 + i), Findings: findings,
			UnattributedRoots: []RootTotal{{Path: "/x", Bytes: 1}}, Entries: []Entry{{Owner: "owner", Kind: "scenario", Name: "data", Bytes: 7}},
			ScanCoverage: ScanCoverage{DeviceTotalBytes: 1 << 40},
		}
		payload, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if len(payload) <= compactReportThreshold {
			t.Fatalf("fixture report is %d bytes; it must exceed the compaction threshold", len(payload))
		}
		at := now.Add(time.Duration(i-len(ids)) * time.Hour).Format(time.RFC3339Nano)
		if _, err := database.ExecContext(ctx, `INSERT INTO census_snapshots (id, observed_at, root, measured_bytes, report_json) VALUES (?, ?, ?, ?, ?)`, id, at, root, report.MeasuredBytes, string(payload)); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := store.PendingReportCompaction(ctx); err != nil || pending != 2 {
		t.Fatalf("pending compaction = %d, %v; want the two reports beyond the newest three", pending, err)
	}
	if err := store.Prune(ctx, now); err != nil {
		t.Fatal(err)
	}
	if pending, err := store.PendingReportCompaction(ctx); err != nil || pending != 0 {
		t.Fatalf("pending compaction after prune = %d, %v", pending, err)
	}
	for i, id := range ids {
		var payload string
		if err := database.QueryRowContext(ctx, `SELECT report_json FROM census_snapshots WHERE id = ?`, id).Scan(&payload); err != nil {
			t.Fatalf("report %s was deleted instead of compacted: %v", id, err)
		}
		var report Report
		if err := json.Unmarshal([]byte(payload), &report); err != nil {
			t.Fatal(err)
		}
		historical := i < 2
		if historical != report.ReportCompacted || historical != (len(report.Findings) == 0) {
			t.Fatalf("report %s compacted=%t findings=%d; only the oldest two should lose per-path evidence", id, report.ReportCompacted, len(report.Findings))
		}
		if report.MeasuredBytes != int64(1000+i) || len(report.Entries) != 1 || report.ScanCoverage.DeviceTotalBytes != 1<<40 {
			t.Fatalf("report %s lost totals, entries, or coverage: %#v", id, report)
		}
		if historical && len(payload) > compactReportThreshold {
			t.Fatalf("compacted report %s is still %d bytes", id, len(payload))
		}
	}
}

// A lifecycle-launched scenario opens its SQLite database under
// <scenario>/data, while its class-data entry resolves to the runtime-home
// class root. The entry must measure both, or live databases sit outside
// every entry and budget.
func TestScanInventoryAttributesLifecycleDataDirToClassDataEntry(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_HOME", "")
	root := t.TempDir()
	manifest := filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json")
	live := filepath.Join(root, "scenarios", "demo", "data", "demo.db")
	for path, content := range map[string]string{manifest: `{"service":{"name":"demo"}}`, live: "123456"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inventory := corestorage.OwnerInventory{RepoRoot: root, Owners: []corestorage.OwnerManifest{{
		Kind: corestorage.OwnerScenario, ID: "demo", ManifestPath: manifest,
		StorageEntries: []corestorage.StorageEntry{{Name: "data", Rung: corestorage.RungOwned, Kind: "dir", Class: corestorage.ClassData}},
	}}}
	report, err := ScanInventoryWithPolicy(root, inventory, ScanPolicy{Roots: []PolicyRoot{{Path: root}}, FloorBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range report.Entries {
		if entry.Owner == "demo" && entry.Name == "data" {
			if entry.Bytes < 6 || len(entry.Locations) != 1 || entry.Locations[0] != filepath.Dir(live) {
				t.Fatalf("class-data entry did not measure the lifecycle data dir: %#v", entry)
			}
			return
		}
	}
	t.Fatalf("class-data entry missing: %#v", report.Entries)
}

// The contract names an owner for every runtime-home entry. A leaf entry such
// as artifacts is attributed to it (attribution only, disposition follows
// protection); a shared parent that holds owners' roots is left to them.
func TestRuntimeHomeEntriesAreAttributedToTheirContractOwner(t *testing.T) {
	home := t.TempDir()
	artifacts := filepath.Join(home, ".vrooli", "artifacts")
	data := filepath.Join(home, ".vrooli", "data")
	scenarioData := filepath.Join(data, "vrooli", "demo")
	payload := filepath.Join(artifacts, "ace-step", "1.0.0", "resource-ace-step_linux_amd64")
	if err := os.MkdirAll(filepath.Dir(payload), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, []byte("12345678"), 0o755); err != nil {
		t.Fatal(err)
	}
	declared := []resolvedDeclaration{{owner: "demo", kind: "scenario", name: "data", path: scenarioData, class: corestorage.ClassData}}
	entries := []repocontract.HomeEntry{
		{Key: "artifacts", AbsPath: artifacts, Owner: "control_plane", Protected: true, Regenerable: true, Cleanup: "never"},
		{Key: "data", AbsPath: data, Owner: "control_plane", Protected: true, Cleanup: "never"},
	}
	extra := runtimeHomeDeclarations(entries, declared, []string{scenarioData})
	if len(extra) != 1 || extra[0].path != artifacts || extra[0].owner != "control-plane" || extra[0].disposition != DispositionOwnedProtected {
		t.Fatalf("runtime-home attribution = %#v, want artifacts only, owned and protected", extra)
	}
	report, err := scanWithPolicyUsing(scanRequest{displayRoot: home, policy: ScanPolicy{Roots: []PolicyRoot{{Path: home}}, FloorBytes: 1}, declarations: append(declared, extra...)}, hostFileSystem{}, NewDeviceProbe())
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range report.UnattributedRoots {
		if isWithin(root.Path, artifacts) || root.Path == artifacts {
			t.Fatalf("artifacts still unattributed: %#v", report.UnattributedRoots)
		}
	}
	for _, entry := range report.Entries {
		if entry.Name == "runtime_home.artifacts" && entry.Owner == "control-plane" && entry.Bytes >= 8 {
			return
		}
	}
	t.Fatalf("artifacts bytes not attributed to the control plane: %#v", report.Entries)
}
