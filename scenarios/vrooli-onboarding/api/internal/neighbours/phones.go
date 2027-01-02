package neighbours

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	deliveryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/appdelivery"
	deliveryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/appdelivery/appdelivery_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
)

// Phones asks the app that sends alerts which phones and tablets get them.
type Phones struct {
	App
	Auth func() authn.Config
}

func (p Phones) List(ctx context.Context) ([]computers.Phone, error) {
	client, err := p.inTheNameOfThePerson(ctx, p.Auth, deliveryconnect.AppDeliveryServiceListDeviceAppsProcedure, p.ID+":read")
	if err != nil {
		return nil, err
	}
	answer, err := deliveryconnect.NewAppDeliveryServiceClient(client, client.BaseURL()).ListDeviceApps(ctx, connect.NewRequest(&deliveryv1.ListDeviceAppsRequest{}))
	if err != nil {
		return nil, err
	}
	var phones []computers.Phone
	for _, device := range answer.Msg.GetDevices() {
		if kind := device.GetKind(); kind != deliveryv1.DeviceKind_DEVICE_KIND_PHONE && kind != deliveryv1.DeviceKind_DEVICE_KIND_TABLET {
			continue
		}
		used, _ := time.Parse(time.RFC3339Nano, device.GetLastUsed()) // Not said: not shown.
		phones = append(phones, computers.Phone{Name: device.GetLabel(), LastUsed: used})
	}
	return phones, nil
}
