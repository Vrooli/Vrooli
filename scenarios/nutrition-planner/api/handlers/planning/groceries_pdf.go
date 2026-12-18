package planning

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/portability"
)

func (h *connectHandler) ExportGroceriesPDF(ctx context.Context, req *connect.Request[v1.ExportGroceriesPDFRequest]) (*connect.Response[v1.ExportGroceriesPDFResponse], error) {
	m := req.Msg
	preview, err := h.GetShoppingPreview(ctx, connect.NewRequest(&v1.GetShoppingPreviewRequest{
		WorkspaceId: m.WorkspaceId, ExpectedRevision: m.ExpectedRevision, FromDate: m.FromDate, ToDate: m.ToDate,
	}))
	if err != nil {
		return nil, err
	}
	lines := make([]portability.GroceryChecklistLine, 0, len(preview.Msg.Lines))
	for _, line := range preview.Msg.Lines {
		lines = append(lines, portability.GroceryChecklistLine{
			Label: line.Label, Aisle: line.Aisle, Need: line.Need, Stock: line.Stock, AvailableStock: line.AvailableStock, Remaining: line.Missing,
			Picked: line.Checked, HaveThis: line.HaveThis,
		})
	}
	scope, filename := "All saved plan dates and active manual items", "nooch-grocery-checklist.pdf"
	if m.FromDate != "" {
		scope = fmt.Sprintf("%s through %s · Active manual items included", m.FromDate, m.ToDate)
		filename = fmt.Sprintf("nooch-groceries-%s-to-%s.pdf", m.FromDate, m.ToDate)
	}
	content, err := portability.GroceryChecklistPDF(lines, scope, m.PageSize)
	if err != nil {
		var pageSize portability.InvalidGroceryPageSize
		if errors.As(err, &pageSize) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.ExportGroceriesPDFResponse{Filename: filename, Content: content, Revision: preview.Msg.Revision}), nil
}
