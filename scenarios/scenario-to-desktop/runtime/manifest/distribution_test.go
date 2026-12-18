package manifest

import "testing"

func TestDistributionRejectsStoreTunnelAndUnknownChannel(t *testing.T) {
	for _, channel := range []string{"apple-store", "google-play", "microsoft-store"} {
		m := Manifest{Distribution: channel}
		if err := m.ValidateDistribution(); err != nil {
			t.Fatal(err)
		}
		m.ProgramBindingPeers = []Peer{{Scenario: "tunnel-manager"}}
		if m.ValidateDistribution() == nil {
			t.Fatal("store allowed tunnel binding")
		}
		m.ProgramBindingPeers = nil
		m.Services = []Service{{ID: "tunnel-manager--api"}}
		if m.ValidateDistribution() == nil {
			t.Fatal("store allowed tunnel service")
		}
		m.Distribution = "direct"
		if err := m.ValidateDistribution(); err != nil {
			t.Fatal(err)
		}
	}
	if (&Manifest{Distribution: "apple_store"}).ValidateDistribution() == nil {
		t.Fatal("unknown channel accepted")
	}
}
