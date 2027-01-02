// Package outreach mounts the read-only Content Desk Outreach Connect surface.
// Approval and delivery remain in Vrooli Mail and Notification Hub.
package outreach

import (
	"context"
	"errors"

	"content-desk/internal/module"
	internaloutreach "content-desk/internal/outreach"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	outreachv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach"
	outreachconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach/outreach_v1connect"
)

type handler struct {
	reader *internaloutreach.Reader
}

var _ outreachconnect.OutreachServiceHandler = handler{}

func (h handler) GetOutreachOverview(ctx context.Context, _ *connect.Request[outreachv1.GetOutreachOverviewRequest]) (*connect.Response[outreachv1.GetOutreachOverviewResponse], error) {
	overview, err := h.reader.Overview(ctx)
	if err != nil {
		return nil, mapStoreError("get outreach overview", err)
	}
	return connect.NewResponse(&outreachv1.GetOutreachOverviewResponse{Overview: overviewMessage(overview)}), nil
}

func (h handler) ListOutreachCampaigns(ctx context.Context, _ *connect.Request[outreachv1.ListOutreachCampaignsRequest]) (*connect.Response[outreachv1.ListOutreachCampaignsResponse], error) {
	campaigns, err := h.reader.Campaigns(ctx)
	if err != nil {
		return nil, mapStoreError("list outreach campaigns", err)
	}
	response := &outreachv1.ListOutreachCampaignsResponse{}
	for _, campaign := range campaigns {
		response.Campaigns = append(response.Campaigns, campaignMessage(campaign))
	}
	return connect.NewResponse(response), nil
}

func (h handler) GetOutreachCampaign(ctx context.Context, request *connect.Request[outreachv1.GetOutreachCampaignRequest]) (*connect.Response[outreachv1.GetOutreachCampaignResponse], error) {
	if request.Msg.Id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("campaign id is required"))
	}
	campaign, leads, err := h.reader.Campaign(ctx, request.Msg.Id)
	if err != nil {
		if errors.Is(err, internaloutreach.ErrCampaignNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, mapStoreError("get outreach campaign", err)
	}
	response := &outreachv1.GetOutreachCampaignResponse{Campaign: campaignMessage(campaign)}
	for _, lead := range leads {
		response.Leads = append(response.Leads, leadMessage(lead))
	}
	return connect.NewResponse(response), nil
}

func (h handler) ListOutreachLeads(ctx context.Context, request *connect.Request[outreachv1.ListOutreachLeadsRequest]) (*connect.Response[outreachv1.ListOutreachLeadsResponse], error) {
	leads, err := h.reader.Leads(ctx, request.Msg.CampaignId, request.Msg.Qualification)
	if err != nil {
		if errors.Is(err, internaloutreach.ErrInvalidQualificationFilter) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, mapStoreError("list outreach leads", err)
	}
	response := &outreachv1.ListOutreachLeadsResponse{}
	for _, lead := range leads {
		response.Leads = append(response.Leads, leadMessage(lead))
	}
	return connect.NewResponse(response), nil
}

func (h handler) ListOutreachPackets(ctx context.Context, request *connect.Request[outreachv1.ListOutreachPacketsRequest]) (*connect.Response[outreachv1.ListOutreachPacketsResponse], error) {
	packets, err := h.reader.Packets(ctx, request.Msg.CampaignId, request.Msg.LeadId, request.Msg.State)
	if err != nil {
		if errors.Is(err, internaloutreach.ErrInvalidPacketState) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, mapStoreError("list outreach packets", err)
	}
	response := &outreachv1.ListOutreachPacketsResponse{}
	for _, packet := range packets {
		response.Packets = append(response.Packets, packetMessage(packet))
	}
	return connect.NewResponse(response), nil
}

