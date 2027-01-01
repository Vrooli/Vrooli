// Package review exposes the same immutable proposal operations as the Atlas UI.
package review

import (
	"connectrpc.com/connect"
	"context"
	"fmt"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review/review_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"io"
	"os"
	"strconv"
)

const GroupName = "proposal"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := handlers{rpc.NewReviewServiceClient(client, base)}
	return cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"ReviewService.ListProposals":   h.list,
		"ReviewService.GetProposal":     h.get,
		"ReviewService.ReadContent":     h.read,
		"ReviewService.ReviseProposal":  h.revise,
		"ReviewService.ReviewSelection": h.review,
		"ReviewService.ApplySelection":  h.apply,
	})
}

type handlers struct{ client rpc.ReviewServiceClient }

func summary(p *pb.ProposalSummary) string {
	return fmt.Sprintf("%s · %s · %d changes · %s@%d", p.Title, p.State, p.EntryCount, p.Id, p.Revision)
}

func (h handlers) list(ctx cliapp.RunContext) error {
	result, err := h.client.ListProposals(context.Background(), connect.NewRequest(&pb.ListProposalsRequest{WorldId: ctx.Positional("world"), Cursor: ctx.Flag("cursor")}))
	if err != nil {
		return cliapp.WrapAPIError("list proposals", err, nil)
	}
	report := cliapp.ListReport{ResultsHeading: "Proposals"}
	for _, p := range result.Msg.Proposals {
		report.Results = append(report.Results, summary(p))
	}
	if len(report.Results) == 0 {
		report.Results = []string{"No proposals in this world."}
	}
	if result.Msg.NextCursor != "" {
		report.RetrievalHints = []string{"Continue with --cursor " + result.Msg.NextCursor}
	}
	return cliapp.RenderProtoList(ctx, result.Msg, report)
}

func number(s string) (uint32, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(s, 10, 32)
	return uint32(n), err
}

func (h handlers) get(ctx cliapp.RunContext) error {
	rev, err := number(ctx.Flag("revision"))
	if err != nil {
		return err
	}
	return render(ctx, h.client.GetProposal, &pb.GetProposalRequest{Id: ctx.Positional("id"), Revision: rev})
}

func (h handlers) read(ctx cliapp.RunContext) error {
	rev, err := number(ctx.Flag("revision"))
	if err != nil {
		return err
	}
	offset, err := number(ctx.Flag("offset"))
	if err != nil {
		return err
	}
	base := false
	if flag := ctx.Flag("base"); flag != "" {
		base, err = strconv.ParseBool(flag)
		if err != nil {
			return err
		}
	}
	resp, err := h.client.ReadContent(context.Background(), connect.NewRequest(&pb.ReadContentRequest{Id: ctx.Flag("id"), Path: ctx.Positional("path"), Revision: rev, Base: base, Offset: offset, ExpectedDigest: ctx.Flag("digest")}))
	if err != nil {
		return cliapp.WrapAPIError("read proposal content", err, nil)
	}
	return cliapp.PrintProtoJSON(ctx.Stdout(), resp.Msg)
}

func decode(name string, msg proto.Message) error {
	f := os.Stdin
	if name != "" && name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		f = file
	}
	data, err := io.ReadAll(io.LimitReader(f, (96<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 96<<20 {
		return fmt.Errorf("request file exceeds 96 MiB")
	}
	return protojson.Unmarshal(data, msg)
}

func (h handlers) revise(ctx cliapp.RunContext) error {
	req := &pb.ReviseProposalRequest{}
	if err := decode(ctx.Flag("from-file"), req); err != nil {
		return err
	}
	return render(ctx, h.client.ReviseProposal, req)
}

func (h handlers) review(ctx cliapp.RunContext) error {
	req := &pb.ReviewSelectionRequest{}
	if err := decode(ctx.Flag("from-file"), req); err != nil {
		return err
	}
	return render(ctx, h.client.ReviewSelection, req)
}

func (h handlers) apply(ctx cliapp.RunContext) error {
	req := &pb.ApplySelectionRequest{}
	if err := decode(ctx.Flag("from-file"), req); err != nil {
		return err
	}
	return render(ctx, h.client.ApplySelection, req)
}

func render[T any](ctx cliapp.RunContext, call func(context.Context, *connect.Request[T]) (*connect.Response[pb.Proposal], error), req *T) error {
	resp, err := call(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("proposal", err, nil)
	}
	p := resp.Msg
	if ctx.JSON() {
		return cliapp.PrintProtoJSON(ctx.Stdout(), p)
	}
	w := ctx.Stdout()
	fmt.Fprintln(w, summary(p.Summary))
	fmt.Fprintf(w, "World %s@%d\nManifest %s\n", p.Summary.WorldId, p.Summary.WorldRevision, p.Summary.ManifestDigest)
	for _, line := range []string{p.Rationale, p.Acceptance, p.PlanRef} {
		if line != "" {
			fmt.Fprintln(w, line)
		}
	}
	if p.Selection != nil {
		fmt.Fprintln(w, "Selection", p.Selection.Digest)
	}
	for _, e := range p.Entries {
		status := ""
		if p.Selection != nil {
			status = "excluded"
			for _, path := range p.Selection.Paths {
				if path == e.Path {
					status = "selected"
				}
			}
		}
		fmt.Fprintln(w, e.Operation, e.Path, e.Owner, status)
		for _, finding := range e.Findings {
			fmt.Fprintln(w, " ", finding.Severity, finding.Message)
		}
	}
	for _, f := range p.Limitations {
		fmt.Fprintln(w, f.Message)
	}
	for _, r := range p.Receipts {
		fmt.Fprintln(w, r.Path, r.State, r.Detail, r.ReceiptRef)
	}
	return nil
}
