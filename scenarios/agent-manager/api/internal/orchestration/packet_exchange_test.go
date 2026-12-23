//go:build integration

package orchestration

import (
	"encoding/json"
	"github.com/vrooli/api-core/identity"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrozenPacketExchange(t *testing.T) {
	if os.Getenv("RESEARCH_PACKET") == "" || os.Getenv("RESEARCH_WIRE") == "" {
		t.Skip("provide the gated packet and Research Desk exchange output")
	}
	data, err := os.ReadFile(os.Getenv("RESEARCH_WIRE"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, request, principal, stub, now := researchDispatchFixture(t)
	cid := filepath.Base(filepath.Dir(os.Getenv("RESEARCH_PACKET")))
	old := request.CommissionID
	request.CommissionID = cid
	stub.response.CommissionID = cid
	stub.response.Target = "research-desk:commission/" + cid
	stub.response.Kernel = strings.ReplaceAll(stub.response.Kernel, old, cid)
	if err := json.Unmarshal(data, &stub.response.AdmissionContracts); err != nil {
		t.Fatal(err)
	}
	out, err := cfg.Prepare(identity.WithPrincipal(t.Context(), principal), request, stub, now)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := researchHandoffPlan(out.Run.AdmissionContracts, cid)
	if err != nil || plan == nil || len(plan.Consumers) == 0 {
		t.Fatalf("%v %+v", err, plan)
	}
	raw, err := os.ReadFile(os.Getenv("RESEARCH_PACKET"))
	if err != nil || admissionContractDigest(raw) != plan.PacketSHA {
		t.Fatal("packet digest changed")
	}
	t.Logf("approved envelope: %+v", plan)
}
