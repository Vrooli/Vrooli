package residentcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/resources"
)

func TestReconcileForwardsOnlyTheSelectedOwner(t *testing.T) {
	var out bytes.Buffer
	want := resources.ResidentReconciliation{Resource: "whisper", Action: "would_refresh", OwnerPID: 123, EdgePID: 456, WorkBytes: 400, HeldBytes: 110, PendingIdle: true}
	calls := 0
	run := func(ctx context.Context, name string, check bool) (resources.ResidentReconciliation, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil || name != want.Resource || check != (calls == 1) {
			t.Fatal("wrong owner, mode or deadline")
		}
		return want, nil
	}
	for _, args := range [][]string{{"other"}, {"--check", "other"}, {"--activation"}, {"--", "--json"}} {
		if err := reconcile(want.Resource, args, &out, run); err == nil || calls != 0 {
			t.Fatalf("unsafe arguments %v", args)
		}
	}
	if err := reconcile(want.Resource, []string{"--check", "--json"}, &out, run); err != nil {
		t.Fatal(err)
	}
	var receipt resources.ResidentReconciliation
	if err := json.NewDecoder(&out).Decode(&receipt); err != nil || receipt != want {
		t.Fatalf("receipt %+v, %v", receipt, err)
	}
	out.Reset()
	if err := reconcile(want.Resource, nil, &out, run); err != nil || !strings.Contains(out.String(), "holding 110 of 400 bytes") || calls != 2 {
		t.Fatalf("report %q, %v", out.String(), err)
	}
	out.Reset()
	refused := errors.New("protected")
	err := reconcile(want.Resource, []string{"--json"}, &out, func(context.Context, string, bool) (resources.ResidentReconciliation, error) { return want, refused })
	if !errors.Is(err, refused) || out.Len() != 0 {
		t.Fatalf("false success %q, %v", out.String(), err)
	}
}
