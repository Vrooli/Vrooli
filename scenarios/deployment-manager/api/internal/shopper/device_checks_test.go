package shopper

import (
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestDesktopCheckRequiresLatestPackageForVersion(t *testing.T) {
	for _, shop := range []string{"mac", "win"} {
		t.Run(shop, func(t *testing.T) {
			ctx := t.Context()
			db := testutil.OpenSQLite(t)
			_, err := db.Exec(Schema() + storepackage.Schema() + `
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock');`)
			require.NoError(t, err)
			service := New(db, nil)
			store := storepackage.Store{DB: db}
			r := storepackage.Receipt{Schema: "vrooli.desktop-package.v1", Status: "local_only", Shop: shop, App: "clock", Version: "1.2.3", CreatedAt: time.Now().UTC().Add(-time.Hour), Bytes: 42, SHA256: strings.Repeat("a", 64), Identity: "org.clock.app", Architecture: "x64", File: "package.msix", Checks: []string{"pe_x64", "store_assets", "makeappx"}}
			channel := "microsoft_store"
			if shop == "mac" {
				channel = "developer_id"
				r.Architecture, r.File = "arm64", "package.zip"
				r.Checks = []string{"bundle_identity", "arm64", "developer_id", "hardened_runtime", "stapled", "gatekeeper"}
			}
			d := DeviceRequest{DeviceScope: DeviceScope{App: r.App, Shop: shop, Profile: "p"}, Version: r.Version, Digest: r.SHA256, Channel: channel}
			open := func(want error) {
				t.Helper()
				_, err := service.OpenDeviceCheck(ctx, d, "operator")
				require.ErrorIs(t, err, want)
			}
			save := func() {
				t.Helper()
				require.NoError(t, store.Import(ctx, r.App, r.Shop, r.Version, r))
			}
			open(ErrDevicePackage)
			save()
			open(nil)
			d.Version = "2.0.0"
			open(ErrDevicePackage)
			d.Version = r.Version
			r.SHA256 = strings.Repeat("b", 64)
			r.CreatedAt = r.CreatedAt.Add(time.Minute)
			save()
			open(ErrDevicePackage)
			d.Digest = r.SHA256
			open(nil)
			if shop == "mac" {
				r.Status = "gatekeeper_refused"
				r.File = "main-executable"
				r.Checks = r.Checks[:4]
				r.SHA256 = strings.Repeat("c", 64)
				save()
				open(ErrDevicePackage)
				d.Digest = r.SHA256
				open(ErrDevicePackage)
			}
		})
	}
}

func TestRepairCheckKeepsOriginalTesterAndUpdatePath(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(Schema() + `CREATE TABLE profiles(id TEXT PRIMARY KEY,scenario TEXT); INSERT INTO profiles VALUES('p','clock'),('q','clock');`)
	require.NoError(t, err)
	service := New(db, nil)
	d := DeviceRequest{DeviceScope: DeviceScope{App: "clock", Shop: "play", Profile: "p"}, Version: "2", Digest: strings.Repeat("a", 64), Channel: "play_test"}
	first, err := service.OpenDeviceCheck(ctx, d, "owner")
	require.NoError(t, err)
	d.RecheckOf = first.ID
	d.Digest = strings.Repeat("b", 64)
	reject := func(in DeviceRequest, actor string) {
		t.Helper()
		_, err := service.OpenDeviceCheck(ctx, in, actor)
		require.ErrorIs(t, err, ErrDeviceInput)
	}
	reject(d, "owner")
	report := DeviceSubmission{DeviceScope: d.DeviceScope, ID: first.ID, DeviceObservations: DeviceObservations{Name: "Jo", System: "Android 15", Install: "passed", Launch: "passed", Access: "unchecked", Update: "failed", PreviousVersion: "1", Retained: "unchecked"}}
	_, err = service.ReportDeviceCheck(ctx, report, "tester")
	require.NoError(t, err)
	reject(d, "tester")
	other := d
	other.Profile = "q"
	reject(other, "owner")
	other = d
	other.Channel = "google_play"
	reject(other, "owner")
	other = d
	other.Digest = first.Digest
	reject(other, "owner")
	repair, err := service.OpenDeviceCheck(ctx, d, "owner")
	require.NoError(t, err)
	report.ID = repair.ID
	submit := func(actor string, want error) {
		t.Helper()
		_, err := service.ReportDeviceCheck(ctx, report, actor)
		require.ErrorIs(t, err, want)
	}
	submit("another", ErrDeviceCreator)
	report.Update = "unchecked"
	report.PreviousVersion = ""
	submit("tester", ErrDeviceInput)
	report.Update = "passed"
	report.PreviousVersion = "0"
	submit("tester", ErrDeviceInput)
	report.PreviousVersion = "1"
	report.System = "Android 14"
	submit("tester", ErrDeviceInput)
	report.System = "Android 15"
	submit("tester", nil)
	history, err := service.DeviceChecks(ctx, d.DeviceScope, "", "")
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, first.ID, history[0].RecheckOf)
	require.Equal(t, "passed", history[0].Report.Update)
	require.Equal(t, "failed", history[1].Report.Update)
	d.RecheckOf = repair.ID
	d.Digest = strings.Repeat("c", 64)
	reject(d, "owner")
}

func TestFailedUpdateBlocksRetentionRecheck(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(Schema() + `
 CREATE TABLE profiles(id TEXT PRIMARY KEY, scenario TEXT);
 INSERT INTO profiles VALUES('p','clock');`)
	require.NoError(t, err)
	service := New(db, nil)
	request := DeviceRequest{DeviceScope: DeviceScope{App: "clock", Profile: "p", Shop: "ios"}, Channel: "testflight", Version: "2", Digest: strings.Repeat("a", 64)}
	first, err := service.OpenDeviceCheck(ctx, request, "owner")
	require.NoError(t, err)
	attempt := DeviceSubmission{DeviceScope: request.DeviceScope, ID: first.ID, DeviceObservations: DeviceObservations{
		Name: "Rosa", System: "iOS 18", Install: "unchecked", Launch: "unchecked", Access: "unchecked", PreviousVersion: "1", Update: "passed", Retained: "failed",
	}}
	_, err = service.ReportDeviceCheck(ctx, attempt, "tester")
	require.NoError(t, err)

	request.Version = "3"
	request.Digest = strings.Repeat("b", 64)
	request.RecheckOf = first.ID
	next, err := service.OpenDeviceCheck(ctx, request, "owner")
	require.NoError(t, err)
	attempt.ID = next.ID
	attempt.Retained = "unchecked"
	// A successful update alone says nothing about retention.
	_, err = service.ReportDeviceCheck(ctx, attempt, "tester")
	require.ErrorIs(t, err, ErrDeviceInput)
	attempt.Update = "failed"
	attempt.PreviousVersion = "2"
	_, err = service.ReportDeviceCheck(ctx, attempt, "tester")
	require.ErrorIs(t, err, ErrDeviceInput)
	attempt.PreviousVersion = "1"
	_, err = service.ReportDeviceCheck(ctx, attempt, "tester")
	require.NoError(t, err)
	history, err := service.DeviceChecks(ctx, request.DeviceScope, "", "")
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, "failed", history[0].Report.Update)
	require.Equal(t, "unchecked", history[0].Report.Retained)
	require.Equal(t, "failed", history[1].Report.Retained)
}
