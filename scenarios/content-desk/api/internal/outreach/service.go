package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrCampaignNotFound is returned when a requested campaign id is not registered.
var ErrCampaignNotFound = errors.New("outreach campaign not found")

// ErrInvalidQualificationFilter is returned for an unknown qualification filter.
var ErrInvalidQualificationFilter = errors.New("qualification must be qualified, held or failed")

// ErrInvalidPacketState is returned for an unknown packet state filter.
var ErrInvalidPacketState = errors.New("unknown packet state")

// Reader projects the operational store into API messages. It owns no writes,
// no approval and no send.
type Reader struct {
	store Store
}

// NewReader builds the read service over a store seam.
func NewReader(store Store) *Reader { return &Reader{store: store} }

// Overview returns the cross-campaign summary.
func (r *Reader) Overview(ctx context.Context) (Overview, error) {
	model, err := r.loadModel(ctx)
	if err != nil {
		return Overview{}, err
	}
	overview := Overview{
		OwnerScenario:             "content-desk",
		ApprovalBoundary:          "vrooli-mail drafts + notification-hub operator approval + separate send grant",
		StoreStatus:               "registry JSON + SQLite operational store (schema v4)",
		CampaignCount:             len(model.campaigns),
		LeadCount:                 len(model.leads),
		SequenceCount:             model.snapshot.SequenceCount,
		PreparedPacketCount:       model.packetStates["prepared_not_submitted"],
		SubmittedCount:            model.packetStates["submitted_for_review"],
		ApprovedCount:             model.packetStates["approved"],
		DeclinedCount:             model.packetStates["declined"],
		DeliveredCount:            model.snapshot.DeliveredCount,
		UncertainDeliveryCount:    model.snapshot.UncertainCount,
		FailedDeliveryCount:       model.snapshot.FailedDeliveryCount,
		SuppressionCount:          model.snapshot.SuppressionCount,
		ResponseDraftCount:        model.snapshot.ResponseDraftCount,
		ExperimentCount:           model.snapshot.ExperimentsCount,
		ExperimentAssignmentCount: model.snapshot.ExperimentAssignmentCount,
		ProofAssetCount:           len(model.proofAssets),
		RulesUpdated:              model.rules.Updated,
		RulesReviewStatus:         model.rules.ReviewStatus,
		SourceFamilyCount:         model.sources.FamilyCount,
	}
	for _, lead := range model.leads {
		switch lead.Qualification {
		case "qualified":
			overview.QualifiedLeadCount++
		case "failed":
			overview.FailedLeadCount++
		default:
			overview.HeldLeadCount++
		}
	}
	overview.NextActions = nextActions(overview, model)
	return overview, nil
}

// Campaigns lists the registered campaigns with evidence-ledger counts.
func (r *Reader) Campaigns(ctx context.Context) ([]Campaign, error) {
	model, err := r.loadModel(ctx)
	if err != nil {
		return nil, err
	}
	campaigns := make([]Campaign, 0, len(model.campaigns))
	for _, campaign := range model.campaigns {
		campaigns = append(campaigns, campaign.summary)
	}
	return campaigns, nil
}

// Campaign returns one campaign and all its leads.
func (r *Reader) Campaign(ctx context.Context, id string) (Campaign, []Lead, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Campaign{}, nil, fmt.Errorf("campaign id is required")
	}
	model, err := r.loadModel(ctx)
	if err != nil {
		return Campaign{}, nil, err
	}
	for _, campaign := range model.campaigns {
		if campaign.summary.ID == id {
			return campaign.summary, campaign.leads, nil
		}
	}
	return Campaign{}, nil, fmt.Errorf("%w: %q", ErrCampaignNotFound, id)
}

