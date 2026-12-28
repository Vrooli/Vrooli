package profiles

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	schema "deployment-manager/internal/profiles"
	"deployment-manager/internal/testutil"
	"github.com/DATA-DOG/go-sqlmock"
)

func newSQLMock(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

func profileRows(id string) *sqlmock.Rows {
	return profileRowsWithJSON(id, []byte(`[]`), []byte(`[]`), []byte(`[]`), []byte(`{}`))
}

func profileRowsWithJSON(id string, tiers, swaps, secrets, settings []byte) *sqlmock.Rows {
	now := time.Now()
	return sqlmock.NewRows([]string{"id", "name", "scenario", "tiers", "swaps", "secrets", "settings", "version", "created_at", "updated_at", "created_by", "updated_by"}).
		AddRow(id, "Demo", "demo", tiers, swaps, secrets, settings, 1, now, now, "test", "test")
}

func TestSQLRepositoryCoreProfileOperations(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewSQLRepository(db)
	ctx := context.Background()
	getQuery := regexp.QuoteMeta("SELECT id, name, scenario, tiers, swaps, secrets, settings, version, created_at, updated_at, created_by, updated_by")
	mock.ExpectQuery(getQuery).WithArgs("p1").WillReturnRows(profileRows("p1"))
	got, err := repo.Get(ctx, "p1")
	if err != nil || got == nil || got.Scenario != "demo" {
		t.Fatalf("get: %+v %v", got, err)
	}
	mock.ExpectQuery(getQuery).WithArgs("missing").WillReturnError(sql.ErrNoRows)
	if got, err := repo.Get(ctx, "missing"); err != nil || got != nil {
		t.Fatalf("missing get: %+v %v", got, err)
	}
	profile := &Profile{ID: "p1", Name: "Demo", Scenario: "demo", Tiers: []string{"desktop"}, Swaps: []Swap{}, Secrets: []string{}, Settings: map[string]interface{}{}}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO profiles")).WithArgs("p1", "Demo", "demo", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO profile_versions")).WithArgs("p1", "Demo", "demo", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if id, err := repo.Create(ctx, profile); err != nil || id != "p1" {
		t.Fatalf("create: %q %v", id, err)
	}
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM profiles")).WithArgs("p1").WillReturnResult(sqlmock.NewResult(0, 1))
	if deleted, err := repo.Delete(ctx, "p1"); err != nil || !deleted {
		t.Fatalf("delete: %v %v", deleted, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryRejectsMalformedProfileJSON(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewSQLRepository(db)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id, name, scenario, tiers, swaps, secrets, settings, version, created_at, updated_at, created_by, updated_by")).WithArgs("corrupt").WillReturnRows(
		profileRowsWithJSON("corrupt", []byte(`{"broken":`), []byte(`[]`), []byte(`[]`), []byte(`{}`)),
	)
	if _, err := repo.Get(context.Background(), "corrupt"); err == nil {
		t.Fatal("malformed profile JSON was accepted")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryListUpdateAndVersions(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewSQLRepository(db)
	ctx := context.Background()
	listQuery := regexp.QuoteMeta("SELECT id, name, scenario, tiers, swaps, secrets, settings, version, created_at, updated_at, created_by, updated_by")
	mock.ExpectQuery(listQuery).WillReturnRows(profileRows("p1"))
	profiles, err := repo.List(ctx)
	if err != nil || len(profiles) != 1 || profiles[0].ID != "p1" {
		t.Fatalf("list = %#v, %v", profiles, err)
	}
	mock.ExpectQuery(listQuery).WithArgs("p1").WillReturnRows(profileRows("p1"))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE profiles")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), 2, "p1", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO profile_versions")).WithArgs("p1", 2, "Demo", "demo", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	updated, err := repo.Update(ctx, "p1", map[string]interface{}{"tiers": []string{"desktop", "mobile"}, "settings": map[string]interface{}{"a": true}})
	if err != nil || updated == nil {
		t.Fatalf("update = %#v, %v", updated, err)
	}
	tiers, _ := updated.Tiers.([]string)
	if updated.Version != 2 || len(tiers) != 2 {
		t.Fatalf("updated profile = %#v", updated)
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM profiles")).WithArgs("p1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("p1"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT profile_id, version, name, scenario, tiers, swaps, secrets, settings, created_at, created_by, COALESCE(change_description, '')")).WithArgs("p1").WillReturnRows(sqlmock.NewRows([]string{"profile_id", "version", "name", "scenario", "tiers", "swaps", "secrets", "settings", "created_at", "created_by", "change_description"}).AddRow("p1", 1, "Demo", "demo", []byte(`[]`), []byte(`[]`), []byte(`[]`), []byte(`{}`), time.Now(), "system", "created"))
	versions, err := repo.GetVersions(ctx, "p1")
	if err != nil || len(versions) != 1 || versions[0].ChangeDescription != "created" {
		t.Fatalf("versions = %#v, %v", versions, err)
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM profiles")).WithArgs("missing").WillReturnError(sql.ErrNoRows)
	if versions, err := repo.GetVersions(ctx, "missing"); err != nil || len(versions) != 0 {
		t.Fatalf("missing versions = %#v, %v", versions, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryRollsBackProfileUpdateWhenHistoryFails(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewSQLRepository(db)
	getQuery := regexp.QuoteMeta("SELECT id, name, scenario, tiers, swaps, secrets, settings, version, created_at, updated_at, created_by, updated_by")
	mock.ExpectQuery(getQuery).WithArgs("p1").WillReturnRows(profileRows("p1"))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE profiles")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), 2, "p1", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO profile_versions")).WithArgs("p1", 2, "Demo", "demo", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnError(errors.New("history unavailable"))
	mock.ExpectRollback()
	if _, err := repo.Update(context.Background(), "p1", map[string]interface{}{"settings": map[string]interface{}{"changed": true}}); err == nil {
		t.Fatal("profile update succeeded after history persistence failure")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSQLRepositoryRejectsUpdateAfterStoredVersionChanges(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := NewSQLRepository(db)
	getQuery := regexp.QuoteMeta("SELECT id, name, scenario, tiers, swaps, secrets, settings, version, created_at, updated_at, created_by, updated_by")
	mock.ExpectQuery(getQuery).WithArgs("p1").WillReturnRows(profileRows("p1"))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("WHERE id = $6 AND version = $7")).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), 2, "p1", 1).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	_, err := repo.Update(context.Background(), "p1", map[string]interface{}{"settings": map[string]interface{}{"changed": true}})
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("stale update error = %v, want ErrVersionConflict", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStalePlanCannotOverwriteNewerSettings(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT id, name, scenario").WithArgs("p1").WillReturnRows(profileRows("p1"))
	_, err := NewSQLRepository(db).Update(context.Background(), "p1", map[string]any{"expected_version": 2, "opening_shops": []string{"website"}})
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("want conflict before write, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPlanPatchPreservesSettingsInProfileAndHistory(t *testing.T) {
	db, mock := newSQLMock(t)
	empty := []byte("[]")
	before := []byte(`{"other":{"nested":true},"opening_shops":["ios"]}`)
	after := []byte(`{"opening_shops":["website"],"other":{"nested":true}}`)
	mock.ExpectQuery("SELECT id, name, scenario").WithArgs("p1").WillReturnRows(profileRowsWithJSON("p1", empty, empty, empty, before))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE profiles").WithArgs(empty, empty, empty, after, 2, "p1", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO profile_versions").WithArgs("p1", 2, "Demo", "demo", empty, empty, empty, after).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	updated, err := NewSQLRepository(db).Update(context.Background(), "p1", map[string]any{"expected_version": 1, "opening_shops": []string{"website"}})
	if err != nil || updated.Version != 2 {
		t.Fatalf("update %v: %v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPlanReadsLegacyAndPlainSettings(t *testing.T) {
	for _, raw := range []string{
		`{"fields":{"opening_shops":{"list_value":{"values":[{"string_value":"ios"}]}},"other":{"bool_value":true}}}`,
		`{"opening_shops":["ios"],"other":true}`,
	} {
		var settings any
		if err := decodeSettings([]byte(raw), &settings); err != nil {
			t.Fatal(err)
		}
		obj := settings.(map[string]any)
		if obj["other"] != true || obj["opening_shops"].([]any)[0] != "ios" {
			t.Fatal(obj)
		}
		obj["opening_shops"] = []string{"website"}
		msg := SettingsMessage(obj)
		if msg.Fields["opening_shops"].GetListValue().Values[0].GetStringValue() != "website" || !msg.Fields["other"].GetBoolValue() {
			t.Fatal(msg)
		}
	}
}

func TestSetupProfilesUseExactIDsOnSQLite(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(schema.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewSQLRepository(db)
	for _, preset := range []string{"desktop", "cloud", "web-console/staging", "plugin"} {
		profile, err := StartProfile("web-console", "Aquila", preset)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Create(ctx, profile); err != nil {
			t.Fatal(err)
		}
		want := 1
		if preset == "plugin" {
			want = 0
		}
		if app, count, err := repo.GetScenarioAndTier(ctx, profile.ID); err != nil || app != "web-console" || count != want {
			t.Fatalf("signing: %s %d %v", app, count, err)
		}
		if swaps, err := repo.GetSwaps(ctx, profile.ID); err != nil || len(swaps) != 0 {
			t.Fatalf("new swaps: %+v %v", swaps, err)
		}
	}
	if deleted, err := repo.Delete(ctx, "Aquila"); err != nil || deleted {
		t.Fatalf("ambiguous delete %t %v", deleted, err)
	}
	if _, err := db.Exec("UPDATE profiles SET name=?, swaps=? WHERE id=?", CloudStagingProfile, `[{"from":"postgres","to":"sqlite"}]`, "profile-web-console-desktop"); err != nil {
		t.Fatal(err)
	}
	if deleted, err := repo.Delete(ctx, CloudStagingProfile); err != nil || !deleted {
		t.Fatalf("exact delete %t %v", deleted, err)
	}
	if profiles, err := repo.List(ctx); err != nil || len(profiles) != 3 {
		t.Fatalf("namesake lost: %v %v", profiles, err)
	}
	if swaps, err := repo.GetSwaps(ctx, "profile-web-console-desktop"); err != nil || len(swaps) != 1 || swaps[0].To != "sqlite" {
		t.Fatalf("legacy swaps: %v %v", swaps, err)
	}
	if _, err := repo.GetSwaps(ctx, "missing"); err != ErrNotFound {
		t.Fatal(err)
	}
	if _, _, err := repo.GetScenarioAndTier(ctx, "missing"); err != ErrNotFound {
		t.Fatal(err)
	}
}
