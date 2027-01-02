package onboard

import "testing"

func TestUFWHostReadinessIsIndependentOfPeerAdmission(t *testing.T) {
	const status = "Status: active\n18767/tcp ALLOW 192.0.2.17"
	for _, tc := range []struct {
		output, peer string
		want         UFWStatus
	}{
		{"permission denied", "", UFWStatus{Available: true}},
		{"Status: inactive", "", UFWStatus{Available: true, Inspectable: true}},
		{status, "", UFWStatus{Available: true, Inspectable: true, Active: true}},
		{status, "192.0.2.1", UFWStatus{Available: true, Inspectable: true, Active: true}},
		{status, "192.0.2.17", UFWStatus{Available: true, Inspectable: true, Active: true, RuleFound: true}},
	} {
		if got := ParseUFWStatus(tc.output, tc.peer, 18767); got != tc.want {
			t.Errorf("output %q, peer %q: got %+v, want %+v", tc.output, tc.peer, got, tc.want)
		}
	}
}
