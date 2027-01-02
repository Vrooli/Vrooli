package surfaces

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	appwire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/appreports"
	appRPC "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/appreports/appreportsv1connect"
	pinwire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	pinRPC "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces/surfacesv1connect"
	"portal/internal/appreports"
	"portal/internal/chatauth"
	"portal/internal/pins"
)

type actorSurfaceTestVerifier struct{}

func (actorSurfaceTestVerifier) Verify(_ context.Context, token string) (identity.Principal, error) {
	if token == "expired" {
		return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "portal-test-actor", ExpiresAt: time.Now().Add(-time.Second)}, nil
	}
	if token != "actor-a" && token != "actor-b" {
		return identity.Principal{}, errors.New("unknown test token")
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: token, ExpiresAt: time.Now().Add(time.Minute)}, nil
}

var _ authn.TokenVerifier = actorSurfaceTestVerifier{}

type actorSurfaceTestSender struct{ calls int }

func (s *actorSurfaceTestSender) Send(context.Context, string, string, string, string, string, string) (appreports.Notification, error) {
	s.calls++
	return appreports.Notification{ID: "isolated-test-notification"}, nil
}

func actorSurfaceRequest[T any](message *T, token string) *connect.Request[T] {
	request := connect.NewRequest(message)
	if token != "" {
		request.Header().Set("Authorization", "Bearer "+token)
	}
	return request
}

