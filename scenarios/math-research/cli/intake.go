package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/vrooli/cli-core/cliapp"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
)

func previewCatalogEntry(ctx cliapp.OperationContext) (*researchv1.CatalogSnapshot, error) {
	definitions, err := definitionIDs(ctx)
	if err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.PreviewCatalogEntry, &researchv1.PreviewCatalogEntryRequest{
		Catalog: ctx.Positional("catalog"), ExternalId: ctx.Positional("external-id"), AdditionalDefinitionIds: definitions,
		AdditionalPriorityQueries: ctx.FlagValues("priority-query"), SkipPriority: ctx.BoolFlag("skip-priority"),
	})
	return response.GetSnapshot(), err
}

func importCatalogEntry(ctx cliapp.OperationContext) (*researchv1.CatalogSnapshot, error) {
	definitions, err := definitionIDs(ctx)
	if err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.ImportCatalogEntry, &researchv1.ImportCatalogEntryRequest{
		Catalog: ctx.Positional("catalog"), ExternalId: ctx.Positional("external-id"),
		AdditionalDefinitionIds: definitions, ExpectedSha256: ctx.Flag("sha256"),
	})
	return response.GetSnapshot(), err
}

func getCatalogSnapshot(ctx cliapp.OperationContext) (*researchv1.CatalogSnapshot, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.GetCatalogSnapshot, &researchv1.GetCatalogSnapshotRequest{
		SnapshotId: ctx.Positional("snapshot-id"),
	})
	return response.GetSnapshot(), err
}

func searchCatalogPriority(ctx cliapp.OperationContext) (*researchv1.CatalogSnapshot, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.SearchCatalogPriority, &researchv1.SearchCatalogPriorityRequest{
		SnapshotId: ctx.Positional("snapshot-id"), PublicQueries: ctx.FlagValues("public-query"),
	})
	return response.GetSnapshot(), err
}

func definitionIDs(ctx cliapp.OperationContext) ([]int32, error) {
	values := ctx.FlagValues("definition")
	ids := make([]int32, 0, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(value, 10, 32)
		if err != nil || id < 1 {
			return nil, fmt.Errorf("definition ID %q must be a positive integer", value)
		}
		ids = append(ids, int32(id))
	}
	return ids, nil
}

func recordStatementReview(ctx cliapp.OperationContext) (*researchv1.StatementReview, error) {
	notes, err := readText(ctx.Flag("notes"))
	if err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RecordStatementReview, &researchv1.RecordStatementReviewRequest{
		ProblemId: ctx.Positional("problem-id"), StatementSha256: ctx.Flag("statement-sha256"),
		TargetSha256: ctx.Flag("target-sha256"), Reviewer: ctx.Flag("reviewer"), Notes: notes,
		SourceSnapshotId: ctx.Flag("snapshot"),
	})
	return response.GetReview(), err
}

func catalogSnapshotSummary(snapshot *researchv1.CatalogSnapshot) []string {
	return []string{snapshot.SnapshotId, snapshot.Sha256, catalogDisplayText(snapshot.Source.Title), catalogDisplayText(snapshot.Source.Status)}
}

func renderCatalogSnapshot(_ cliapp.OperationContext, snapshot *researchv1.CatalogSnapshot) cliapp.ListReport {
	results := []string{catalogDisplayText(snapshot.Source.Statement)}
	for _, definition := range snapshot.Source.Definitions {
		text := catalogDisplayText(definition.Text)
		if text == "" {
			text = "Unavailable from publisher"
		}
		origin := "Additional"
		if definition.Referenced {
			origin = "Referenced"
		}
		results = append(results, fmt.Sprintf("%s definition %d\n%s", origin, definition.Id, text))
	}
	if verification := snapshot.Source.Verification; verification != nil {
		results = append(results, fmt.Sprintf("Verification (%s, %s)\n%s\n%s",
			catalogDisplayText(verification.Tier), catalogDisplayText(verification.Adapter),
			catalogDisplayText(verification.Criteria), catalogDisplayText(verification.Verifier)))
	}
	for _, reference := range snapshot.Source.References {
		results = append(results, catalogDisplayText(reference.Label+"\n"+reference.Url))
	}
	for _, record := range snapshot.Source.RelatedRecords {
		detail := fmt.Sprintf("%s (%s, %s)\n%s\n%s\n%s",
			record.Id, record.Relationship, record.Status, record.Title, record.Description, record.RecordUrl)
		results = append(results, catalogDisplayText(detail))
	}
	results = append(results, renderPriorityCheck("Palomar", snapshot.PriorityCheck)...)
	results = append(results, renderPriorityCheck("GitHub", snapshot.GithubPriorityCheck)...)
	return cliapp.ListReport{Summary: catalogSnapshotSummary(snapshot), Results: results}
}

func renderPriorityCheck(provider string, check *researchv1.CatalogPriorityCheck) []string {
	if check == nil {
		return nil
	}
	var results []string
	switch check.Status {
	case "candidate_matches":
		results = append(results, provider+" found candidate records. Mathematical equivalence requires review.")
	case "no_matches":
		results = append(results, "The "+provider+" queries returned no candidate records.")
	case "incomplete":
		results = append(results, "The "+provider+" search was incomplete.")
	case "unavailable":
		results = append(results, "The "+provider+" search was unavailable.")
	}
	for _, candidate := range check.Candidates {
		detail := candidate.RegistryStatus
		if candidate.Kind != "" {
			detail = strings.ReplaceAll(candidate.Kind, "_", " ")
		}
		results = append(results, fmt.Sprintf("%s (%s)\n%s\n%s", candidate.Id,
			catalogDisplayText(detail), catalogDisplayText(candidate.Title), catalogDisplayText(candidate.RecordUrl)))
	}
	for _, query := range check.Queries {
		if query.Issue != "" {
			results = append(results, fmt.Sprintf("%s query %q: %s", provider, query.Text, catalogDisplayText(query.Issue)))
		}
	}
	return results
}

func catalogDisplayText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}
