package scholarly

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	scholarlyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly/scholarly_v1connect"

	"web-search/internal/scholarly"
)

type emptyOpenAlex struct{}

func (emptyOpenAlex) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
}

func TestScholarlyConnectJSONPreservesEmptyArraysAndCoverage(t *testing.T) {
	router := mux.NewRouter()
	Module(scholarly.NewService(emptyOpenAlex{})).Mount(router)
	req := httptest.NewRequest(http.MethodPost, scholarlyconnect.ScholarlyServiceSearchPapersProcedure,
		strings.NewReader(`{"query":"open terms","provider":"openalex"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"papers":[]`)
	require.Contains(t, rec.Body.String(), `"status":"empty"`)
	require.Contains(t, rec.Body.String(), `"count":0`)
	require.Contains(t, rec.Body.String(), `"degradations":[]`)
}

func TestScholarlyConnectRejectsOversizedRequests(t *testing.T) {
	router := mux.NewRouter()
	Module(scholarly.NewService(emptyOpenAlex{})).Mount(router)
	req := httptest.NewRequest(http.MethodPost, scholarlyconnect.ScholarlyServiceSearchPapersProcedure,
		strings.NewReader(`{"provider":"openalex","query":"`+strings.Repeat("x", requestLimitBytes)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Contains(t, rec.Body.String(), "resource_exhausted")
}
