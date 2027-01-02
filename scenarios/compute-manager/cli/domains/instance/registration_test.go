package instance

import (
	"strings"
	"testing"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestRunningWithoutBridgeWarnsBeforeAnotherOrder(t *testing.T) {
	for id, want := range map[string]string{"": "may already charge", "linked": ""} {
		r := (&handlers{}).getReport(nil, &v1.GetInstanceResponse{Instance: &v1.Instance{Id: "vm", Provider: "one", State: v1.InstanceState_INSTANCE_STATE_RUNNING, BridgeMachineId: id}})
		if got := strings.Join(r.NextSteps, " "); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%q got %q", id, got)
		}
	}
}
