//go:build integration

package launch

import (
	"encoding/json"
	"os"
	"testing"
)

func TestFrozenPacketExchange(t *testing.T) {
	if os.Getenv("RESEARCH_PACKET") == "" || os.Getenv("RESEARCH_WIRE") == "" {
		t.Skip("provide a gated PACKET.json and a temporary wire file")
	}
	data, err := os.ReadFile(os.Getenv("RESEARCH_PACKET"))
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := packetAdmissionContracts(data)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(admissionContractWire(contracts))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("RESEARCH_WIRE"), wire, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d exact contracts, %d wire bytes", len(contracts), len(wire))
}
