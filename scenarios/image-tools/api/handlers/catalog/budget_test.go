package catalog

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"image-tools/internal/httpx"

	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog/catalog_v1connect"
)

type swatch struct{}

func (swatch) Get(context.Context, string) (io.ReadCloser, string, error) {
	return io.NopCloser(strings.NewReader("swatch")), "image/png", nil
}

// A typed run is one network operation. Reapplying a network write deadline
// to the in-memory REST response used to return 500 before execution.
func TestTypedRunInheritsBudgetOnSynchronousRoutes(t *testing.T) {
	router := mux.NewRouter()
	Module(swatch{}, nil).Mount(router)
	edge := httpx.SyncBudgetFunc(func(w http.ResponseWriter, r *http.Request) {
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > httpx.SyncOperationBudget {
			t.Error("missing bounded operation context")
		}
		_, _ = io.WriteString(w, `{"jobId":"verified"}`)
	})
	router.Handle("/api/v1/ops/resize", edge)
	router.Handle("/api/v1/analysis/probe", edge)
	server := httptest.NewServer(router)
	defer server.Close()
	client := catalogconnect.NewToolServiceClient(server.Client(), server.URL)
	for _, op := range []string{"resize", "probe"} {
		req := toolCall(t, op, map[string]string{"image": "in/swatch"}, nil)
		result, err := client.RunTool(t.Context(), req)
		if err != nil {
			t.Errorf("%s: %v", op, err)
			continue
		}
		if result.Msg.GetResult().GetJobId() != "verified" && result.Msg.GetAnalysis().GetJobId() != "verified" {
			t.Errorf("%s lost its result: %v", op, result.Msg)
		}
	}
	// Outside a network request, no budget exists to inherit. A recorder
	// cannot extend a deadline. Keep the shared server's fail-closed behavior.
	rec := httptest.NewRecorder()
	edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("standalone recorder ran without a transport deadline: %v", rec.Code)
	}
}
