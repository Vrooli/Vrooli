package instance

import (
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"strings"
	"testing"
)

func TestRunningRentalRegistration(t *testing.T) {
	for _, provider := range []string{"digitalocean", "hetzner"} {
		for id, want := range map[string]string{"": "Billing may already be active", "linked": "Check Fleet for a live connection"} {
			r := (&handlers{}).getReport(nil, &v1.GetInstanceResponse{Instance: &v1.Instance{Id: "vm", Provider: provider, State: v1.InstanceState_INSTANCE_STATE_RUNNING, BridgeMachineId: id}})
			if !strings.Contains(strings.Join(r.NextSteps, " "), want) {
				t.Errorf("%s %s got %v", provider, id, r.NextSteps)
			}
		}
	}
}
