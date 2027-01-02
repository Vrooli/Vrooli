package sharing

import (
	"context"
	"fmt"
	"io"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"
	"google.golang.org/protobuf/encoding/protojson"

	"personal-planner/cli/internal/inputfile"
)

const GroupName = "sharing"

type handlers struct {
	owner  c.SharingServiceClient
	viewer c.SharedViewerServiceClient
	now    func() time.Time
}

func Register(app *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient := cliapp.NewRelativeConnectHTTPClient(app)
	h := handlers{
		owner:  c.NewSharingServiceClient(httpClient, ""),
		viewer: c.NewSharedViewerServiceClient(httpClient, ""),
		now:    time.Now,
	}
	return cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"SharingService.PreviewProjection":       cliapp.ProtoList(h.preview, previewReport),
		"SharingService.CreateGrant":             cliapp.ProtoMutation(h.create, createReport),
		"SharingService.ListOwnerGrants":         cliapp.ProtoList(h.list, h.listReport),
		"SharingService.RevokeGrant":             cliapp.ProtoMutation(h.revoke, revokeReport),
		"SharedViewerService.ViewGrantedRecords": cliapp.ProtoList(h.view, viewReport),
	})
}

func loadDraft(path string) (*v.ShareDraft, error) {
	file, size, err := inputfile.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open share draft: %w", err)
	}
	defer file.Close()
	const maxDraft = 192 * 1024
	if size > maxDraft {
		return nil, fmt.Errorf("share draft exceeds %d bytes", maxDraft)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxDraft+1))
	if err != nil {
		return nil, fmt.Errorf("read share draft: %w", err)
	}
	if len(raw) > maxDraft {
		return nil, fmt.Errorf("share draft exceeds %d bytes", maxDraft)
	}
	draft := &v.ShareDraft{}
	if err := protojson.Unmarshal(raw, draft); err != nil {
		return nil, fmt.Errorf("parse share draft: %w", err)
	}
	return draft, nil
}

func (h handlers) preview(op cliapp.OperationContext) (*v.PreviewProjectionResponse, error) {
	draft, err := loadDraft(op.Flag("draft"))
	if err != nil {
		return nil, err
	}
	result, err := h.owner.PreviewProjection(context.Background(), connect.NewRequest(&v.PreviewProjectionRequest{Draft: draft}))
	if err != nil {
		return nil, cliapp.WrapAPIError("preview share", err, nil)
	}
	return result.Msg, nil
}

func (h handlers) create(op cliapp.OperationContext) (*v.CreateGrantResponse, error) {
	draft, err := loadDraft(op.Flag("draft"))
	if err != nil {
		return nil, err
	}
	result, err := h.owner.CreateGrant(context.Background(), connect.NewRequest(&v.CreateGrantRequest{Draft: draft, PreviewDigest: op.Flag("preview-digest")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("grant access", err, nil)
	}
	return result.Msg, nil
}

func (h handlers) list(_ cliapp.OperationContext) (*v.ListOwnerGrantsResponse, error) {
	result, err := h.owner.ListOwnerGrants(context.Background(), connect.NewRequest(&v.ListOwnerGrantsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list shares", err, nil)
	}
	return result.Msg, nil
}

func (h handlers) revoke(op cliapp.OperationContext) (*v.RevokeGrantResponse, error) {
	result, err := h.owner.RevokeGrant(context.Background(), connect.NewRequest(&v.RevokeGrantRequest{GrantId: op.Positional("grant-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke access", err, nil)
	}
	return result.Msg, nil
}

func (h handlers) view(op cliapp.OperationContext) (*v.ViewGrantedRecordsResponse, error) {
	result, err := h.viewer.ViewGrantedRecords(context.Background(), connect.NewRequest(&v.ViewGrantedRecordsRequest{
		OwnerCode: op.Positional("owner-code"), GrantId: op.Positional("grant-id"),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("view shared commitments", err, nil)
	}
	return result.Msg, nil
}

func projectionReport(projection *v.ViewerProjection) cliapp.ListReport {
	var records []string
	for _, record := range projection.GetCommitments() {
		encoded, _ := protojson.Marshal(record)
		records = append(records, string(encoded))
	}
	return cliapp.ListReport{ResultsHeading: "Shared commitments", Results: records}
}

func previewReport(_ cliapp.OperationContext, result *v.PreviewProjectionResponse) cliapp.ListReport {
	report := projectionReport(result.Projection)
	report.Summary = []string{"Preview digest " + result.PreviewDigest}
	return report
}

func viewReport(_ cliapp.OperationContext, result *v.ViewGrantedRecordsResponse) cliapp.ListReport {
	return projectionReport(result.Projection)
}

func createReport(_ cliapp.OperationContext, result *v.CreateGrantResponse) cliapp.MutationReport {
	grant := result.GetGrant()
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Grant %s. Owner code %s.", grant.GetGrantId(), grant.GetOwnerCode())}}
}

func (h handlers) listReport(_ cliapp.OperationContext, result *v.ListOwnerGrantsResponse) cliapp.ListReport {
	now := h.now()
	grants := make([]string, 0, len(result.Grants))
	for _, grant := range result.Grants {
		expiry := time.Unix(grant.GetDraft().GetExpiresAtUnixSeconds(), 0)
		state := "active"
		switch {
		case grant.RevokedAtUnixSeconds != nil:
			state = "revoked"
		case !expiry.After(now):
			state = "expired"
		}
		grants = append(grants, fmt.Sprintf("%s · %s · expires %s", grant.GetGrantId(), state, expiry.UTC().Format(time.RFC3339)))
	}
	return cliapp.ListReport{ResultsHeading: "Issued shares", Results: grants}
}

func revokeReport(_ cliapp.OperationContext, result *v.RevokeGrantResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Revoked grant %s.", result.GetGrant().GetGrantId())}}
}