func (h handler) ListOutreachProofAssets(ctx context.Context, request *connect.Request[outreachv1.ListOutreachProofAssetsRequest]) (*connect.Response[outreachv1.ListOutreachProofAssetsResponse], error) {
	assets, err := h.reader.ProofAssets(ctx, request.Msg.CampaignId)
	if err != nil {
		if errors.Is(err, internaloutreach.ErrCampaignNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, mapStoreError("list outreach proof assets", err)
	}
	response := &outreachv1.ListOutreachProofAssetsResponse{}
	for _, asset := range assets {
		response.ProofAssets = append(response.ProofAssets, proofAssetMessage(asset))
	}
	return connect.NewResponse(response), nil
}

func (h handler) ListOutreachExperiments(ctx context.Context, request *connect.Request[outreachv1.ListOutreachExperimentsRequest]) (*connect.Response[outreachv1.ListOutreachExperimentsResponse], error) {
	experiments, err := h.reader.Experiments(ctx, request.Msg.CampaignId)
	if err != nil {
		return nil, mapStoreError("list outreach experiments", err)
	}
	response := &outreachv1.ListOutreachExperimentsResponse{}
	for _, experiment := range experiments {
		response.Experiments = append(response.Experiments, experimentMessage(experiment))
	}
	return connect.NewResponse(response), nil
}

func mapStoreError(action string, err error) error {
	return connect.NewError(connect.CodeUnavailable, errors.Join(errors.New(action), err))
}

func overviewMessage(overview internaloutreach.Overview) *outreachv1.OutreachOverview {
	return &outreachv1.OutreachOverview{
		OwnerScenario:             overview.OwnerScenario,
		ApprovalBoundary:          overview.ApprovalBoundary,
		StoreStatus:               overview.StoreStatus,
		CampaignCount:             int32(overview.CampaignCount),
		LeadCount:                 int32(overview.LeadCount),
		QualifiedLeadCount:        int32(overview.QualifiedLeadCount),
		HeldLeadCount:             int32(overview.HeldLeadCount),
		FailedLeadCount:           int32(overview.FailedLeadCount),
		SequenceCount:             int32(overview.SequenceCount),
		PreparedPacketCount:       int32(overview.PreparedPacketCount),
		SubmittedCount:            int32(overview.SubmittedCount),
		ApprovedCount:             int32(overview.ApprovedCount),
		DeclinedCount:             int32(overview.DeclinedCount),
		DeliveredCount:            int32(overview.DeliveredCount),
		UncertainDeliveryCount:    int32(overview.UncertainDeliveryCount),
		FailedDeliveryCount:       int32(overview.FailedDeliveryCount),
		SuppressionCount:          int32(overview.SuppressionCount),
		ResponseDraftCount:        int32(overview.ResponseDraftCount),
		ExperimentCount:           int32(overview.ExperimentCount),
		ExperimentAssignmentCount: int32(overview.ExperimentAssignmentCount),
		ProofAssetCount:           int32(overview.ProofAssetCount),
		RulesUpdated:              overview.RulesUpdated,
		RulesReviewStatus:         overview.RulesReviewStatus,
		SourceFamilyCount:         int32(overview.SourceFamilyCount),
		NextActions:               overview.NextActions,
	}
}

func campaignMessage(campaign internaloutreach.Campaign) *outreachv1.OutreachCampaign {
	message := &outreachv1.OutreachCampaign{
		Id:                 campaign.ID,
		Line:               campaign.Line,
		Project:            campaign.Project,
		Title:              campaign.Title,
		Status:             campaign.Status,
		OfferName:          campaign.OfferName,
		OfferSummary:       campaign.OfferSummary,
		PriceState:         campaign.PriceState,
		AudienceWho:        campaign.AudienceWho,
		LeadCount:          int32(campaign.LeadCount),
		QualifiedLeadCount: int32(campaign.QualifiedLeadCount),
		HeldLeadCount:      int32(campaign.HeldLeadCount),
		FailedLeadCount:    int32(campaign.FailedLeadCount),
		PacketCount:        int32(campaign.PacketCount),
		SubmittedCount:     int32(campaign.SubmittedCount),
		ApprovedCount:      int32(campaign.ApprovedCount),
		SequenceIds:        campaign.SequenceIDs,
		RequiredGates:      campaign.RequiredGates,
		EvidenceRefs:       campaign.EvidenceRefs,
	}
	for _, asset := range campaign.ProofAssets {
		message.ProofAssets = append(message.ProofAssets, proofAssetMessage(asset))
	}
	return message
}

func leadMessage(lead internaloutreach.Lead) *outreachv1.OutreachLead {
	message := &outreachv1.OutreachLead{
		CampaignId:    lead.CampaignID,
		LeadId:        lead.LeadID,
		DisplayLabel:  lead.DisplayLabel,
		Organization:  lead.Organization,
		County:        lead.County,
		Tier:          lead.Tier,
		Score:         int32(lead.Score),
		Strategy:      lead.Strategy,
		Status:        lead.Status,
		Origin:        lead.Origin,
		SourceFamily:  lead.SourceFamily,
		SourceDate:    lead.SourceDate,
		Qualification: lead.Qualification,
	}
	for _, gate := range lead.Gates {
		message.Gates = append(message.Gates, &outreachv1.OutreachGate{
			Gate: gate.Gate, Status: gate.Status, EvidenceRef: gate.EvidenceRef, EvidenceDate: gate.EvidenceDate,
		})
	}
	return message
}

func proofAssetMessage(asset internaloutreach.ProofAsset) *outreachv1.OutreachProofAsset {
	return &outreachv1.OutreachProofAsset{
		Name: asset.Name, Path: asset.Path, Status: asset.Status, CampaignIds: asset.CampaignIDs,
	}
}

func packetMessage(packet internaloutreach.Packet) *outreachv1.OutreachPacket {
	return &outreachv1.OutreachPacket{
		ProposalId: packet.ProposalID, CampaignId: packet.CampaignID, LeadId: packet.LeadID,
		DraftId: packet.DraftID, DraftRevision: packet.DraftRevision, State: packet.State,
		Kind: packet.Kind, CreatedAt: packet.CreatedAt, UpdatedAt: packet.UpdatedAt,
	}
}

func experimentMessage(experiment internaloutreach.Experiment) *outreachv1.OutreachExperiment {
	message := &outreachv1.OutreachExperiment{
		Id: experiment.ID, CampaignId: experiment.CampaignID, Name: experiment.Name,
		Mode: experiment.Mode, Status: experiment.Status, AssignmentCount: int32(experiment.AssignmentCount),
		CreatedAt: experiment.CreatedAt, UpdatedAt: experiment.UpdatedAt,
	}
	for _, arm := range experiment.Arms {
		message.Arms = append(message.Arms, &outreachv1.OutreachExperimentArm{
			Arm: arm.Arm, Strategy: arm.Strategy, SequenceId: arm.SequenceID,
			Weight: int32(arm.Weight), LeadCount: int32(arm.LeadCount),
		})
	}
	return message
}

// Module returns the outreach read module for server.New.
func Module() module.Module {
	return moduleWithStore(internaloutreach.NewSQLiteStore(internaloutreach.DefaultPaths()))
}

func moduleWithStore(store internaloutreach.Store) module.Module {
	path, h := outreachconnect.NewOutreachServiceHandler(handler{reader: internaloutreach.NewReader(store)})
	return module.Module{Name: "outreach", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h}) }, Endpoints: Endpoints}
}

