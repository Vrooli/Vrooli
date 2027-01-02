package outreach

import (
	"context"
	"testing"

	internaloutreach "content-desk/internal/outreach"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	outreachv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach"
)

type stubStore struct {
	snapshot internaloutreach.Snapshot
	rules    internaloutreach.RulesMeta
	sources  internaloutreach.SourcesMeta
	err      error
}

func (s stubStore) Load(context.Context) (internaloutreach.Snapshot, internaloutreach.RulesMeta, internaloutreach.SourcesMeta, error) {
	return s.snapshot, s.rules, s.sources, s.err
}

func newTestHandler() handler {
	return handler{reader: internaloutreach.NewReader(stubStore{
		snapshot: internaloutreach.Snapshot{
			Campaigns: []internaloutreach.CampaignRecord{{
				ID: "camp-a", Line: "O1", Title: "Campaign A", Status: "prepared_not_approved",
				OfferJSON:         `{"name":"Offer A","price_state":"proposed"}`,
				AudienceJSON:      `{"who":"Buyers"}`,
				SequenceIDsJSON:   `["seq-a"]`,
				ProofAssetsJSON:   `[{"name":"Proof","path":"proof/index.html","status":"prepared"}]`,
				EvidenceRefsJSON:  `[]`,
				QualificationJSON: `{"required_gates":["fit"]}`,
			}},
			Leads:   []internaloutreach.LeadRecord{{CampaignID: "camp-a", LeadID: "L1", Tier: "A", Score: 80, Strategy: "meta", Status: "prepared_not_approved"}},
			Gates:   []internaloutreach.GateRecord{{CampaignID: "camp-a", LeadID: "L1", Gate: "fit", Status: "pass", EvidenceRef: "evidence", EvidenceDate: "2026-12-15"}},
			Packets: []internaloutreach.Packet{{ProposalID: "p1", CampaignID: "camp-a", LeadID: "L1", State: "prepared_not_submitted", Kind: "first_touch"}},
		},
		rules:   internaloutreach.RulesMeta{Updated: "2026-12-15", ReviewStatus: "operator_legal_review_required"},
		sources: internaloutreach.SourcesMeta{FamilyCount: 3},
	})}
}

func TestHandlerOverviewAndCampaignMapping(t *testing.T) {
	h := newTestHandler()
	overview, err := h.GetOutreachOverview(context.Background(), connect.NewRequest(&outreachv1.GetOutreachOverviewRequest{}))
	require.NoError(t, err)
	require.Equal(t, int32(1), overview.Msg.Overview.CampaignCount)
	require.Equal(t, int32(1), overview.Msg.Overview.QualifiedLeadCount)
	require.Equal(t, int32(1), overview.Msg.Overview.PreparedPacketCount)
	require.Equal(t, int32(0), overview.Msg.Overview.DeliveredCount)
	require.Equal(t, "2026-12-15", overview.Msg.Overview.RulesUpdated)
	require.Equal(t, int32(3), overview.Msg.Overview.SourceFamilyCount)

	campaign, err := h.GetOutreachCampaign(context.Background(), connect.NewRequest(&outreachv1.GetOutreachCampaignRequest{Id: "camp-a"}))
	require.NoError(t, err)
	require.Equal(t, "camp-a", campaign.Msg.Campaign.Id)
	require.Equal(t, int32(1), campaign.Msg.Campaign.QualifiedLeadCount)
	require.Len(t, campaign.Msg.Leads, 1)
	require.Equal(t, "qualified", campaign.Msg.Leads[0].Qualification)
	require.Len(t, campaign.Msg.Leads[0].Gates, 1)
	require.Equal(t, "fit", campaign.Msg.Leads[0].Gates[0].Gate)
}

func TestHandlerErrorsAreTyped(t *testing.T) {
	h := newTestHandler()
	_, err := h.GetOutreachCampaign(context.Background(), connect.NewRequest(&outreachv1.GetOutreachCampaignRequest{Id: "missing"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	_, err = h.ListOutreachLeads(context.Background(), connect.NewRequest(&outreachv1.ListOutreachLeadsRequest{Qualification: "maybe"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
