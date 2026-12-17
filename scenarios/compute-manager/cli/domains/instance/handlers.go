package instance

import (
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
)

type handlers struct {
	client instanceconnect.InstanceServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: instanceconnect.NewInstanceServiceClient(httpClient, baseURL)}
}

func formatInstance(item *instancev1.Instance) string {
	return describeInstance(item, time.Now())
}

func describeInstance(item *instancev1.Instance, now time.Time) string {
	state := strings.ToLower(strings.TrimPrefix(item.GetState().String(), "INSTANCE_STATE_"))
	parts := []string{item.GetId(), item.GetProvider(), item.GetRegion(), item.GetSize()}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	identity := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	summary := identity + " · " + state
	if item.GetProvider() == "operator-owned" || item.GetProvider() == "adopted-vps" {
		if item.GetState() == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
			return identity + " · disconnected · external host remains with its provider"
		}
		return summary + " · external host"
	}
	switch item.GetState() {
	case instancev1.InstanceState_INSTANCE_STATE_DESTROYED:
		if t := item.GetDestroyedAt(); t.IsValid() && !t.AsTime().IsZero() {
			summary += " " + t.AsTime().UTC().Format(time.RFC3339)
		}
		return summary + " · check settlement separately"
	case instancev1.InstanceState_INSTANCE_STATE_UNKNOWN, instancev1.InstanceState_INSTANCE_STATE_ORPHANED, instancev1.InstanceState_INSTANCE_STATE_DRAINING, instancev1.InstanceState_INSTANCE_STATE_UNSPECIFIED:
		return summary + " · release unconfirmed, charges may continue"
	}
	if t := item.GetExpiresAt(); t.IsValid() && !t.AsTime().IsZero() {
		expiry := t.AsTime().UTC()
		if !expiry.After(now) {
			return summary + " · expiry passed " + expiry.Format(time.RFC3339) + ", charges may continue"
		}
		return summary + " · expires " + expiry.Format(time.RFC3339)
	}
	return summary + " · expiry unavailable"
}
