package surfaces

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	appwire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/appreports"
	pinwire "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	"portal/internal/appreports"
	"portal/internal/pins"
)

func TestDurableOwnerSurfacesRequireAuthenticatedActorIdentity(t *testing.T) {
	pinHandler := &applicationPinsHandler{service: pins.NewService(nil, nil)}
	if _, err := pinHandler.ListPinnedApplications(context.Background(), connect.NewRequest(&pinwire.ListPinnedApplicationsRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous pin query code=%v err=%v", connect.CodeOf(err), err)
	}
	if _, err := pinHandler.SetPinnedApplication(context.Background(), connect.NewRequest(&pinwire.SetPinnedApplicationRequest{Scenario: "notes", Pinned: true})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous pin mutation code=%v err=%v", connect.CodeOf(err), err)
	}
	reportHandler := &appReportHandler{service: appreports.NewService(appreports.Config{})}
	if _, err := reportHandler.Submit(context.Background(), connect.NewRequest(&appwire.SubmitRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous report code=%v err=%v", connect.CodeOf(err), err)
	}
	if _, err := reportHandler.Get(context.Background(), connect.NewRequest(&appwire.GetRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous receipt read code=%v err=%v", connect.CodeOf(err), err)
	}
}