// Related to OT-P0-007's authenticated owner-control boundary. This harness
// provides API-flow evidence only; it does not close OT-P0-007 or any EMB case.
func TestActorPinAndReportHTTPFlowsUseIsolatedDatabaseAndScope(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(pins.Schema),
		database.SchemaProviderFunc(appreports.Schema),
	); err != nil {
		t.Fatal(err)
	}
	now := time.Now
	interceptor := connect.WithInterceptors(chatauth.New(actorSurfaceTestVerifier{}, now))
	router := http.NewServeMux()
	pinService := pins.NewService(pins.NewSQLiteRepository(db), now)
	path, handler := pinRPC.NewApplicationPinServiceHandler(&applicationPinsHandler{service: pinService}, interceptor)
	router.Handle(path, handler)
	sender := &actorSurfaceTestSender{}
	reportService := appreports.NewService(appreports.Config{
		Repository:      appreports.NewSQLiteRepository(db),
		Notifications:   sender,
		ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://app-monitor.example/", nil },
		BuildScreenshotURL: func(_ context.Context, id, _ string) (string, error) {
			return "https://portal.example/test-report/" + id, nil
		},
	})
	path, handler = appRPC.NewApplicationReportServiceHandler(&appReportHandler{service: reportService}, interceptor)
	router.Handle(path, handler)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	pinsA := pinRPC.NewApplicationPinServiceClient(server.Client(), server.URL)
	listed, err := pinsA.ListPinnedApplications(ctx, actorSurfaceRequest(&pinwire.ListPinnedApplicationsRequest{}, "actor-a"))
	if err != nil || len(listed.Msg.GetApplications()) != 0 {
		t.Fatalf("initial actor pin read: result=%v err=%v", listed, err)
	}
	pinned, err := pinsA.SetPinnedApplication(ctx, actorSurfaceRequest(&pinwire.SetPinnedApplicationRequest{Scenario: "app-monitor", Pinned: true}, "actor-a"))
	if err != nil || len(pinned.Msg.GetApplications()) != 1 || pinned.Msg.GetApplications()[0].GetScenario() != "app-monitor" {
		t.Fatalf("actor pin write in isolated DB: result=%v err=%v", pinned, err)
	}
	// Recreate the API handler and repository over the same per-test file.
	restartedPinRouter := http.NewServeMux()
	restartedPinPath, restartedPinHandler := pinRPC.NewApplicationPinServiceHandler(&applicationPinsHandler{service: pins.NewService(pins.NewSQLiteRepository(db), now)}, interceptor)
	restartedPinRouter.Handle(restartedPinPath, restartedPinHandler)
	restartedPinServer := httptest.NewServer(restartedPinRouter)
	t.Cleanup(restartedPinServer.Close)
	restartedPinsA := pinRPC.NewApplicationPinServiceClient(restartedPinServer.Client(), restartedPinServer.URL)
	restartedPinsB := pinRPC.NewApplicationPinServiceClient(restartedPinServer.Client(), restartedPinServer.URL)
	readback, err := restartedPinsA.ListPinnedApplications(ctx, actorSurfaceRequest(&pinwire.ListPinnedApplicationsRequest{}, "actor-a"))
	if err != nil || len(readback.Msg.GetApplications()) != 1 || readback.Msg.GetApplications()[0].GetScenario() != "app-monitor" {
		t.Fatalf("same-actor pin readback: result=%v err=%v", readback, err)
	}
	foreignRead, err := restartedPinsB.ListPinnedApplications(ctx, actorSurfaceRequest(&pinwire.ListPinnedApplicationsRequest{}, "actor-b"))
	if err != nil || len(foreignRead.Msg.GetApplications()) != 0 {
		t.Fatalf("foreign actor saw another pin: result=%v err=%v", foreignRead, err)
	}
	for _, token := range []string{"", "invalid", "expired"} {
		_, err := pinsA.ListPinnedApplications(ctx, actorSurfaceRequest(&pinwire.ListPinnedApplicationsRequest{}, token))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("pin read token %q got code %v, want unauthenticated", token, connect.CodeOf(err))
		}
	}
	_, err = pinsA.SetPinnedApplication(ctx, actorSurfaceRequest(&pinwire.SetPinnedApplicationRequest{Scenario: "app-monitor", Pinned: true}, ""))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous pin mutation got %v, want unauthenticated", connect.CodeOf(err))
	}

	reports := appRPC.NewApplicationReportServiceClient(server.Client(), server.URL)
	request := &appwire.SubmitRequest{
		ReportId: "123e4567-e89b-42d3-a456-426614174000", Scenario: "app-monitor", OwnerUrl: "https://app-monitor.example/",
		InstanceVariant: "live", Severity: "normal", Title: "Isolated API fixture", Description: "This fixture exists only in a temporary test database.",
		ScreenshotPng: []byte{137, 'P', 'N', 'G', 13, 10, 26, 10},
	}
	_, err = reports.Submit(ctx, actorSurfaceRequest(request, ""))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous report submit got %v, want unauthenticated", connect.CodeOf(err))
	}
	submitted, err := reports.Submit(ctx, actorSurfaceRequest(request, "actor-a"))
	if err != nil || submitted.Msg.GetStatus() != "submitted" || submitted.Msg.GetScenario() != "app-monitor" {
		t.Fatalf("authenticated report fixture submission: result=%v err=%v", submitted, err)
	}
	// Recreate the service over the same per-test file to verify readback without
	// repeating Submit or sending through the Notification Hub.
	restartedReportService := appreports.NewService(appreports.Config{
		Repository:      appreports.NewSQLiteRepository(db),
		Notifications:   sender,
		ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://app-monitor.example/", nil },
		BuildScreenshotURL: func(_ context.Context, id, _ string) (string, error) {
			return "https://portal.example/test-report/" + id, nil
		},
	})
	restartedReportRouter := http.NewServeMux()
	restartedReportPath, restartedReportHandler := appRPC.NewApplicationReportServiceHandler(&appReportHandler{service: restartedReportService}, interceptor)
	restartedReportRouter.Handle(restartedReportPath, restartedReportHandler)
	restartedReportServer := httptest.NewServer(restartedReportRouter)
	t.Cleanup(restartedReportServer.Close)
	restartedReportsA := appRPC.NewApplicationReportServiceClient(restartedReportServer.Client(), restartedReportServer.URL)
	restartedReportsB := appRPC.NewApplicationReportServiceClient(restartedReportServer.Client(), restartedReportServer.URL)
	got, err := restartedReportsA.Get(ctx, actorSurfaceRequest(&appwire.GetRequest{ReportId: request.GetReportId()}, "actor-a"))
	if err != nil || got.Msg.GetReportId() != request.GetReportId() || got.Msg.GetStatus() != "submitted" {
		t.Fatalf("same-actor report receipt readback: result=%v err=%v", got, err)
	}
	_, err = restartedReportsB.Get(ctx, actorSurfaceRequest(&appwire.GetRequest{ReportId: request.GetReportId()}, "actor-b"))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("foreign actor report read got %v, want not found", connect.CodeOf(err))
	}
	_, err = reports.Get(ctx, actorSurfaceRequest(&appwire.GetRequest{ReportId: request.GetReportId()}, ""))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous report read got %v, want unauthenticated", connect.CodeOf(err))
	}
	for _, token := range []string{"invalid", "expired"} {
		_, err := reports.Get(ctx, actorSurfaceRequest(&appwire.GetRequest{ReportId: request.GetReportId()}, token))
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("report read token %q got code %v, want unauthenticated", token, connect.CodeOf(err))
		}
	}
	if sender.calls != 1 {
		t.Fatalf("report fixture expected one isolated fake delivery, got %d", sender.calls)
	}
}
