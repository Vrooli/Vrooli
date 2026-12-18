package scholarly

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
	scholarlyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly/scholarly_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type handlers struct {
	client scholarlyconnect.ScholarlyServiceClient
}

func (h handlers) papers(ctx cliapp.RunContext) error {
	limit, err := resultLimit(ctx.Flag("limit"))
	if err != nil {
		return err
	}
	res, err := h.client.SearchPapers(context.Background(), connect.NewRequest(&pb.SearchPapersRequest{
		Query: ctx.Positional("query"), Provider: ctx.Flag("provider"), Limit: limit,
		PublishedFrom: ctx.Flag("published-from"), PublishedTo: ctx.Flag("published-to"),
		ArxivCategory: ctx.Flag("arxiv-category"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("search scholarly papers", err, nil)
	}
	return render(ctx, res.Msg, "Prior-work candidates", paperLines(res.Msg.Papers), res.Msg.Coverage)
}

func (h handlers) paper(ctx cliapp.RunContext) error {
	res, err := h.client.LookupPaper(context.Background(), connect.NewRequest(&pb.LookupPaperRequest{
		Id: ctx.Positional("id"), Provider: ctx.Flag("provider"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("look up scholarly paper", err, nil)
	}
	return render(ctx, res.Msg, "Exact paper matches", paperLines(res.Msg.Papers), res.Msg.Coverage)
}

func (h handlers) lemmas(ctx cliapp.RunContext) error {
	limit, err := resultLimit(ctx.Flag("limit"))
	if err != nil {
		return err
	}
	res, err := h.client.SearchLemmas(context.Background(), connect.NewRequest(&pb.SearchLemmasRequest{
		Query: ctx.Positional("query"), Provider: ctx.Flag("provider"), Limit: limit,
		Formality: ctx.Flag("formality"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("search scholarly lemmas", err, nil)
	}
	lines := make([]string, len(res.Msg.Lemmas))
	for i, row := range res.Msg.Lemmas {
		lines[i] = fmt.Sprintf("%s (%s, %s)\n  %s\n  %s", row.Name, row.Provider, row.Formality, row.Statement, row.CanonicalUrl)
	}
	return render(ctx, res.Msg, "Theorem and lemma candidates", lines, res.Msg.Coverage)
}

func resultLimit(value string) (int32, error) {
	if value == "" {
		return 0, nil
	}
	limit, err := strconv.ParseInt(value, 10, 32)
	if err != nil || limit < 1 || limit > 20 {
		return 0, fmt.Errorf("--limit must be an integer from 1 to 20")
	}
	return int32(limit), nil
}

func paperLines(papers []*pb.PaperCandidate) []string {
	lines := make([]string, len(papers))
	for i, row := range papers {
		status := row.Kind
		if row.Withdrawn {
			status += ", withdrawn"
		}
		lines[i] = fmt.Sprintf("%s (%s, %s)\n  %s", row.Title, row.Provider, status, row.CanonicalUrl)
	}
	return lines
}

func render(ctx cliapp.RunContext, response proto.Message, heading string, lines []string, coverage []*pb.ProviderCoverage) error {
	summary := make([]string, len(coverage))
	for i, row := range coverage {
		summary[i] = fmt.Sprintf("%s [%s] (%d)", row.Provider, row.Status, row.Count)
		if row.Detail != "" {
			summary[i] += " " + row.Detail
		}
	}
	return cliapp.RenderProtoListWithJSONOptions(ctx, response, cliapp.ListReport{
		Summary: summary, ResultsHeading: heading, Results: lines,
	}, protojson.MarshalOptions{EmitDefaultValues: true, Multiline: true, Indent: "  "})
}
