package meter

import (
	"strings"
	"testing"
)

func TestCeilingStatusReportsRemainingOwnerAllowance(t *testing.T) {
	for _, tc := range []struct {
		used, limit int64
		want        string
	}{{50, 60, "10 remaining"}, {80, 60, "0 remaining"}, {80, 0, "No tenant ceiling"}} {
		got := ceilingStatus(tc.used, tc.limit)
		if !strings.Contains(got.Status[0], tc.want) {
			t.Fatalf("got %v want %s", got, tc.want)
		}
	}
}
