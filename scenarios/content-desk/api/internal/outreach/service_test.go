package outreach

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixtureStore(t *testing.T) *SQLiteStore {
	t.Helper()
	dir := t.TempDir()
	schemaPath := filepath.Join("..", "..", "..", "outreach", "schema", "schema-v4.sql")
	schema, err := os.ReadFile(schemaPath)
	require.NoError(t, err, "canonical outreach schema must be readable from the package")
	dbPath := filepath.Join(dir, "outreach.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(string(schema))
	require.NoError(t, err)
	mustExec(t, db, `INSERT INTO campaigns (id, line, project, title, status, offer_json, audience_json, sequence_ids_json, proof_assets_json, evidence_refs_json, qualification_json) VALUES
		('camp-a', 'O1', 'proj-a', 'Campaign A', 'prepared_not_approved', '{"name":"Offer A","summary":"Summary A","price_state":"proposed"}', '{"who":"Buyers A"}', '["seq-a"]', '[{"name":"Proof shared","path":"outreach/proof/shared/index.html","status":"prepared"}]', '["evidence/a.md"]', '{"required_gates":["public_business_page","reachability","manual_review"]}'),
		('camp-b', 'O2', 'proj-b', 'Campaign B', 'prepared_awaiting_offer_release', '{"name":"Offer B","summary":"Summary B","price_state":"reserve/held; no live checkout or release"}', '{"who":"Buyers B"}', '["seq-b","seq-b2"]', '[{"name":"Proof shared","path":"outreach/proof/shared/index.html","status":"prepared"},{"name":"Proof B","path":"outreach/proof/b/index.html","status":"prepared"}]', '["evidence/b.md"]', '{"required_gates":["real_business","registration","exclusions"]}')`)
	mustExec(t, db, `INSERT INTO leads (campaign_id, lead_id, display_label, organization, county, tier, score, strategy, status, origin, source_family, source_date) VALUES
		('camp-a', 'L1', 'Lead One', 'Org One', 'Camden', 'A', 90, 'meta', 'prepared_not_approved', 'public_business', 'website', '2026-12-15'),
		('camp-a', 'L2', 'Lead Two', 'Org Two', 'Burlington', 'B', 70, 'meta', 'prepared_unqualified', 'public_business', 'website', '2026-12-15'),
		('camp-a', 'L3', 'Lead Three', '', 'Gloucester', 'C', 40, 'meta', 'prepared_unqualified', 'public_business', 'directory', '2026-12-15'),
		('camp-b', 'L4', 'lead L4', '', 'Camden', 'A', 84, 'alpha', 'prepared_unqualified', 'public_business', 'website', '2026-12-15')`)
	mustExec(t, db, `INSERT INTO lead_gate_evidence (campaign_id, lead_id, gate, status, evidence_ref, evidence_date, recorded_by, recorded_at) VALUES
		('camp-a', 'L1', 'public_business_page', 'pass', 'https://one.example', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L1', 'reachability', 'pass', 'https://one.example/contact', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L1', 'manual_review', 'pass', 'evidence/a.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L2', 'public_business_page', 'pass', 'https://two.example', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L2', 'reachability', 'unknown', 'evidence/a.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L3', 'public_business_page', 'pass', 'https://three.example', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L3', 'reachability', 'pass', 'https://three.example/contact', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-a', 'L3', 'manual_review', 'fail', 'evidence/a.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-b', 'L4', 'real_business', 'pass', 'evidence/b.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-b', 'L4', 'registration', 'unknown', 'evidence/b.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z'),
		('camp-b', 'L4', 'exclusions', 'unknown', 'evidence/b.md', '2026-12-15', 'agent', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO approvals (proposal_id, campaign_id, lead_id, draft_id, state, created_at, updated_at) VALUES
		('p1', 'camp-a', 'L1', 'd1', 'prepared_not_submitted', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z'),
		('p2', 'camp-b', 'L4', 'd2', 'prepared_not_submitted', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO sequences (id, campaign_id, title, status, channel, sha256, raw_json) VALUES
		('seq-a', 'camp-a', 'Seq A', 'draft', 'email_copy_artifact_only', 'hash-a', '{}'),
		('seq-b', 'camp-b', 'Seq B', 'draft', 'email_copy_artifact_only', 'hash-b', '{}')`)
	mustExec(t, db, `INSERT INTO suppressions (kind, value, reason, source, created_by, created_at) VALUES
		('email', 'suppressed@example.invalid', 'opt-out', 'test', 'operator', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO response_drafts (campaign_id, lead_id, reply_class, body, created_at) VALUES
		('camp-a', 'L1', 'positive', 'Draft body', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO experiments (id, campaign_id, name, mode, arms_json, status, created_at, updated_at) VALUES
		('exp-1', 'camp-a', 'Cohorts', 'observational_strategy', '[{"arm":"alpha","strategy":"meta","sequence_id":"seq-a","weight":1},{"arm":"beta","strategy":"sample","sequence_id":"seq-a","weight":1}]', 'assigned', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO experiment_assignments (experiment_id, campaign_id, lead_id, arm, strategy, sequence_id, assigned_at) VALUES
		('exp-1', 'camp-a', 'L1', 'alpha', 'meta', 'seq-a', '2026-12-15T10:00:00Z'),
		('exp-1', 'camp-a', 'L2', 'alpha', 'meta', 'seq-a', '2026-12-15T10:00:00Z'),
		('exp-1', 'camp-a', 'L3', 'beta', 'sample', 'seq-a', '2026-12-15T10:00:00Z')`)
	mustExec(t, db, `INSERT INTO deliveries (command_id, campaign_id, lead_id, state, created_at, updated_at) VALUES
		('c1', 'camp-a', 'L1', 'uncertain', '2026-12-15T10:00:00Z', '2026-12-15T10:00:00Z')`)

	rulesPath := filepath.Join(dir, "rules.json")
	require.NoError(t, os.WriteFile(rulesPath, []byte(`{"updated":"2026-12-15","review_status":"operator_legal_review_required"}`), 0o600))
	sourcesPath := filepath.Join(dir, "sources.json")
	require.NoError(t, os.WriteFile(sourcesPath, []byte(`{"updated":"2026-12-15","review_status":"operator_review_required","families":{"a":{},"b":{}}}`), 0o600))
	return NewSQLiteStore(Paths{Dir: dir, DBPath: dbPath, RulesPath: rulesPath, SourcesPath: sourcesPath})
}

func mustExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	_, err := db.Exec(query)
	require.NoError(t, err)
}

