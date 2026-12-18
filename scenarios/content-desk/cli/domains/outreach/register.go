// Package outreach exposes the read-only Content Desk outreach control plane
// through the scenario CLI. Every command calls the Connect API; the CLI never
// approves, sends, contacts or publishes anything.
package outreach

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	outreachv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach"
	outreachconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/outreach/outreach_v1connect"
)

const GroupName = "outreach"

type handlers struct {
	client outreachconnect.OutreachServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: outreachconnect.NewOutreachServiceClient(httpClient, baseURL)}
}

func (h *handlers) overviewCall(_ cliapp.OperationContext) (*outreachv1.GetOutreachOverviewResponse, error) {
	response, err := h.client.GetOutreachOverview(context.Background(), connect.NewRequest(&outreachv1.GetOutreachOverviewRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read outreach overview", err, nil)
	}
	if response == nil || response.Msg == nil || response.Msg.Overview == nil {
		return nil, fmt.Errorf("server returned no outreach overview")
	}
	return response.Msg, nil
}

func (h *handlers) overviewReport(_ cliapp.OperationContext, message *outreachv1.GetOutreachOverviewResponse) cliapp.ListReport {
	overview := message.Overview
	results := []string{
		formatOverview(overview),
		fmt.Sprintf("qualification=%d qualified, %d held, %d failed", overview.QualifiedLeadCount, overview.HeldLeadCount, overview.FailedLeadCount),
		fmt.Sprintf("approval_mirror=prepared:%d submitted:%d approved:%d declined:%d", overview.PreparedPacketCount, overview.SubmittedCount, overview.ApprovedCount, overview.DeclinedCount),
		fmt.Sprintf("delivery_mirror=delivered:%d uncertain:%d failed:%d", overview.DeliveredCount, overview.UncertainDeliveryCount, overview.FailedDeliveryCount),
		fmt.Sprintf("operations=sequences:%d suppressions:%d response_drafts:%d experiments:%d assignments:%d proof_assets:%d", overview.SequenceCount, overview.SuppressionCount, overview.ResponseDraftCount, overview.ExperimentCount, overview.ExperimentAssignmentCount, overview.ProofAssetCount),
		fmt.Sprintf("registers=rules_updated:%s rules_review:%s source_families:%d", overview.RulesUpdated, overview.RulesReviewStatus, overview.SourceFamilyCount),
	}
	for _, action := range overview.NextActions {
		results = append(results, "next_action: "+action)
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Outreach status: %s; boundary: %s.", overview.StoreStatus, overview.ApprovalBoundary)},
		ResultsHeading: "Outreach",
		Results:        results,
		RetrievalHints: []string{
			"`outreach campaigns` — list prepared campaigns",
			"`outreach campaign <id>` — read one campaign and its lead qualification gates",
			"`outreach leads --qualification held` — inspect leads held on missing evidence",
		},
	}
}

func (h *handlers) campaignsCall(_ cliapp.OperationContext) (*outreachv1.ListOutreachCampaignsResponse, error) {
	response, err := h.client.ListOutreachCampaigns(context.Background(), connect.NewRequest(&outreachv1.ListOutreachCampaignsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list outreach campaigns", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no outreach campaigns")
	}
	return response.Msg, nil
}

func (h *handlers) campaignsReport(_ cliapp.OperationContext, message *outreachv1.ListOutreachCampaignsResponse) cliapp.ListReport {
	results := make([]string, 0, len(message.Campaigns))
	for _, campaign := range message.Campaigns {
		results = append(results, formatCampaign(campaign))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d outreach campaign(s).", len(message.Campaigns))},
		ResultsHeading: "Campaigns",
		Results:        results,
	}
}

func (h *handlers) campaignCall(ctx cliapp.OperationContext) (*outreachv1.GetOutreachCampaignResponse, error) {
	response, err := h.client.GetOutreachCampaign(context.Background(), connect.NewRequest(&outreachv1.GetOutreachCampaignRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get outreach campaign", err, nil)
	}
	if response == nil || response.Msg == nil || response.Msg.Campaign == nil {
		return nil, fmt.Errorf("server returned no outreach campaign")
	}
	return response.Msg, nil
}

func (h *handlers) campaignReport(_ cliapp.OperationContext, message *outreachv1.GetOutreachCampaignResponse) cliapp.ListReport {
	leads := make([]string, 0, len(message.Leads))
	for _, lead := range message.Leads {
		leads = append(leads, formatLead(lead))
	}
	return cliapp.ListReport{
		Summary:        []string{formatCampaign(message.Campaign)},
		ResultsHeading: "Leads",
		Results:        leads,
	}
}

func (h *handlers) leadsCall(ctx cliapp.OperationContext) (*outreachv1.ListOutreachLeadsResponse, error) {
	response, err := h.client.ListOutreachLeads(context.Background(), connect.NewRequest(&outreachv1.ListOutreachLeadsRequest{
		CampaignId:    ctx.Flag("campaign"),
		Qualification: ctx.Flag("qualification"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list outreach leads", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no outreach leads")
	}
	return response.Msg, nil
}

func (h *handlers) leadsReport(_ cliapp.OperationContext, message *outreachv1.ListOutreachLeadsResponse) cliapp.ListReport {
	results := make([]string, 0, len(message.Leads))
	for _, lead := range message.Leads {
		results = append(results, formatLead(lead))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d outreach lead(s).", len(message.Leads))},
		ResultsHeading: "Leads",
		Results:        results,
	}
}

func (h *handlers) packetsCall(ctx cliapp.OperationContext) (*outreachv1.ListOutreachPacketsResponse, error) {
	response, err := h.client.ListOutreachPackets(context.Background(), connect.NewRequest(&outreachv1.ListOutreachPacketsRequest{
		CampaignId: ctx.Flag("campaign"),
		LeadId:     ctx.Flag("lead"),
		State:      ctx.Flag("state"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list outreach packets", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no outreach packets")
	}
	return response.Msg, nil
}

func (h *handlers) packetsReport(_ cliapp.OperationContext, message *outreachv1.ListOutreachPacketsResponse) cliapp.ListReport {
	results := make([]string, 0, len(message.Packets))
	for _, packet := range message.Packets {
		results = append(results, formatPacket(packet))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d approval-gated outreach packet(s). Prepared is not approval; Vrooli Mail / Notification Hub owns decisions and a separate grant owns delivery.", len(message.Packets))},
		ResultsHeading: "Packets",
		Results:        results,
	}
}

func (h *handlers) proofCall(ctx cliapp.OperationContext) (*outreachv1.ListOutreachProofAssetsResponse, error) {
	response, err := h.client.ListOutreachProofAssets(context.Background(), connect.NewRequest(&outreachv1.ListOutreachProofAssetsRequest{
		CampaignId: ctx.Flag("campaign"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list outreach proof assets", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no outreach proof assets")
	}
	return response.Msg, nil
}

func (h *handlers) proofReport(_ cliapp.OperationContext, message *outreachv1.ListOutreachProofAssetsResponse) cliapp.ListReport {
	results := make([]string, 0, len(message.ProofAssets))
	for _, asset := range message.ProofAssets {
		results = append(results, formatProofAsset(asset))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d prepared outreach proof asset(s). Prepared assets are not published.", len(message.ProofAssets))},
		ResultsHeading: "Proof assets",
		Results:        results,
	}
}

func (h *handlers) experimentsCall(ctx cliapp.OperationContext) (*outreachv1.ListOutreachExperimentsResponse, error) {
	response, err := h.client.ListOutreachExperiments(context.Background(), connect.NewRequest(&outreachv1.ListOutreachExperimentsRequest{
		CampaignId: ctx.Flag("campaign"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list outreach experiments", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("server returned no outreach experiments")
	}
	return response.Msg, nil
}

func (h *handlers) experimentsReport(_ cliapp.OperationContext, message *outreachv1.ListOutreachExperimentsResponse) cliapp.ListReport {
	results := make([]string, 0, len(message.Experiments))
	for _, experiment := range message.Experiments {
		results = append(results, formatExperiment(experiment))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d outreach experiment(s).", len(message.Experiments))},
		ResultsHeading: "Experiments",
		Results:        results,
	}
}

func formatOverview(overview *outreachv1.OutreachOverview) string {
	if overview == nil {
		return "(nil)"
	}
	return fmt.Sprintf("outreach owner=%s campaigns=%d leads=%d", overview.OwnerScenario, overview.CampaignCount, overview.LeadCount)
}

func formatCampaign(campaign *outreachv1.OutreachCampaign) string {
	if campaign == nil {
		return "(nil)"
	}
	return fmt.Sprintf("%s [%s/%s] status=%s leads=%d qualified=%d held=%d failed=%d packets=%d submitted=%d approved=%d offer=%s price_state=%s gates=[%s] sequences=[%s]",
		campaign.Id, campaign.Line, campaign.Project, campaign.Status,
		campaign.LeadCount, campaign.QualifiedLeadCount, campaign.HeldLeadCount, campaign.FailedLeadCount,
		campaign.PacketCount, campaign.SubmittedCount, campaign.ApprovedCount,
		campaign.OfferName, campaign.PriceState, strings.Join(campaign.RequiredGates, "; "), strings.Join(campaign.SequenceIds, "; "))
}

func formatLead(lead *outreachv1.OutreachLead) string {
	if lead == nil {
		return "(nil)"
	}
	gates := make([]string, 0, len(lead.Gates))
	for _, gate := range lead.Gates {
		gates = append(gates, fmt.Sprintf("%s=%s", gate.Gate, gate.Status))
	}
	label := lead.DisplayLabel
	if label == "" {
		label = lead.LeadId
	}
	return fmt.Sprintf("%s/%s %s tier=%s score=%d strategy=%s qualification=%s status=%s gates=[%s]",
		lead.CampaignId, lead.LeadId, label, lead.Tier, lead.Score, lead.Strategy, lead.Qualification, lead.Status, strings.Join(gates, "; "))
}

func formatPacket(packet *outreachv1.OutreachPacket) string {
	if packet == nil {
		return "(nil)"
	}
	return fmt.Sprintf("%s campaign=%s lead=%s kind=%s state=%s draft=%s revision=%s updated=%s",
		packet.ProposalId, packet.CampaignId, packet.LeadId, packet.Kind, packet.State, packet.DraftId, packet.DraftRevision, packet.UpdatedAt)
}

func formatProofAsset(asset *outreachv1.OutreachProofAsset) string {
	if asset == nil {
		return "(nil)"
	}
	return fmt.Sprintf("%s status=%s path=%s campaigns=[%s]", asset.Name, asset.Status, asset.Path, strings.Join(asset.CampaignIds, "; "))
}

func formatExperiment(experiment *outreachv1.OutreachExperiment) string {
	if experiment == nil {
		return "(nil)"
	}
	arms := make([]string, 0, len(experiment.Arms))
	for _, arm := range experiment.Arms {
		arms = append(arms, fmt.Sprintf("%s(strategy=%s,sequence=%s,weight=%d,leads=%d)", arm.Arm, arm.Strategy, arm.SequenceId, arm.Weight, arm.LeadCount))
	}
	return fmt.Sprintf("%s campaign=%s mode=%s status=%s assignments=%d arms=[%s]",
		experiment.Id, experiment.CampaignId, experiment.Mode, experiment.Status, experiment.AssignmentCount, strings.Join(arms, "; "))
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"OutreachService.GetOutreachOverview":     cliapp.ProtoList(h.overviewCall, h.overviewReport),
		"OutreachService.ListOutreachCampaigns":   cliapp.ProtoList(h.campaignsCall, h.campaignsReport),
		"OutreachService.GetOutreachCampaign":     cliapp.ProtoList(h.campaignCall, h.campaignReport),
		"OutreachService.ListOutreachLeads":       cliapp.ProtoList(h.leadsCall, h.leadsReport),
		"OutreachService.ListOutreachPackets":     cliapp.ProtoList(h.packetsCall, h.packetsReport),
		"OutreachService.ListOutreachProofAssets": cliapp.ProtoList(h.proofCall, h.proofReport),
		"OutreachService.ListOutreachExperiments": cliapp.ProtoList(h.experimentsCall, h.experimentsReport),
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("outreach: load from manifest: %w", err)
	}
	return group, nil
}
