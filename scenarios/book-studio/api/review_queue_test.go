package main

import (
	"context"
	"io"
	"testing"
)

func TestPendingConcepts(t *testing.T) {
	for _, tc := range []struct {
		payload string
		count   int
		invalid bool
	}{
		{`{"concepts":[{"review":{"state":"awaiting"}},{"review":{"state":"attention"}},{"review":{"state":"none"}}]}`, 2, false},
		{`{"concepts":[]}`, 0, false},
		{`{"concepts":[{}]}`, 0, true},
		{`{}`, 0, true},
	} {
		count, err := pendingConcepts(t.Context(), func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
			if len(args) != 1 || args[0] != "concepts" {
				t.Fatalf("unexpected worker args %v", args)
			}
			return []byte(tc.payload), nil
		})
		if count != tc.count || (err != nil) != tc.invalid {
			t.Errorf("%s got %d, %v", tc.payload, count, err)
		}
	}
}
