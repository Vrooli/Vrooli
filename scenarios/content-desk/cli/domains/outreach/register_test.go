package outreach

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	outreachv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach"
)

func TestFormatCampaignAndLeadExposeQualificationEvidence(t *testing.T) {
	campaign := formatCampaign(&outreachv1.OutreachCampaign{
		Id: "camp-a", Line: "O1", Project: "proj", Status: "prepared_not_approved",
		LeadCount: 2, QualifiedLeadCount: 1, HeldLeadCount: 1, PacketCount: 1,
		OfferName: "Offer", PriceState: "proposed", RequiredGates: []string{"fit", "reachability"},
		SequenceIds: []string{"seq-a"},
	})
	for _, expected := range []string{
		"camp-a [O1/proj]", "qualified=1", "held=1", "packets=1", "offer=Offer",
		"price_state=proposed", "gates=[fit; reachability]", "sequences=[seq-a]",
	} {
		require.Contains(t, campaign, expected)
	}

	lead := formatLead(&outreachv1.OutreachLead{
		CampaignId: "camp-a", LeadId: "L1", DisplayLabel: "Lead One", Tier: "A", Score: 90,
		Strategy: "meta", Qualification: "held", Status: "prepared_unqualified",
		Gates: []*outreachv1.OutreachGate{
			{Gate: "fit", Status: "pass", EvidenceRef: "https://example.test", EvidenceDate: "2026-12-15"},
			{Gate: "reachability", Status: "missing"},
		},
	})
	for _, expected := range []string{"held", "tier=A", "score=90", "gates=[fit=pass; reachability=missing]"} {
		require.Contains(t, lead, expected)
	}
}

func TestReportsDoNotConflatePreparedWithApprovalOrSend(t *testing.T) {
	overview := &outreachv1.OutreachOverview{
		OwnerScenario: "content-desk", StoreStatus: "registry JSON + SQLite operational store (schema v4)",
		ApprovalBoundary: "vrooli-mail drafts + notification-hub operator approval + separate send grant",
		CampaignCount:    2, LeadCount: 5, QualifiedLeadCount: 3, HeldLeadCount: 2,
		PreparedPacketCount: 4, SubmittedCount: 0, ApprovedCount: 0, DeliveredCount: 0,
		UncertainDeliveryCount: 0, NextActions: []string{"4 prepared approval packet(s) await exact operator review"},
	}
	report := (&handlers{}).overviewReport(nil, &outreachv1.GetOutreachOverviewResponse{Overview: overview})
	joined := strings.Join(append(report.Summary, report.Results...), "\n")
	for _, expected := range []string{
		"prepared:4 submitted:0 approved:0 declined:0",
		"delivered:0 uncertain:0 failed:0",
		"qualification=3 qualified, 2 held, 0 failed",
		"next_action: 4 prepared approval packet(s) await exact operator review",
	} {
		require.Contains(t, joined, expected)
	}
}

func TestFormatReportHelpersAreHonestForNil(t *testing.T) {
	require.Equal(t, "(nil)", formatOverview(nil))
	require.Equal(t, "(nil)", formatCampaign(nil))
	require.Equal(t, "(nil)", formatLead(nil))
	require.Equal(t, "(nil)", formatPacket(nil))
	require.Equal(t, "(nil)", formatProofAsset(nil))
	require.Equal(t, "(nil)", formatExperiment(nil))
}
