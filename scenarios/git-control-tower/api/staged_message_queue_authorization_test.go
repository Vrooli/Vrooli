// [REQ:GCT-OT-P1-002]
package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"git-control-tower/internal/policygate"
	"github.com/vrooli/cli-core/cliutil"
)

func TestQueueQuickRequiresVerifiedHuman(t *testing.T) {
	tests := []struct {
		name    string
		ctx     context.Context
		allowed bool
	}{
		{name: "missing principal", ctx: context.Background()},
		{name: "verified agent", ctx: policygate.WithPrincipal(context.Background(), policygate.Principal{Kind: cliutil.CallerKindVrooliAgent, Subject: "agent", Verified: true})},
		{name: "unverified human", ctx: policygate.WithPrincipal(context.Background(), policygate.Principal{Kind: cliutil.CallerKindHuman, Subject: "operator"})},
		{name: "verified human", ctx: policygate.WithPrincipal(context.Background(), policygate.Principal{Kind: cliutil.CallerKindHuman, Subject: "operator", Verified: true}), allowed: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := requireQueueQuickHuman(test.ctx)
			if test.allowed && err != nil {
				t.Fatalf("verified human denied: %v", err)
			}
			if !test.allowed && connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("unauthorized caller error=%v, want permission denied", err)
			}
		})
	}
}
