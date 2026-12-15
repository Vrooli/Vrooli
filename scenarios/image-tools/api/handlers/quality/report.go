package quality

import (
	"context"
	"fmt"
	"io"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	qualityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality"
	internalquality "image-tools/internal/quality"
	"google.golang.org/protobuf/encoding/protojson"
)

const maxEvaluationReportBytes = 4 << 20

func (h *Deps) GetEvaluationReport(ctx context.Context, req *connect.Request[qualityv1.GetEvaluationReportRequest]) (*connect.Response[qualityv1.EvaluationReport], error) {
	jobID := req.Msg.GetJobId()
	if _, err := uuid.Parse(jobID); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid quality job id"))
	}
	ref := "outputs/" + jobID + "/quality.json"
	reader, _, err := h.Store.Get(ctx, ref)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("quality report not found"))
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxEvaluationReportBytes+1))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("read quality report"))
	}
	if len(raw) > maxEvaluationReportBytes {
		return nil, connect.NewError(connect.CodeResourceExhausted, fmt.Errorf("quality report exceeds size limit"))
	}
	report := &qualityv1.EvaluationReport{}
	if err := protojson.Unmarshal(raw, report); err != nil || report.GetJobId() != jobID || report.GetResultRef() != ref || internalquality.VerifyReport(report) != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("retained quality report is invalid"))
	}
	return connect.NewResponse(report), nil
}
