package scenario

import (
	"testing"

	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/platform-go/managedservice"

	internal "vrooli-bridge/internal/scenario"
)

func TestOnlyTheOwnersListedCallReachesAnInstalledProgram(t *testing.T) {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	request := internal.Request{Actor: "owner", NodeID: "attic", Scenario: row.Scenario, Service: row.RPCService, Method: "Exchange", HTTPPath: row.RPCService + "/Exchange"}
	node := internal.TargetNode{ID: "attic"}
	if err := admit(scopecatalog.Catalog{}, nil, request, node); err != nil {
		t.Fatalf("the owner's list was refused: %v", err)
	}
	for name, change := range map[string]func(*internal.Request, *internal.TargetNode){
		"agent":        func(r *internal.Request, _ *internal.TargetNode) { r.Actor = "agent" },
		"revoked":      func(_ *internal.Request, n *internal.TargetNode) { n.Revoked = true },
		"other node":   func(_ *internal.Request, n *internal.TargetNode) { n.ID = "shed" },
		"other method": func(r *internal.Request, _ *internal.TargetNode) { r.Method = "Reset" },
		"other path":   func(r *internal.Request, _ *internal.TargetNode) { r.HTTPPath = "x.Y/Z" },
		"read by GET":  func(r *internal.Request, _ *internal.TargetNode) { r.HTTPMethod = "GET" },
	} {
		r, n := request, node
		change(&r, &n)
		if admit(scopecatalog.Catalog{}, nil, r, n) == nil {
			t.Errorf("%s was admitted", name)
		}
	}
}
