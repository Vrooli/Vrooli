package jobs

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	internal "prose-studio/internal/jobs"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestRESTCreatesAndListsOpening(t *testing.T) {
	db, e := sql.Open("sqlite", "file:jobs-handler-test?mode=memory&cache=shared")
	require.NoError(t, e)
	defer db.Close()
	_, e = db.Exec(internal.Schema())
	require.NoError(t, e)
	h := New(internal.New(db, nil))
	create := httptest.NewRequest(http.MethodPost, "/api/v1/jobs/openings", strings.NewReader(`{"company":"Acme","title":"Editor"}`))
	created := httptest.NewRecorder()
	h.ServeHTTP(created, create)
	require.Equal(t, http.StatusCreated, created.Code)
	require.Contains(t, created.Body.String(), "\"opening\"")
	list := httptest.NewRequest(http.MethodGet, "/api/v1/jobs/openings", nil)
	listed := httptest.NewRecorder()
	h.ServeHTTP(listed, list)
	require.Equal(t, http.StatusOK, listed.Code)
	require.Contains(t, listed.Body.String(), "Acme")
}

func TestMalformedOpeningIsRejectedBeforeSave(t *testing.T) {
	h := New(&internal.Service{})
	for _, body := range []string{`{"company":"Acme"} {}`, `{"unknown":"field"}`, `{`} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/openings", strings.NewReader(body)))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
}

func TestAcceptanceEndpointReviewsInlineMaterial(t *testing.T) {
	db, e := sql.Open("sqlite", "file:jobs-acceptance-test?mode=memory&cache=shared")
	require.NoError(t, e)
	defer db.Close()
	_, e = db.Exec(internal.Schema())
	require.NoError(t, e)
	h := New(internal.New(db, nil))

	clean := `{"kind":"cover-letter","company":"Acme","facts":[{"id":"f1","content":"Led the migration of the billing service to a managed database"}],"content":"Dear Acme team,\n\nI am writing to apply for the Platform Engineer role. In my last position I led the migration of the billing service to a managed database, which cut paging incidents for the team and made weekly releases predictable. I enjoy working closely with product and support to turn vague problems into small, shippable improvements. Your engineering blog shows the same care for clear reasoning that I try to bring to design reviews and incident write-ups. I would welcome the chance to discuss how I could contribute to your platform work and to learn where the team wants to invest next.\n\nRegards,\nJordan Fox"}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/acceptance", strings.NewReader(clean)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"verdict":"pass"`)
	require.Contains(t, rec.Body.String(), `"id":"ats-parse"`)
	require.Contains(t, rec.Body.String(), `"id":"used-facts"`)

	placeholder := `{"kind":"cover-letter","company":"Acme","content":"Dear Acme team,\n\nI am excited. [insert result here]\n\nRegards,\nJordan"}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/acceptance", strings.NewReader(placeholder)))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"verdict":"fail"`)
	require.Contains(t, rec.Body.String(), `"status":"fail"`)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/acceptance", strings.NewReader(`{"kind":"blog"}`)))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
