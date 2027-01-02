package signin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/auth/authv1connect"
)

// Login is mounted outside the operator registry. Empty input must reach the
// generated handler and fail locally, before any call to the identity service.
func TestBrowserLoginRejectsEmptyInput(t *testing.T) {
	router := mux.NewRouter()
	Mount(router)
	req := httptest.NewRequest(http.MethodPost, authconnect.AuthServiceLoginProcedure, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	var failure struct{ Code string }
	if err := json.Unmarshal(out.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if out.Code != http.StatusBadRequest || failure.Code != connect.CodeInvalidArgument.String() || out.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unexpected login result: status %d, code %q", out.Code, failure.Code)
	}
}