// Endpoints describes every outreach RPC for the endpoint manifest.
var Endpoints = []module.EndpointDescriptor{
	{ID: "outreach_overview", Path: outreachconnect.OutreachServiceGetOutreachOverviewProcedure, Method: "POST", Summary: "Read cross-campaign outreach status and prepared counts", Category: "outreach"},
	{ID: "outreach_campaigns_list", Path: outreachconnect.OutreachServiceListOutreachCampaignsProcedure, Method: "POST", Summary: "List outreach campaigns with qualification counts", Category: "outreach"},
	{ID: "outreach_campaign_get", Path: outreachconnect.OutreachServiceGetOutreachCampaignProcedure, Method: "POST", Summary: "Get one outreach campaign and its leads", Category: "outreach"},
	{ID: "outreach_leads_list", Path: outreachconnect.OutreachServiceListOutreachLeadsProcedure, Method: "POST", Summary: "List outreach leads with qualification filters", Category: "outreach"},
	{ID: "outreach_packets_list", Path: outreachconnect.OutreachServiceListOutreachPacketsProcedure, Method: "POST", Summary: "List approval-gated outreach packets", Category: "outreach"},
	{ID: "outreach_proof_assets_list", Path: outreachconnect.OutreachServiceListOutreachProofAssetsProcedure, Method: "POST", Summary: "List prepared outreach proof assets", Category: "outreach"},
	{ID: "outreach_experiments_list", Path: outreachconnect.OutreachServiceListOutreachExperimentsProcedure, Method: "POST", Summary: "List outreach experiments and arm assignments", Category: "outreach"},
}
