package hostreboot

import (
	"context"
	"testing"
)

func TestStewardRequiresCompleteExactDrainReceipt(t *testing.T) {
	for _, receipt := range []string{
		`{"operation_id":"wrong","fenced":true,"drained":true,"active":[]}`,
		`{"operation_id":"op","fenced":false,"drained":true,"active":[]}`,
		`{"operation_id":"op","fenced":true,"drained":true}`,
		`{"operation_id":"op","fenced":true,"drained":true,"active":["planner"]}`,
		`{"operation_id":"op","fenced":true,"drained":false,"active":[]}`,
	} {
		p := stewardParticipant{run: func(context.Context, ...string) ([]byte, error) { return []byte(receipt), nil }}
		if _, err := p.prepare(context.Background(), Intent{ID: "op"}); err == nil {
			t.Errorf("accepted incomplete receipt: %s", receipt)
		}
	}

	p := stewardParticipant{run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] != "drain" || args[1] != "op" {
			t.Fatalf("unexpected steward invocation %v", args)
		}
		return []byte(`{"operation_id":"op","fenced":true,"drained":true,"active":[]}`), nil
	}}
	if _, err := p.prepare(context.Background(), Intent{ID: "op"}); err != nil {
		t.Fatal(err)
	}
}
