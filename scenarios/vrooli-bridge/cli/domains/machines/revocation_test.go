package machines

import (
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	"strings"
	"testing"
)

func TestReviewedNodeRevocationTarget(t *testing.T) {
	for _, bad := range [][2]string{{"node", ""}, {"", "1"}, {"node", "0"}, {"node", "1.2"}, {"node ", "1"}, {" node", "2"}, {"node", "-1"}} {
		if _, err := revocationTarget("machine", bad[0], bad[1]); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	target, err := revocationTarget("machine", "node", "2")
	if err != nil || target.MachineId != "" || target.GetExpectedEnrollment().GetMachineId() != "machine" || target.GetExpectedEnrollment().GetNodeId() != "node" || target.GetExpectedEnrollment().GetEnrollmentGeneration() != 2 {
		t.Fatalf("unsafe release request: %v %v", target, err)
	}
}

func TestReviewDisplaysOnlyTheCurrentVerifiedEnrollment(t *testing.T) {
	m := &v1.Machine{Id: "fixture", EnrollmentGeneration: 4, NodeLineage: []*v1.NodeLineage{{NodeId: "old", EnrollmentGeneration: 3}, {Current: true, NodeId: "current", EnrollmentGeneration: 4}}}
	if output := formatMachine(m); !strings.Contains(output, "current-node=current enrollment-generation=4") || strings.Contains(output, "old") {
		t.Fatalf("missing or ambiguous enrollment: %s", output)
	}
	m.EnrollmentGeneration++
	if output := formatMachine(m); strings.Contains(output, "current-node=") || !strings.Contains(output, "enrollment=unverified") {
		t.Fatalf("suggested a stale release: %s", output)
	}
}
