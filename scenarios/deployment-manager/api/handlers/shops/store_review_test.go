package shops_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/handlers/shops"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/shopper"
	domain "deployment-manager/internal/shops"
	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestDashboardNeverOpensTheShop(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	require.NoError(t, modules.Initialize(ctx, db))
	_, err := db.Exec("INSERT INTO profiles(id,name,scenario) VALUES('p','Clock','clock'),('second','Clock','clock')")
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	router := mux.NewRouter()
	(&shops.Handler{Catalog: catalog, Listings: listing.New(db), Ledger: domain.Ledger{DB: db}}).RegisterRoutes(router)
	view := func(profile, shop string) shops.View {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/shops?app=clock&profile="+profile, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		var data struct {
			Shops []shops.View `json:"shops"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &data))
		for _, v := range data.Shops {
			if v.ID == shop {
				return v
			}
		}
		t.Fatalf("missing shop %s", shop)
		return shops.View{}
	}
	store := storepackage.Store{DB: db}
	target := storepackage.Target{App: "clock", Profile: "p", Shop: "play"}
	update := storepackage.Submission{Version: "1.2.3", Digest: strings.Repeat("a", 64), Reference: "store-12"}
	for i, stage := range []string{"preparing", "submitted", "in_review", "changes_requested", "submitted", "approved", "release_requested", "released"} {
		update.Stage = stage
		update.Reason = ""
		if stage == "changes_requested" {
			update.Reason = "access"
		}
		rec, err := store.RecordSubmission(ctx, target, "operator", int64(i), update)
		require.NoError(t, err)
		got := view("p", "play")
		require.Equal(t, rec, got.StoreReview.Latest)
		require.Equal(t, "none", got.State)
		require.Empty(t, got.Actions)
		require.Empty(t, got.Version)
		require.Empty(t, got.ApprovalID)
		require.Empty(t, got.Digest)
		require.Nil(t, got.Receipt)
	}
	require.Nil(t, view("p", "chrome").StoreReview)
	require.Nil(t, view("p", "mac").StoreReview)
	for _, profile := range []string{"", "second", "bogus"} {
		require.Nil(t, view(profile, "play").StoreReview.Latest)
	}
	require.Nil(t, view("p", "ios").StoreReview.Latest)
	test := shopper.New(db, nil)
	mas := storepackage.Target{App: "clock", Profile: "p", Shop: "mas"}
	macRecord, err := store.RecordSubmission(ctx, mas, "operator", 0, update)
	require.NoError(t, err)
	require.Equal(t, macRecord, view("p", "mac").MacAppStore.Latest)
	require.Nil(t, view("p", "mac").StoreReview)
	scope := shopper.DeviceScope{App: "clock", Profile: "p", Shop: "mas"}
	request := shopper.DeviceRequest{DeviceScope: scope, Version: update.Version, Digest: update.Digest, Channel: "developer_id"}
	_, err = test.OpenDeviceCheck(ctx, request, "creator")
	require.ErrorIs(t, err, shopper.ErrDeviceInput)
	request.Channel = "mac_app_store"
	_, err = test.OpenDeviceCheck(ctx, request, "creator")
	require.NoError(t, err)
	require.Equal(t, 1, view("p", "mac").MacAppStore.Checks.Pending)
	require.Nil(t, view("p", "ios").StoreReview.Latest)
	for _, item := range []struct{ profile, channel, digest, outcome string }{
		{"p", "play_test", update.Digest, "passed"},
		{"second", "google_play", update.Digest, "passed"},
		{"p", "google_play", strings.Repeat("b", 64), "passed"},
		{"p", "google_play", update.Digest, "passed"},
		{"p", "google_play", update.Digest, ""},
		{"p", "google_play", update.Digest, "failed"},
	} {
		scope := shopper.DeviceScope{App: target.App, Profile: item.profile, Shop: "play"}
		request := shopper.DeviceRequest{DeviceScope: scope, Version: update.Version, Digest: item.digest, Channel: item.channel}
		c, err := test.OpenDeviceCheck(ctx, request, "creator")
		require.NoError(t, err)
		if item.outcome != "" {
			obs := shopper.DeviceObservations{Name: "Tester", System: "Android", Install: "passed", Launch: item.outcome, Access: "passed", Update: "unchecked", Retained: "unchecked"}
			_, err = test.ReportDeviceCheck(ctx, shopper.DeviceSubmission{DeviceScope: scope, ID: c.ID, DeviceObservations: obs}, "tester")
			require.NoError(t, err)
		}
	}
	got := view("p", "play")
	require.Equal(t, &shopper.StoreChecks{Pending: 1, Reports: 2, Installs: 1, Failures: 1}, got.StoreReview.Checks)
	require.Equal(t, "none", got.State)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM shop_calls").Scan(&count))
	require.Zero(t, count)
	target.Shop = "win"
	update.Stage = "submitted"
	receipt := storepackage.Receipt{Schema: "vrooli.desktop-package.v1", Status: "local_only", Shop: "win", App: "clock", Version: update.Version, CreatedAt: time.Now().UTC(), Bytes: 42, SHA256: update.Digest, Identity: "org.clock.app", Architecture: "x64", File: "package.msix", Checks: []string{"pe_x64", "store_assets", "makeappx"}}
	require.NoError(t, store.Import(ctx, target.App, target.Shop, update.Version, receipt))
	_, err = store.RecordSubmission(ctx, target, "operator", 0, update)
	require.NoError(t, err)
	update.Digest = strings.Repeat("c", 64)
	_, err = store.RecordSubmission(ctx, target, "operator", 1, update)
	require.ErrorIs(t, err, storepackage.ErrMSIX)
	require.Equal(t, receipt.SHA256, view("p", "win").StoreReview.Latest.Digest)
	update.Stage, update.Digest = "released", receipt.SHA256
	_, err = store.RecordSubmission(ctx, target, "operator", 1, update)
	require.NoError(t, err)
	windows := shopper.DeviceScope{App: target.App, Profile: target.Profile, Shop: "win"}
	c, err := test.OpenDeviceCheck(ctx, shopper.DeviceRequest{DeviceScope: windows, Version: update.Version, Digest: update.Digest, Channel: "microsoft_store"}, "creator")
	require.NoError(t, err)
	// An update can succeed on a previously used PC. That is neither a
	// clean installation nor a product defect.
	obs := shopper.DeviceObservations{
		Name: "Tester", System: "Windows", Install: "passed", Launch: "passed", Access: "passed",
		Update: "passed", Retained: "passed", PreviousVersion: "1.2.2",
		DesktopObservations: &shopper.DesktopObservations{CleanStart: "failed", Identity: "passed", Integrity: "passed", NoWarning: "passed", Unattended: "passed"},
	}
	_, err = test.ReportDeviceCheck(ctx, shopper.DeviceSubmission{DeviceScope: windows, ID: c.ID, DeviceObservations: obs}, "tester")
	require.NoError(t, err)
	require.Equal(t, &shopper.StoreChecks{Reports: 1, Updates: 1}, view("p", "win").StoreReview.Checks)
	_, err = db.Exec("UPDATE shopper_device_checks SET report='{}' WHERE digest=? AND report IS NOT NULL", strings.Repeat("b", 64))
	require.NoError(t, err)
	require.NotNil(t, view("p", "play").StoreReview.Checks)
	_, err = db.Exec("UPDATE shopper_device_checks SET report='{}' WHERE digest=? AND report IS NOT NULL", receipt.SHA256)
	require.NoError(t, err)
	require.Nil(t, view("p", "play").StoreReview.Checks)
}