func TestReaderOverviewDerivesQualificationAndZeroSendBoundary(t *testing.T) {
	reader := NewReader(fixtureStore(t))
	overview, err := reader.Overview(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, overview.CampaignCount)
	require.Equal(t, 4, overview.LeadCount)
	require.Equal(t, 1, overview.QualifiedLeadCount)
	require.Equal(t, 2, overview.HeldLeadCount)
	require.Equal(t, 1, overview.FailedLeadCount)
	require.Equal(t, 2, overview.SequenceCount)
	require.Equal(t, 2, overview.PreparedPacketCount)
	require.Equal(t, 0, overview.SubmittedCount)
	require.Equal(t, 0, overview.ApprovedCount)
	require.Equal(t, 0, overview.DeliveredCount)
	require.Equal(t, 1, overview.UncertainDeliveryCount)
	require.Equal(t, 1, overview.SuppressionCount)
	require.Equal(t, 1, overview.ResponseDraftCount)
	require.Equal(t, 1, overview.ExperimentCount)
	require.Equal(t, 3, overview.ExperimentAssignmentCount)
	require.Equal(t, 2, overview.ProofAssetCount)
	require.Equal(t, "2026-12-15", overview.RulesUpdated)
	require.Equal(t, "operator_legal_review_required", overview.RulesReviewStatus)
	require.Equal(t, 2, overview.SourceFamilyCount)
	require.Contains(t, strings.Join(overview.NextActions, " "), "2 prepared approval packet(s)")
	require.Contains(t, strings.Join(overview.NextActions, " "), "Offer release")
	require.Contains(t, strings.Join(overview.NextActions, " "), "2 lead(s) remain held")
}

