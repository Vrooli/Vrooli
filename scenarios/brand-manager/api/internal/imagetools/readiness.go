package imagetools

import (
	"context"
	"errors"
	"time"

	"brand-manager/internal/generation"

	"connectrpc.com/connect"

	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
)

// Status reports image-tools reachability + per-operation readiness via
// ModelsService.ExplainResolution. It never errors.
func (c *Client) Status(ctx context.Context) generation.ImageBackendStatus {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	baseURL, err := c.resolve(ctx)
	if err != nil {
		return generation.ImageBackendStatus{Available: false, Detail: "Image Tools is not reachable. Check its connection and running status."}
	}
	client := modelsconnect.NewModelsServiceClient(c.httpClient, baseURL)

	ops := []struct{ brand, image string }{
		{brandOpGenerate, opTextToImage},
		{brandOpEdit, opEditInstruct},
		{brandOpRemoveBackground, opBackgroundRemove},
	}
	statuses := make([]generation.ImageOperationStatus, 0, len(ops))
	reachable := false
	for _, op := range ops {
		st := generation.ImageOperationStatus{Operation: op.brand}
		resp, err := client.ExplainResolution(ctx, connect.NewRequest(&modelsv1.ExplainResolutionRequest{
			Operation:     op.image,
			AllowByok:     true,
			QualityPolicy: "quality",
		}))
		if err != nil {
			st.Ready = false
			st.Hint = explainErrorHint(err)
			statuses = append(statuses, st)
			continue
		}
		reachable = true
		res := resp.Msg.GetResolution()
		st.ModelID = res.GetModelId()
		st.Tier = res.GetTier()
		st.Ready = res.GetModelId() != ""
		st.Hint = res.GetCaveat()
		st.Warnings = append([]string(nil), res.GetWarnings()...)
		if st.Hint == "" && len(st.Warnings) > 0 {
			st.Hint = st.Warnings[0]
		}
		statuses = append(statuses, st)
	}
	if !reachable {
		return generation.ImageBackendStatus{Available: false, Detail: "image-tools did not resolve any image operation", Operations: statuses}
	}
	return generation.ImageBackendStatus{Available: true, Operations: statuses}
}

// explainErrorHint turns an ExplainResolution error into a short readiness hint.
func explainErrorHint(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded {
		return "Image Tools took too long to check this model."
	}
	if connect.CodeOf(err) == connect.CodeUnavailable {
		return "image-tools is not reachable"
	}
	return "Image Tools could not check this operation. Check model readiness."
}