// Leads lists leads with optional campaign and qualification filters.
func (r *Reader) Leads(ctx context.Context, campaignID, qualification string) ([]Lead, error) {
	campaignID = strings.TrimSpace(campaignID)
	qualification = strings.TrimSpace(qualification)
	switch qualification {
	case "", "qualified", "held", "failed":
	default:
		return nil, ErrInvalidQualificationFilter
	}
	model, err := r.loadModel(ctx)
	if err != nil {
		return nil, err
	}
	leads := make([]Lead, 0)
	for _, lead := range model.leads {
		if campaignID != "" && lead.CampaignID != campaignID {
			continue
		}
		if qualification != "" && lead.Qualification != qualification {
			continue
		}
		leads = append(leads, lead)
	}
	return leads, nil
}

// Packets lists approval packets with optional filters.
func (r *Reader) Packets(ctx context.Context, campaignID, leadID, state string) ([]Packet, error) {
	campaignID = strings.TrimSpace(campaignID)
	leadID = strings.TrimSpace(leadID)
	state = strings.TrimSpace(state)
	switch state {
	case "", "prepared_not_submitted", "submitted_for_review", "approved", "declined", "expired":
	default:
		return nil, ErrInvalidPacketState
	}
	snapshot, _, _, err := r.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	packets := make([]Packet, 0, len(snapshot.Packets))
	for _, packet := range snapshot.Packets {
		if campaignID != "" && packet.CampaignID != campaignID {
			continue
		}
		if leadID != "" && packet.LeadID != leadID {
			continue
		}
		if state != "" && packet.State != state {
			continue
		}
		packets = append(packets, packet)
	}
	return packets, nil
}

