// Package outreach is the read-side domain over the Content Desk outreach
// control plane. The reviewable registry JSON and outreach SQLite store remain
// authoritative; this package exposes a deterministic projection for the API,
// CLI and UI. It never approves, sends, contacts or publishes anything.
package outreach

// Overview is the cross-campaign read model. Every count is derived from the
// same store the operational CLI reads; missing data is never turned into a
// fabricated pass.
type Overview struct {
	OwnerScenario             string
	ApprovalBoundary          string
	StoreStatus               string
	CampaignCount             int
	LeadCount                 int
	QualifiedLeadCount        int
	HeldLeadCount             int
	FailedLeadCount           int
	SequenceCount             int
	PreparedPacketCount       int
	SubmittedCount            int
	ApprovedCount             int
	DeclinedCount             int
	DeliveredCount            int
	UncertainDeliveryCount    int
	FailedDeliveryCount       int
	SuppressionCount          int
	ResponseDraftCount        int
	ExperimentCount           int
	ExperimentAssignmentCount int
	ProofAssetCount           int
	RulesUpdated              string
	RulesReviewStatus         string
	SourceFamilyCount         int
	NextActions               []string
}

// Campaign is the reviewable campaign summary with evidence-ledger counts.
type Campaign struct {
	ID                 string
	Line               string
	Project            string
	Title              string
	Status             string
	OfferName          string
	OfferSummary       string
	PriceState         string
	AudienceWho        string
	LeadCount          int
	QualifiedLeadCount int
	HeldLeadCount      int
	FailedLeadCount    int
	PacketCount        int
	SubmittedCount     int
	ApprovedCount      int
	SequenceIDs        []string
	RequiredGates      []string
	ProofAssets        []ProofAsset
	EvidenceRefs       []string
}

// Lead is one campaign lead with its qualification state and gate evidence.
// Qualification is evidence-ledger readiness only; it is never approval or
// send permission.
type Lead struct {
	CampaignID    string
	LeadID        string
	DisplayLabel  string
	Organization  string
	County        string
	Tier          string
	Score         int
	Strategy      string
	Status        string
	Origin        string
	SourceFamily  string
	SourceDate    string
	Qualification string
	Gates         []Gate
}

// Gate is one lead's qualification gate evidence state.
type Gate struct {
	Gate         string
	Status       string
	EvidenceRef  string
	EvidenceDate string
}

// ProofAsset is a prepared (not published) campaign proof asset.
type ProofAsset struct {
	Name        string
	Path        string
	Status      string
	CampaignIDs []string
}

// Packet is an approval packet mirrored from the operational store.
type Packet struct {
	ProposalID    string
	CampaignID    string
	LeadID        string
	DraftID       string
	DraftRevision string
	State         string
	Kind          string
	CreatedAt     string
	UpdatedAt     string
}

// ExperimentArm is one cohort arm with its assignment count.
type ExperimentArm struct {
	Arm        string
	Strategy   string
	SequenceID string
	Weight     int
	LeadCount  int
}

// Experiment is a prepared observational or randomized cohort.
type Experiment struct {
	ID              string
	CampaignID      string
	Name            string
	Mode            string
	Status          string
	Arms            []ExperimentArm
	AssignmentCount int
	CreatedAt       string
	UpdatedAt       string
}

// Snapshot is the raw operational store projection loaded in one read.
type Snapshot struct {
	Campaigns                 []CampaignRecord
	Leads                     []LeadRecord
	Gates                     []GateRecord
	Packets                   []Packet
	Experiments               []Experiment
	SequenceCount             int
	SuppressionCount          int
	ResponseDraftCount        int
	DeliveredCount            int
	UncertainCount            int
	FailedDeliveryCount       int
	ExperimentsCount          int
	ExperimentAssignmentCount int
}

// CampaignRecord is the raw campaign row before summary derivation.
type CampaignRecord struct {
	ID                string
	Line              string
	Project           string
	Title             string
	Status            string
	OfferJSON         string
	AudienceJSON      string
	SequenceIDsJSON   string
	ProofAssetsJSON   string
	EvidenceRefsJSON  string
	QualificationJSON string
}

// LeadRecord is the raw lead row before qualification derivation.
type LeadRecord struct {
	CampaignID   string
	LeadID       string
	DisplayLabel string
	Organization string
	County       string
	Tier         string
	Score        int
	Strategy     string
	Status       string
	Origin       string
	SourceFamily string
	SourceDate   string
}

// GateRecord is one evidence row from lead_gate_evidence.
type GateRecord struct {
	CampaignID   string
	LeadID       string
	Gate         string
	Status       string
	EvidenceRef  string
	EvidenceDate string
}
