package review

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func mount(t *testing.T, support *Support) *mux.Router {
	t.Helper()
	router := mux.NewRouter()
	Module(support).Mount(router)
	return router
}

func TestListStreamsTheLedger(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`{"count":1,"items":[]}`), nil
	}}
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/items", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"count":1,"items":[]}`, recorder.Body.String())
	require.Equal(t, []string{"--owner", "/owner", "list", "--json"}, gotArgs)
}

func TestShowRejectsAnInvalidID(t *testing.T) {
	support := &Support{Owner: "/owner", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
		t.Fatal("worker must not run for an invalid id")
		return nil, nil
	}}
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/items/Bad_ID", nil))
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestVerdictRejectsUnboundOrNonOperatorReview(t *testing.T) {
	support := &Support{Owner: "/owner", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
		t.Fatal("worker must not run for an invalid verdict")
		return nil, nil
	}}
	valid := `{"deliverable_id":"outreach-aq-001","version":"v1","sha256":"` + strings.Repeat("a", 64) +
		`","review_binding":"` + strings.Repeat("b", 64) + `","source":"hub","judge":"operator","decision":"rate_only"}`
	cases := []string{
		strings.Replace(valid, `"review_binding":"`+strings.Repeat("b", 64)+`",`, ``, 1),
		strings.Replace(valid, strings.Repeat("b", 64), strings.Repeat("B", 64), 1),
		strings.Replace(valid, strings.Repeat("a", 64), "short", 1),
		strings.Replace(valid, `"version":"v1",`, ``, 1),
		strings.Replace(valid, `"judge":"operator"`, `"judge":"critic:other"`, 1),
		strings.Replace(valid, `"source":"hub"`, `"source":"critic-file"`, 1),
		`{"deliverable_id":"other","version":"v1","sha256":"` + strings.Repeat("a", 64) +
			`","review_binding":"` + strings.Repeat("b", 64) + `","source":"hub","judge":"operator","decision":"rate_only"}`,
	}
	for _, body := range cases {
		recorder := httptest.NewRecorder()
		mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/verdict", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, recorder.Code, body)
	}
}

func TestFlagKeepsOwnerAndReviewerScoped(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`[]`), nil
	}}
	body := `{"owner":"other-owner","by":"critic:other","aspect":"prose","targets":["outreach-aq-002"]}`
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/flag", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, []string{"--owner", "/owner", "flag", "--from", "outreach-aq-001", "--aspect", "prose",
		"--to", "outreach-aq-002"}, gotArgs)
}

func TestVerdictForwardsTheBodyToTheSharedWriter(t *testing.T) {
	var gotInput string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
		data, _ := io.ReadAll(input)
		gotInput = string(data)
		require.Equal(t, []string{"--owner", "/owner", "verdict", "--record", "-"}, args)
		return []byte(`{"deliverable_id":"outreach-aq-001","version":"v1","decision":"rate_only"}`), nil
	}}
	body := `{"deliverable_id":"outreach-aq-001","version":"v1","sha256":"` + strings.Repeat("a", 64) + `","review_binding":"` + strings.Repeat("b", 64) + `","source":"hub","judge":"operator","decision":"rate_only"}`
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/verdict", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, body, gotInput)
}

func TestVerdictMustNameTheDeliverableInThePath(t *testing.T) {
	support := &Support{Owner: "/owner", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
		t.Fatal("worker must not run for a mismatched id")
		return nil, nil
	}}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/verdict", bytes.NewBufferString(`{"deliverable_id":"other"}`))
	mount(t, support).ServeHTTP(recorder, request)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestOwnerFromDataDir(t *testing.T) {
	require.Equal(t, "/home/u/.vrooli/data/vrooli/prose-studio/outreach", OwnerFromDataDir("/home/u/.vrooli/data/vrooli/prose-studio"))
}

func TestOwnersStreamsTheRegistry(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`[{"id":"prose-studio","kind":"scenario"}]`), nil
	}}
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/owners", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `[{"id":"prose-studio","kind":"scenario"}]`, recorder.Body.String())
	require.Equal(t, []string{"--owner", "/owner", "owners", "--json"}, gotArgs)
}

func TestFlagForwardsRelatedDrafts(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`[]`), nil
	}}
	body := `{"aspect":"prose","targets":["outreach-aq-002","outreach-aq-006"],"severity":"high","note":"shared opener"}`
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/flag", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, []string{"--owner", "/owner", "flag", "--from", "outreach-aq-001", "--aspect", "prose",
		"--to", "outreach-aq-002", "--to", "outreach-aq-006", "--severity", "high", "--note", "shared opener"}, gotArgs)
}

func TestFlagSkipsTheSourceAndDuplicates(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`[]`), nil
	}}
	body := `{"aspect":"prose","targets":["outreach-aq-001","outreach-aq-002","outreach-aq-002"]}`
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/flag", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, []string{"--owner", "/owner", "flag", "--from", "outreach-aq-001", "--aspect", "prose",
		"--to", "outreach-aq-002"}, gotArgs)
}

func TestFlagRejectsNoTargetsAndBadAspect(t *testing.T) {
	support := &Support{Owner: "/owner", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
		t.Fatal("worker must not run for an invalid flag")
		return nil, nil
	}}
	for _, body := range []string{`{"aspect":"prose","targets":[]}`, `{"aspect":"Prose","targets":["outreach-aq-002"]}`} {
		recorder := httptest.NewRecorder()
		mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/review/items/outreach-aq-001/flag", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, recorder.Code)
	}
}

func TestShowStreamsOneItem(t *testing.T) {
	var gotArgs []string
	support := &Support{Owner: "/owner", Worker: func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`{"deliverable_id":"outreach-aq-001","copy":"Hi there."}`), nil
	}}
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/items/outreach-aq-001", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"deliverable_id":"outreach-aq-001","copy":"Hi there."}`, recorder.Body.String())
	require.Equal(t, []string{"--owner", "/owner", "show", "outreach-aq-001", "--json"}, gotArgs)
}

func TestAHelperFailureBecomesABadGatewayWithItsMessage(t *testing.T) {
	support := &Support{Owner: "/owner", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) {
		return []byte("review ledger error: owner not found"), errors.New("exit status 2")
	}}
	recorder := httptest.NewRecorder()
	mount(t, support).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/items", nil))
	require.Equal(t, http.StatusBadGateway, recorder.Code)
	require.Contains(t, recorder.Body.String(), "owner not found")
}

func TestModuleMountsNothingWithoutSupport(t *testing.T) {
	router := mux.NewRouter()
	Module(nil).Mount(router)
	Module(&Support{}).Mount(router)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/review/items", nil))
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestSettingsPersistAndRejectInvalid(t *testing.T) {
	support := &Support{Owner: "/owner", SettingsPath: t.TempDir() + "/settings.json", Worker: func(context.Context, io.Reader, ...string) ([]byte, error) { return []byte(`{"items":[]}`), nil }}
	call := func(method, body string, status int) string {
		rec := httptest.NewRecorder()
		mount(t, support).ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/review/settings", strings.NewReader(body)))
		require.Equal(t, status, rec.Code)
		return rec.Body.String()
	}
	require.Contains(t, call("GET", "", 200), `"minutesPerItem":8`)
	const valid = `{"enabled":true,"notifications":false,"sessions":2,"minutesPerItem":7,"maxMinutes":45}`
	call("PUT", valid, 200)
	call("PUT", strings.Replace(valid, "2", "4", 1), 400)
	call("PUT", "{}", 400)
	require.Contains(t, call("GET", "", 200), valid)
}