func TestReaderCampaignDetailExposesGateEvidenceAndHeldState(t *testing.T) {
	reader := NewReader(fixtureStore(t))
	campaign, leads, err := reader.Campaign(context.Background(), "camp-b")
	require.NoError(t, err)
	require.Equal(t, "camp-b", campaign.ID)
	require.Equal(t, 1, campaign.LeadCount)
	require.Equal(t, 1, campaign.HeldLeadCount)
	require.Equal(t, 1, campaign.PacketCount)
	require.Equal(t, 0, campaign.ApprovedCount)
	require.Len(t, campaign.ProofAssets, 2)
	require.Len(t, leads, 1)
	lead := leads[0]
	require.Equal(t, "L4", lead.LeadID)
	require.Equal(t, "held", lead.Qualification)
	require.Len(t, lead.Gates, 3)
	require.Equal(t, "registration", lead.Gates[1].Gate)
	require.Equal(t, "unknown", lead.Gates[1].Status)
	require.Equal(t, "evidence/b.md", lead.Gates[1].EvidenceRef)
}

func TestReaderLeadsMarksMissingGateInsteadOfInventingPass(t *testing.T) {
	reader := NewReader(fixtureStore(t))
	leads, err := reader.Leads(context.Background(), "camp-a", "held")
	require.NoError(t, err)
	require.Len(t, leads, 1)
	require.Equal(t, "L2", leads[0].LeadID)
	require.Equal(t, "held", leads[0].Qualification)
	require.Len(t, leads[0].Gates, 3)
	require.Equal(t, "public_business_page", leads[0].Gates[0].Gate)
	require.Equal(t, "pass", leads[0].Gates[0].Status)
	require.Equal(t, "reachability", leads[0].Gates[1].Gate)
	require.Equal(t, "unknown", leads[0].Gates[1].Status)
	require.Equal(t, "manual_review", leads[0].Gates[2].Gate)
	require.Equal(t, "missing", leads[0].Gates[2].Status)

	_, err = reader.Leads(context.Background(), "", "invented")
	require.ErrorIs(t, err, ErrInvalidQualificationFilter)
}

func TestReaderDeduplicatesProofAssetsAndCountsExperimentArms(t *testing.T) {
	reader := NewReader(fixtureStore(t))
	assets, err := reader.ProofAssets(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, assets, 2)
	require.Equal(t, "outreach/proof/b/index.html", assets[0].Path)
	require.Equal(t, []string{"camp-b"}, assets[0].CampaignIDs)
	require.Equal(t, "outreach/proof/shared/index.html", assets[1].Path)
	require.Equal(t, []string{"camp-a", "camp-b"}, assets[1].CampaignIDs)

	experiments, err := reader.Experiments(context.Background(), "camp-a")
	require.NoError(t, err)
	require.Len(t, experiments, 1)
	require.Equal(t, 3, experiments[0].AssignmentCount)
	require.Len(t, experiments[0].Arms, 2)
	require.Equal(t, 2, experiments[0].Arms[0].LeadCount)
	require.Equal(t, 1, experiments[0].Arms[1].LeadCount)
}

func TestReaderPacketsFilterAndValidation(t *testing.T) {
	reader := NewReader(fixtureStore(t))
	packets, err := reader.Packets(context.Background(), "camp-a", "", "prepared_not_submitted")
	require.NoError(t, err)
	require.Len(t, packets, 1)
	require.Equal(t, "p1", packets[0].ProposalID)

	_, err = reader.Packets(context.Background(), "", "", "mystery")
	require.ErrorIs(t, err, ErrInvalidPacketState)

	_, _, err = reader.Campaign(context.Background(), "missing")
	require.True(t, errors.Is(err, ErrCampaignNotFound))
}