// ProofAssets lists deduplicated prepared proof assets.
func (r *Reader) ProofAssets(ctx context.Context, campaignID string) ([]ProofAsset, error) {
	campaignID = strings.TrimSpace(campaignID)
	model, err := r.loadModel(ctx)
	if err != nil {
		return nil, err
	}
	if campaignID == "" {
		return model.proofAssets, nil
	}
	for _, campaign := range model.campaigns {
		if campaign.summary.ID == campaignID {
			return campaign.summary.ProofAssets, nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrCampaignNotFound, campaignID)
}

// Experiments lists experiments with arm assignments.
func (r *Reader) Experiments(ctx context.Context, campaignID string) ([]Experiment, error) {
	campaignID = strings.TrimSpace(campaignID)
	snapshot, _, _, err := r.store.Load(ctx)
	if err != nil {
		return nil, err
	}
	experiments := make([]Experiment, 0, len(snapshot.Experiments))
	for _, experiment := range snapshot.Experiments {
		if campaignID != "" && experiment.CampaignID != campaignID {
			continue
		}
		experiments = append(experiments, experiment)
	}
	return experiments, nil
}

type campaignModel struct {
	summary       Campaign
	requiredGates []string
	leads         []Lead
}

type model struct {
	snapshot     Snapshot
	rules        RulesMeta
	sources      SourcesMeta
	campaigns    []campaignModel
	leads        []Lead
	packetStates map[string]int
	proofAssets  []ProofAsset
}

func (r *Reader) loadModel(ctx context.Context) (model, error) {
	snapshot, rules, sources, err := r.store.Load(ctx)
	if err != nil {
		return model{}, err
	}
	packetStates := map[string]int{}
	packetsByCampaign := map[string][]Packet{}
	for _, packet := range snapshot.Packets {
		packetStates[packet.State]++
		packetsByCampaign[packet.CampaignID] = append(packetsByCampaign[packet.CampaignID], packet)
	}
	gatesByLead := map[string]map[string]GateRecord{}
	for _, gate := range snapshot.Gates {
		key := gate.CampaignID + "\x00" + gate.LeadID
		if gatesByLead[key] == nil {
			gatesByLead[key] = map[string]GateRecord{}
		}
		gatesByLead[key][gate.Gate] = gate
	}
	leadsByCampaign := map[string][]Lead{}
	for _, record := range snapshot.Leads {
		leadsByCampaign[record.CampaignID] = append(leadsByCampaign[record.CampaignID], Lead{
			CampaignID:   record.CampaignID,
			LeadID:       record.LeadID,
			DisplayLabel: record.DisplayLabel,
			Organization: record.Organization,
			County:       record.County,
			Tier:         record.Tier,
			Score:        record.Score,
			Strategy:     record.Strategy,
			Status:       record.Status,
			Origin:       record.Origin,
			SourceFamily: record.SourceFamily,
			SourceDate:   record.SourceDate,
		})
	}

	proofByPath := map[string]ProofAsset{}
	campaigns := make([]campaignModel, 0, len(snapshot.Campaigns))
	allLeads := make([]Lead, 0, len(snapshot.Leads))
	for _, record := range snapshot.Campaigns {
		var offer struct {
			Name       string `json:"name"`
			Summary    string `json:"summary"`
			PriceState string `json:"price_state"`
		}
		_ = json.Unmarshal([]byte(record.OfferJSON), &offer)
		var audience struct {
			Who string `json:"who"`
		}
		_ = json.Unmarshal([]byte(record.AudienceJSON), &audience)
		var qualification struct {
			RequiredGates []string `json:"required_gates"`
		}
		_ = json.Unmarshal([]byte(record.QualificationJSON), &qualification)
		var sequenceIDs []string
		_ = json.Unmarshal([]byte(record.SequenceIDsJSON), &sequenceIDs)
		var evidenceRefs []string
		_ = json.Unmarshal([]byte(record.EvidenceRefsJSON), &evidenceRefs)
		var rawProof []struct {
			Name   string `json:"name"`
			Path   string `json:"path"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal([]byte(record.ProofAssetsJSON), &rawProof)

		summary := Campaign{
			ID:            record.ID,
			Line:          record.Line,
			Project:       record.Project,
			Title:         record.Title,
			Status:        record.Status,
			OfferName:     offer.Name,
			OfferSummary:  offer.Summary,
			PriceState:    offer.PriceState,
			AudienceWho:   audience.Who,
			SequenceIDs:   sequenceIDs,
			RequiredGates: qualification.RequiredGates,
			EvidenceRefs:  evidenceRefs,
		}
		for _, packet := range packetsByCampaign[record.ID] {
			summary.PacketCount++
			if packet.State == "submitted_for_review" {
				summary.SubmittedCount++
			}
			if packet.State == "approved" {
				summary.ApprovedCount++
			}
		}
		for _, asset := range rawProof {
			if asset.Path == "" {
				continue
			}
			entry, ok := proofByPath[asset.Path]
			if !ok {
				entry = ProofAsset{Name: asset.Name, Path: asset.Path, Status: asset.Status}
			}
			entry.CampaignIDs = appendUnique(entry.CampaignIDs, record.ID)
			proofByPath[asset.Path] = entry
			summary.ProofAssets = append(summary.ProofAssets, ProofAsset{
				Name: asset.Name, Path: asset.Path, Status: asset.Status, CampaignIDs: []string{record.ID},
			})
		}
		sort.Slice(summary.ProofAssets, func(i, j int) bool { return summary.ProofAssets[i].Path < summary.ProofAssets[j].Path })

		campaign := campaignModel{summary: summary, requiredGates: qualification.RequiredGates}
		for _, lead := range leadsByCampaign[record.ID] {
			lead.Gates, lead.Qualification = deriveGates(lead, qualification.RequiredGates, gatesByLead[record.ID+"\x00"+lead.LeadID])
			campaign.leads = append(campaign.leads, lead)
			allLeads = append(allLeads, lead)
			switch lead.Qualification {
			case "qualified":
				campaign.summary.QualifiedLeadCount++
			case "failed":
				campaign.summary.FailedLeadCount++
			default:
				campaign.summary.HeldLeadCount++
			}
			campaign.summary.LeadCount++
		}
		campaigns = append(campaigns, campaign)
	}

	proofAssets := make([]ProofAsset, 0, len(proofByPath))
	for _, asset := range proofByPath {
		sort.Strings(asset.CampaignIDs)
		proofAssets = append(proofAssets, asset)
	}
	sort.Slice(proofAssets, func(i, j int) bool { return proofAssets[i].Path < proofAssets[j].Path })

	sort.Slice(allLeads, func(i, j int) bool {
		if allLeads[i].CampaignID != allLeads[j].CampaignID {
			return allLeads[i].CampaignID < allLeads[j].CampaignID
		}
		return allLeads[i].LeadID < allLeads[j].LeadID
	})
	sort.Slice(campaigns, func(i, j int) bool { return campaigns[i].summary.ID < campaigns[j].summary.ID })

	return model{
		snapshot:     snapshot,
		rules:        rules,
		sources:      sources,
		campaigns:    campaigns,
		leads:        allLeads,
		packetStates: packetStates,
		proofAssets:  proofAssets,
	}, nil
}

func deriveGates(lead Lead, required []string, evidence map[string]GateRecord) ([]Gate, string) {
	gates := make([]Gate, 0, len(required))
	seen := map[string]bool{}
	qualified := true
	hasFail := false
	for _, gateName := range required {
		seen[gateName] = true
		record, ok := evidence[gateName]
		status := "missing"
		if ok {
			status = record.Status
		}
		switch status {
		case "pass":
		case "fail":
			hasFail = true
			qualified = false
		default:
			qualified = false
		}
		gates = append(gates, Gate{Gate: gateName, Status: status, EvidenceRef: record.EvidenceRef, EvidenceDate: record.EvidenceDate})
	}
	extras := make([]string, 0)
	for gateName := range evidence {
		if !seen[gateName] {
			extras = append(extras, gateName)
		}
	}
	sort.Strings(extras)
	for _, gateName := range extras {
		record := evidence[gateName]
		gates = append(gates, Gate{Gate: gateName, Status: record.Status, EvidenceRef: record.EvidenceRef, EvidenceDate: record.EvidenceDate})
	}
	switch {
	case hasFail:
		return gates, "failed"
	case qualified:
		return gates, "qualified"
	default:
		return gates, "held"
	}
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func nextActions(overview Overview, m model) []string {
	actions := []string{}
	if overview.PreparedPacketCount > 0 {
		actions = append(actions, fmt.Sprintf(
			"%d prepared approval packet(s) await exact operator review in Vrooli Mail / Notification Hub; no delivery exists until that approval and a separate send grant.",
			overview.PreparedPacketCount))
	}
	awaiting := make([]string, 0)
	for _, campaign := range m.campaigns {
		if strings.Contains(campaign.summary.Status, "awaiting_offer_release") || campaign.summary.PriceState == "reserve/held; no live checkout or release" {
			awaiting = append(awaiting, campaign.summary.ID)
		}
	}
	if len(awaiting) > 0 {
		sort.Strings(awaiting)
		actions = append(actions, fmt.Sprintf("Offer release is required before submission for: %s.", strings.Join(awaiting, ", ")))
	}
	if overview.HeldLeadCount > 0 {
		actions = append(actions, fmt.Sprintf(
			"%d lead(s) remain held on missing or unknown qualification gates; resolve evidence without inventing a pass.",
			overview.HeldLeadCount))
	}
	if overview.FailedLeadCount > 0 {
		actions = append(actions, fmt.Sprintf("%d lead(s) failed a qualification gate and stay excluded.", overview.FailedLeadCount))
	}
	if overview.RulesReviewStatus != "" {
		actions = append(actions, fmt.Sprintf("Dated rule register (%s) review status: %s.", overview.RulesUpdated, overview.RulesReviewStatus))
	}
	if len(actions) == 0 {
		actions = append(actions, "No outreach action is currently pending; keep all sends behind Vrooli Mail / Notification Hub approval.")
	}
	return actions
}
