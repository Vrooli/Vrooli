package desktopowner

import "testing"

func TestAllowsRPCRejectsTransportAndPathConfusion(t *testing.T) {
	for _, test := range []struct {
		method, path, verb string
		want               bool
	}{
		{"ReadFrame", Service + "/ReadFrame", "POST", true},
		{"ReadFrame", Service + "/ReadFrame", "", true},
		{"ReadFrame", Service + "/ReadFrame", "GET", false},
		{"ReadFrame", Service + "/Input", "POST", false},
		{"Signal", Service + "/Signal", "POST", false},
		{"OpenSession", "/unrelated.Open/OpenSession", "POST", false},
	} {
		if got := AllowsRPC(Scenario, Service, test.method, test.path, test.verb); got != test.want {
			t.Errorf("%+v: got %t", test, got)
		}
	}
}
