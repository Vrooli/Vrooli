package research

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

const (
	unsolvedScienceURL   = "https://unsolvedscience.org/"
	unsolvedScienceData  = unsolvedScienceURL + "data/"
	unsolvedFlagship     = unsolvedScienceData + "shards/flagship.json"
	unsolvedPhysical     = unsolvedScienceData + "shards/physical-sciences.json"
	unsolvedGraveyard    = unsolvedScienceData + "graveyard.json"
	unsolvedMilestones   = unsolvedScienceData + "milestones.json"
	unsolvedVerified     = unsolvedScienceData + "verified.json"
	unsolvedScienceRepo  = "https://github.com/Okidoki9903/unsolved-science"
	unsolvedScienceFiles = unsolvedScienceRepo + "/blob/main/"
)

type CatalogVerification struct {
	Tier     string `json:"tier"`
	Adapter  string `json:"adapter"`
	Criteria string `json:"criteria"`
	Metric   string `json:"metric,omitempty"`
	Verifier string `json:"verifier,omitempty"`
}

type CatalogReference struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// CatalogRelatedRecord preserves a publisher's own evidence and status labels.
// Its relationship identifies whether the entry reports an attempt, milestone or
// published contribution. A reported contribution does not settle the parent.
type CatalogRelatedRecord struct {
	ID           string `json:"id"`
	Relationship string `json:"relationship"`
	Title        string `json:"title"`
	Description  string `json:"description,omitempty"`
	Status       string `json:"status,omitempty"`
	RecordURL    string `json:"record_url"`
	ReportSHA256 string `json:"report_sha256,omitempty"`
}

type unsolvedScienceProblem struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Statement    string `json:"statement"`
	Domain       string `json:"domain"`
	Status       string `json:"status"`
	Verification struct {
		Tier     string `json:"tier"`
		Adapter  string `json:"adapter"`
		Criteria string `json:"criteria"`
		Metric   string `json:"metric"`
		Verifier string `json:"verifier_repo"`
	} `json:"verification"`
	Sources []CatalogReference `json:"sources"`
}

func (r catalogReader) unsolvedScience(ctx context.Context, id string) (CatalogSource, error) {
	for _, endpoint := range []string{unsolvedFlagship, unsolvedPhysical} {
		var rows []unsolvedScienceProblem
		if err := r.getJSON(ctx, endpoint, &rows); err != nil {
			return CatalogSource{}, err
		}
		if len(rows) == 0 {
			return CatalogSource{}, fmt.Errorf("%w: %s returned an empty problem catalog", ErrCatalogUnavailable, endpoint)
		}
		for _, row := range rows {
			if row.ID != id {
				continue
			}
			if strings.TrimSpace(row.Title) == "" || strings.TrimSpace(row.Status) == "" {
				return CatalogSource{}, fmt.Errorf("%w: missing %s title or status for %q", ErrCatalogUnavailable, catalogUnsolvedScience, id)
			}
			related, err := r.unsolvedScienceRelated(ctx, id)
			if err != nil {
				return CatalogSource{}, err
			}
			return CatalogSource{
				Catalog: catalogUnsolvedScience, ExternalID: id, PageURL: unsolvedScienceURL + "problems/#" + id,
				DataURL: endpoint, Title: row.Title, Statement: row.Statement, Format: "text", Status: row.Status,
				Collection: row.Domain,
				Verification: &CatalogVerification{
					Tier: row.Verification.Tier, Adapter: row.Verification.Adapter,
					Criteria: row.Verification.Criteria, Metric: row.Verification.Metric, Verifier: row.Verification.Verifier,
				},
				References: row.Sources, RelatedRecords: related,
			}, nil
		}
	}
	return CatalogSource{}, fmt.Errorf("%w: %s problem %q in the flagship and physical sciences shards", ErrNotFound, catalogUnsolvedScience, id)
}

func (r catalogReader) unsolvedScienceRelated(ctx context.Context, id string) ([]CatalogRelatedRecord, error) {
	var graveyard []struct {
		ID         string `json:"id"`
		ProblemID  string `json:"problem_id"`
		Approach   string `json:"approach"`
		Reason     string `json:"reason"`
		Category   string `json:"category"`
		Submission string `json:"source_submission"`
		SHA256     string `json:"submission_sha256"`
	}
	var milestones []struct {
		ID       string `json:"id"`
		ParentID string `json:"parent_problem_id"`
		Title    string `json:"title"`
		Status   string `json:"status"`
		Verifier string `json:"verifier"`
	}
	var verified struct {
		Entries []struct {
			ProblemID      string `json:"problem_id"`
			Title          string `json:"title"`
			Kind           string `json:"kind"`
			Contribution   string `json:"contribution_type"`
			Summary        string `json:"summary"`
			SubmissionPath string `json:"submission_path"`
			SubmissionURL  string `json:"submission_url"`
		} `json:"entries"`
	}
	for _, input := range []struct {
		url string
		out any
	}{{unsolvedGraveyard, &graveyard}, {unsolvedMilestones, &milestones}, {unsolvedVerified, &verified}} {
		if err := r.getJSON(ctx, input.url, input.out); err != nil {
			return nil, err
		}
	}
	if graveyard == nil || milestones == nil || verified.Entries == nil {
		return nil, fmt.Errorf("%w: %s returned missing related records", ErrCatalogUnavailable, catalogUnsolvedScience)
	}
	records := make([]CatalogRelatedRecord, 0)
	for _, row := range graveyard {
		if row.ProblemID == id {
			recordURL := unsolvedGraveyard
			if row.Submission != "" {
				recordURL = unsolvedScienceFiles + row.Submission
			}
			records = append(records, CatalogRelatedRecord{
				ID: row.ID, Relationship: "dead_end", Title: row.Approach, Description: row.Reason,
				Status: row.Category, RecordURL: recordURL, ReportSHA256: row.SHA256,
			})
		}
	}
	for _, row := range milestones {
		if row.ParentID == id {
			records = append(records, CatalogRelatedRecord{
				ID: row.ID, Relationship: "milestone", Title: row.Title, Description: row.Verifier,
				Status: row.Status, RecordURL: unsolvedMilestones,
			})
		}
	}
	for _, row := range verified.Entries {
		if row.ProblemID == id || strings.HasPrefix(row.ProblemID, id+".") {
			records = append(records, CatalogRelatedRecord{
				ID: row.SubmissionPath, Relationship: "verified_" + row.Contribution, Title: row.Title,
				Description: row.Summary, Status: row.Kind, RecordURL: row.SubmissionURL,
			})
		}
	}
	slices.SortFunc(records, func(a, b CatalogRelatedRecord) int {
		if order := strings.Compare(a.Relationship, b.Relationship); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return records, nil
}
