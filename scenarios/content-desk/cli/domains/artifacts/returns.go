package artifacts

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) readinessCall(ctx cliapp.OperationContext) (*v1.GetReleaseReadinessResponse, error) {
	m := &v1.GetReleaseReadinessRequest{DraftId: ctx.Positional("id")}
	if raw := ctx.Flag("intent-json"); raw != "" {
		m.Intent = &v1.ReleaseIntent{}
		if err := protojson.Unmarshal([]byte(raw), m.Intent); err != nil {
			return nil, fmt.Errorf("invalid intent: %w", err)
		}
	}
	res, err := h.client.GetReleaseReadiness(context.Background(), connect.NewRequest(m))
	if err != nil {
		return nil, cliapp.WrapAPIError("read release readiness", err, nil)
	}
	return res.Msg, nil
}

func readinessReport(_ cliapp.OperationContext, m *v1.GetReleaseReadinessResponse) cliapp.ListReport {
	rows := []string{fmt.Sprintf("Revision %s · %s · %s", m.GetPreview().GetDraftRevisionId(), m.GetChannel(), m.GetWorkScope()),
		fmt.Sprintf("Approval %s · execution %s · customer outcome %s", m.Approval, m.Execution, m.CustomerOutcome)}
	for _, reason := range m.Reasons {
		rows = append(rows, reason.Owner+" · "+reason.Code+" · "+reason.Action)
	}
	return cliapp.ListReport{Summary: []string{m.Decision, m.NextPrivateAction}, ResultsHeading: "Release evidence", Results: rows}
}

func (h *handlers) returnsCall(ctx cliapp.OperationContext) (*v1.ListStudioReturnsResponse, error) {
	res, err := h.client.ListStudioReturns(context.Background(), connect.NewRequest(&v1.ListStudioReturnsRequest{DraftId: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list studio takes", err, nil)
	}
	return res.Msg, nil
}
func returnsReport(_ cliapp.OperationContext, m *v1.ListStudioReturnsResponse) cliapp.ListReport {
	rows := []string{}
	for _, take := range m.Results {
		rows = append(rows, takeLine(take))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d studio returns", len(rows))}, ResultsHeading: "Returned media", Results: rows}
}
func takeLine(t *v1.StudioReturn) string {
	a := t.GetCandidate()
	return fmt.Sprintf("%s · %s %s · %s · %s · revision %s", t.GetId(), a.GetProducingScenario(), a.GetProducerVersion(), t.GetAssetStatus(), t.GetDisposition(), t.GetRevisionId())
}
func takeReport(t *v1.StudioReturn) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{takeLine(t)}}
}
func (h *handlers) revisionCall(ctx cliapp.OperationContext) (*v1.GetDraftRevisionResponse, error) {
	res, err := h.client.GetDraftRevision(context.Background(), connect.NewRequest(&v1.GetDraftRevisionRequest{DraftId: ctx.Positional("id"), RevisionId: ctx.Flag("revision-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("inspect revision", err, nil)
	}
	return res.Msg, nil
}
func revisionReport(_ cliapp.OperationContext, m *v1.GetDraftRevisionResponse) cliapp.ListReport {
	r := m.GetRevision()
	results := []string{r.GetBody()}
	for _, a := range r.GetAttachments() {
		results = append(results, fmt.Sprintf("%d · %s · %s · %s", a.Position, a.Role, a.AssetId, a.ContentSha256))
	}
	return cliapp.ListReport{Summary: []string{"Historical revision " + r.GetRevisionId()}, ResultsHeading: "Saved wording and media", Results: results}
}
func returnGuard(ctx cliapp.OperationContext) (*v1.DraftRevisionGuard, error) {
	g := &v1.DraftRevisionGuard{}
	if err := protojson.Unmarshal([]byte(ctx.Flag("guard-json")), g); err != nil {
		return nil, fmt.Errorf("invalid revision guard: %w", err)
	}
	return g, nil
}
func (h *handlers) recordReturnCall(ctx cliapp.OperationContext) (*v1.RecordStudioReturnResponse, error) {
	guard, err := returnGuard(ctx)
	if err != nil {
		return nil, err
	}
	var position int64
	if raw := ctx.Flag("position"); raw != "" {
		position, err = strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid position: %w", err)
		}
	}
	m := &v1.RecordStudioReturnRequest{Language: ctx.Flag("language"), Guard: guard, ProjectId: ctx.Flag("project-id"), CampaignId: ctx.Flag("campaign-id"), AssetId: ctx.Flag("asset-id"),
		ExpectedContentSha256: ctx.Flag("expected-content-sha256"), ProducingScenario: ctx.Flag("producing-scenario"), ProducerVersion: ctx.Flag("producer-version"),
		Role: ctx.Flag("role"), AltText: ctx.Flag("alt-text"), Position: int32(position), AspectRatio: ctx.Flag("aspect-ratio"), Brief: ctx.Flag("brief"), ParentReturnId: ctx.Flag("parent-return-id")}
	res, err := h.client.RecordStudioReturn(context.Background(), connect.NewRequest(m))
	if err != nil {
		return nil, cliapp.WrapAPIError("retain studio take", err, nil)
	}
	return res.Msg, nil
}
func (h *handlers) decideReturnCall(ctx cliapp.OperationContext) (*v1.DecideStudioReturnResponse, error) {
	guard, err := returnGuard(ctx)
	if err != nil {
		return nil, err
	}
	m := &v1.DecideStudioReturnRequest{Guard: guard, ReturnId: ctx.Flag("return-id"), Disposition: ctx.Flag("disposition"), Correction: ctx.Flag("correction"), ExpectedReleaseVersion: ctx.Flag("expected-release-version")}
	if raw := ctx.Flag("companions-json"); raw != "" {
		var rows []json.RawMessage
		if err = json.Unmarshal([]byte(raw), &rows); err != nil {
			return nil, fmt.Errorf("invalid companions: %w", err)
		}
		for _, row := range rows {
			side := &v1.CompanionSelection{}
			if err = protojson.Unmarshal(row, side); err != nil {
				return nil, fmt.Errorf("invalid companion: %w", err)
			}
			m.Companions = append(m.Companions, side)
		}
	}
	res, err := h.client.DecideStudioReturn(context.Background(), connect.NewRequest(m))
	if err != nil {
		return nil, cliapp.WrapAPIError("decide studio take", err, nil)
	}
	return res.Msg, nil
}

func readCreative(ctx cliapp.OperationContext) (*v1.CreativeContext, error) {
	raw := ctx.Flag("creative-json")
	if raw == "" {
		return nil, nil
	}
	m := &v1.CreativeContext{}
	if err := protojson.Unmarshal([]byte(raw), m); err != nil {
		return nil, fmt.Errorf("invalid creative context: %w", err)
	}
	return m, nil
}

func (h *handlers) targetsCall(ctx cliapp.OperationContext) (*v1.ListReleaseTargetsResponse, error) {
	res, err := h.client.ListReleaseTargets(context.Background(), connect.NewRequest(&v1.ListReleaseTargetsRequest{DraftId: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("inspect eligible routes", err, nil)
	}
	return res.Msg, nil
}
func targetsReport(_ cliapp.OperationContext, m *v1.ListReleaseTargetsResponse) cliapp.ListReport {
	var rows []string
	for _, t := range m.Targets {
		rows = append(rows, fmt.Sprintf("%s · %s · %s · %s · %s %s", t.Label, t.Destination, t.Lane, t.Route, t.Eligibility, t.Reason))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d account routes", len(rows))}, ResultsHeading: "Account checks", Results: rows}
}
