package channelmanager

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	contentdesk "channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	channelmanagerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	channelmanagerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
	_ "modernc.org/sqlite"
)

// This PP9 audit fixture proves the current manual recovery boundary: a
// failed Content Desk handoff is durable across a store reopen and can be
// retried by a later explicit call. It does not claim automatic replay.
func TestReleaseOutcomeDeliveryFailureSurvivesRestartAndManualRetry(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "channel-manager.db")
	openStore := func() (*sql.DB, core.Store) {
		t.Helper()
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(core.Schema()); err != nil {
			db.Close()
			t.Fatal(err)
		}
		return db, core.NewStore(db)
	}

	ctx := context.Background()
	db, store := openStore()
	service, err := core.New([]core.Platform{{ID: "synthetic", DailyCeiling: 2, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.CreateIdentity(core.Identity{ID: "synthetic-identity", PlatformID: "synthetic", Purpose: "fixture", EnvironmentRef: "test://env", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	receipt, err := service.ReleaseWithOptions("synthetic-identity", "main", "synthetic-draft", "synthetic-release-key", core.ReleaseOptions{DraftRevisionID: "approved-revision-1"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteRelease(receipt.ActionID, "synthetic-post", "https://example.test/synthetic", "not_requested", "", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, service); err != nil {
		t.Fatal(err)
	}

	failed := &deliveryStub{err: errors.New("synthetic content desk unavailable")}
	firstServer := httptest.NewServer(mountDeliveryModule(t, service, store, failed))
	client := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, firstServer.URL)
	_, err = client.DeliverReleaseOutcome(ctx, connect.NewRequest(&channelmanagerv1.DeliverReleaseOutcomeRequest{ReleaseId: receipt.ID}))
	if err == nil {
		firstServer.Close()
		t.Fatal("expected synthetic receiver outage")
	}
	firstServer.Close()
	if got := service.Releases["synthetic-release-key"].DeliveryStatus; got != "pending" {
		db.Close()
		t.Fatalf("failed delivery status=%q, want pending", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen the file-backed source store and reconstruct the service as a
	// restarted Channel Manager process would.
	db, store = openStore()
	defer db.Close()
	restarted, err := core.New([]core.Platform{{ID: "synthetic", DailyCeiling: 2, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Load(ctx, restarted); err != nil {
		t.Fatal(err)
	}
	pending := restarted.Releases["synthetic-release-key"]
	if pending == nil || pending.DeliveryStatus != "pending" || pending.DeliveryError == "" || pending.DeliveryError == "synthetic content desk unavailable" || pending.DraftRevisionID != "approved-revision-1" {
		t.Fatalf("failed delivery did not survive reopen with exact draft binding: %+v", pending)
	}

	recovered := &deliveryStub{}
	secondServer := httptest.NewServer(mountDeliveryModule(t, restarted, store, recovered))
	defer secondServer.Close()
	retryClient := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, secondServer.URL)
	if _, err := retryClient.DeliverReleaseOutcome(ctx, connect.NewRequest(&channelmanagerv1.DeliverReleaseOutcomeRequest{ReleaseId: receipt.ID})); err != nil {
		t.Fatal(err)
	}
	if recovered.release.ReceiptID != receipt.ID || recovered.release.DraftID != "synthetic-draft" {
		t.Fatalf("manual retry delivered unexpected release: %+v", recovered.release)
	}
	if err := store.Load(ctx, restarted); err != nil {
		t.Fatal(err)
	}
	if got := restarted.Releases["synthetic-release-key"].DeliveryStatus; got != "delivered" {
		t.Fatalf("delivery status after explicit retry=%q, want delivered", got)
	}
}

func mountDeliveryModule(t *testing.T, service *core.Service, store core.Store, deliverer contentdesk.Deliverer) http.Handler {
	t.Helper()
	router := mux.NewRouter()
	moduleWithDeliverer(service, store, deliverer).Mount(router)
	return router
}
