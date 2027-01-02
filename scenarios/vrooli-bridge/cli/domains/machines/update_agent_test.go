package machines

import (
	"os"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
)

func TestPairedAgentCLIScopesConfirmationAndPreview(t *testing.T) {
	data, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(nil, data)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cmd := range group.Subcommands {
		if cmd.Name == "update-agent" {
			found = cmd.DryRun == cliapp.DryRunHeader
		}
	}
	if !found {
		t.Fatal("paired update must support the global preview header")
	}
	target := &v1.ReviewedEnrollment{MachineId: "machine", NodeId: "node", EnrollmentGeneration: 8}
	msg := &v1.UpdatePairedAgentResponse{Enrollment: target, DryRun: true, Connected: true}
	if !confirmedUpdate(target, msg) {
		t.Fatal("preview rejected")
	}
	msg.DryRun = false
	if confirmedUpdate(target, msg) {
		t.Fatal("accepted missing build identity")
	}
	msg.BuildSha256 = strings.Repeat("a", 64)
	msg.InstalledSha256 = strings.Repeat("b", 64)
	if !confirmedUpdate(target, msg) {
		t.Fatal("current build rejected")
	}
	msg.Changed = true
	msg.Enrollment = &v1.ReviewedEnrollment{MachineId: "machine", NodeId: "node", EnrollmentGeneration: 9}
	if confirmedUpdate(target, msg) {
		t.Fatal("a new enrollment was accepted as success")
	}
	msg.Enrollment = target
	msg.Connected = false
	if confirmedUpdate(target, msg) {
		t.Fatal("an offline agent was accepted as success")
	}
}
