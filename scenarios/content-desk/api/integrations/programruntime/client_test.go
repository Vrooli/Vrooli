package programruntime

import (
	"context"
	"github.com/vrooli/api-core/provenance"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	"testing"
)

func TestBoardOrigin(t *testing.T) {
	origin, err := boardOrigin(provenance.FromContext(context.Background()))
	if err != nil || origin != programsv1.Provenance_PROVENANCE_OPERATOR {
		t.Fatalf("operator read: %v %v", origin, err)
	}
	agent := provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "example"}
	origin, err = boardOrigin(agent)
	if err != nil || origin != programsv1.Provenance_PROVENANCE_AGENT {
		t.Fatalf("verified agent: %v %v", origin, err)
	}
	for _, a := range []provenance.Provenance{{Actor: provenance.ActorOperator, VerificationStatus: provenance.VerificationInvalid}, {Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationUnavailable}, {Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified}} {
		if _, err = boardOrigin(a); err == nil {
			t.Fatalf("accepted invalid identity: %v", a)
		}
	}
}
