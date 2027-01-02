package content

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const maxContentBytes = 64 << 20

type handlers struct {
	client contentconnect.ContentAccessServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	client, base := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: contentconnect.NewContentAccessServiceClient(client, base, connect.WithSendMaxBytes(90<<20))}
}
func expiry(value string) (*timestamppb.Timestamp, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil || !t.After(time.Now()) {
		return nil, fmt.Errorf("expires-at must be a future RFC3339 timestamp")
	}
	return timestamppb.New(t), nil
}
func boundedFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxContentBytes {
		return nil, fmt.Errorf("file must be a regular file of at most 64 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxContentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxContentBytes {
		return nil, fmt.Errorf("file must contain between 1 byte and 64 MiB")
	}
	return data, nil
}
func (h *handlers) ingest(ctx cliapp.OperationContext) (*contentv1.IngestOwnedResponse, error) {
	until, err := expiry(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	data, err := boundedFile(ctx.Flag("file"))
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(ctx.Flag("source"))
	if name == "" {
		name = filepath.Base(ctx.Flag("file"))
	}
	resp, err := h.client.IngestOwned(context.Background(), connect.NewRequest(&contentv1.IngestOwnedRequest{Content: data, SourceName: name, PrivacyClass: ctx.Flag("privacy"), GrantExpiresAt: until}))
	if err != nil {
		return nil, cliapp.WrapAPIError("ingest owned document", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) ingestReport(_ cliapp.OperationContext, r *contentv1.IngestOwnedResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Document %s\nSHA-256 %s\nMedia type %s", r.DocumentId, r.ContentSha256, r.MediaType)}}
}
func (h *handlers) delegate(ctx cliapp.OperationContext) (*contentv1.DelegateReadResponse, error) {
	until, err := expiry(ctx.Flag("expires-at"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.DelegateRead(context.Background(), connect.NewRequest(&contentv1.DelegateReadRequest{DocumentId: ctx.Flag("document"), AgentRunId: ctx.Flag("run"), ExpiresAt: until}))
	if err != nil {
		return nil, cliapp.WrapAPIError("delegate document access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) delegateReport(ctx cliapp.OperationContext, _ *contentv1.DelegateReadResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Granted run %s access to document %s until %s.", ctx.Flag("run"), ctx.Flag("document"), ctx.Flag("expires-at"))}}
}
func (h *handlers) revoke(ctx cliapp.OperationContext) (*contentv1.RevokeReadResponse, error) {
	resp, err := h.client.RevokeRead(context.Background(), connect.NewRequest(&contentv1.RevokeReadRequest{DocumentId: ctx.Flag("document"), AgentRunId: ctx.Flag("run")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke document access", err, nil)
	}
	return resp.Msg, nil
}
func (*handlers) revokeReport(ctx cliapp.OperationContext, _ *contentv1.RevokeReadResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Revoked run %s access to document %s.", ctx.Flag("run"), ctx.Flag("document"))}}
}
