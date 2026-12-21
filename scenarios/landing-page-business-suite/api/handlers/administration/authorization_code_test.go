package administration

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExchangeAuthorizationCodeRejectsOversizedBody(t *testing.T) {
	deps := testUserAuthDependencies()
	recorder := httptest.NewRecorder()
	body := bytes.Repeat([]byte("x"), 9<<10)
	ExchangeAuthorizationCode(deps, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/auth/token", bytes.NewReader(body)))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", recorder.Code)
	}
}
