package neighbours

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	deliveryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/appdelivery"
	deliveryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/appdelivery/appdelivery_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
)

// hubStandIn is Notification Hub as its contract describes it.
type hubStandIn struct {
	deliveryconnect.UnimplementedAppDeliveryServiceHandler
}

func (hubStandIn) ListDeviceApps(_ context.Context, request *connect.Request[deliveryv1.ListDeviceAppsRequest]) (*connect.Response[deliveryv1.ListDeviceAppsResponse], error) {
	if request.Header().Get("X-Vrooli-Local-Session") != personProof {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("who are you"))
	}
	return connect.NewResponse(&deliveryv1.ListDeviceAppsResponse{Devices: []*deliveryv1.DeviceApps{
		{Label: "iPhone", Kind: deliveryv1.DeviceKind_DEVICE_KIND_PHONE, LastUsed: "2026-12-24T10:00:00Z"},
		{Label: "Mac", Kind: deliveryv1.DeviceKind_DEVICE_KIND_COMPUTER},
		{Label: "Android phone, says its name only", LastUsed: "2026-12-24T10:00:00Z"},
		{Label: "Tablet", Kind: deliveryv1.DeviceKind_DEVICE_KIND_TABLET, LastUsed: "long ago"},
	}}), nil
}

func TestPhonesAreWhatTheHubCallsAPhone(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(deliveryconnect.NewAppDeliveryServiceHandler(hubStandIn{}))
	hub := served(t, mux)
	signed := func() authn.Config {
		return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(personProof, "x:write")}}
	}
	var phones []computers.Phone
	err := asked(t, personProof, func(ctx context.Context) (err error) {
		phones, err = Phones{App: hub, Auth: signed}.List(ctx)
		return err
	})
	if err != nil || len(phones) != 2 || phones[0].Name != "iPhone" || phones[0].LastUsed.Format(time.DateOnly) != "2026-12-24" || phones[1].Name != "Tablet" || !phones[1].LastUsed.IsZero() {
		t.Fatalf("phones = %v, %v", phones, err)
	}
	if phones, err := (Phones{App: hub, Auth: signed}).List(t.Context()); err == nil {
		t.Errorf("without a person: %v", phones)
	}
}
