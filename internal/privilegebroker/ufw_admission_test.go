package privilegebroker

import (
	"context"
	"testing"
)

func TestAllowObservationDoesNotConfuseSimilarRules(t *testing.T) {
	for _, row := range []string{
		"[ 1] 18767/tcp ALLOW IN 192.168.1.176 # " + RuleComment,
		"[ 4] 18767/udp ALLOW IN 192.168.1.17 # " + RuleComment,
		"18767/tcp ALLOW OUT 192.168.1.17 # " + RuleComment,
		"18767/tcp DENY IN 192.168.1.17 # allow " + RuleComment,
	} {
		if actual := parseUFWStatus("Status: active\n"+row, "192.168.1.17"); actual.RuleFound || actual.Managed {
			t.Fatalf("wrong rule %q matched %+v", row, actual)
		}
	}
}

func TestBrokerDoesNotAlterExistingRuleOrClaimUnverifiedRemoval(t *testing.T) {
	const row = "Status: active\n[ 2] 18767/tcp ALLOW IN 192.168.1.176 # "
	for _, test := range []struct {
		action, comment, status string
		calls                   int
	}{
		{ActionBridgeUFWAllow, RuleComment + "-another-owner", "already_present", 1},
		{ActionBridgeUFWRevoke, RuleComment + "-another-owner", "verified", 1},
		{ActionBridgeUFWRevoke, RuleComment, "failed", 3},
	} {
		f := &fakeExecutor{status: []string{row + test.comment, row + test.comment}}
		r := executeUFW(context.Background(), f, validRequest(test.action))
		if r.Status != test.status || r.Changed || len(f.calls) != test.calls {
			t.Errorf("%s %q: result=%+v calls=%v", test.action, test.comment, r, f.calls)
		}
	}
}
