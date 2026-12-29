package platform

import "testing"

func TestUFWAdmission(t *testing.T) {
	for _, test := range []struct {
		input, ip string
		want      UFWAdmission
	}{
		{"unknown", "192.0.2.4", UFWAdmission{}},
		{"Status: active\n18767/tcp ALLOW 192.0.2.4", "", UFWAdmission{Known: true, Active: true}},
		{"Status: active\n18767/tcp ALLOW 192.0.2.4", "malformed", UFWAdmission{Known: true, Active: true}},
		{"Status: inactive\n", "192.0.2.4", UFWAdmission{Known: true}},
		{"Status: active\n18767/tcp ALLOW 192.0.2.4 # trial", "192.0.2.4", UFWAdmission{true, true, true, "trial"}},
		{"Status: active\n[ 2] 18767/tcp (v6) ALLOW IN 2001:db8::1", "2001:0db8::1", UFWAdmission{true, true, true, ""}},
		{"Status: active\n18767/tcp ALLOW 192.0.2.44 # 192.0.2.4", "192.0.2.4", UFWAdmission{Known: true, Active: true}},
		{"Status: active\n18767/tcp ALLOW IN 192.0.2.4 # trial\n18767/tcp ALLOW 192.0.2.4 # other", "192.0.2.4", UFWAdmission{true, true, true, ""}},
	} {
		if got := ObserveUFWAdmission(test.input, test.ip, 18767); got != test.want {
			t.Errorf("%q: got %+v, want %+v", test.input, got, test.want)
		}
	}
}
