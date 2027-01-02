package jobs

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

func fittedDetectorStub(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prosedetect")
	script := "#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"ai_likelihood\":0.12,\"band\":\"human\",\"confident\":true,\"reliability\":\"fitted\",\"calibration_id\":\"test-fitted\"}'\n"
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return path
}

func TestPacketAcceptanceEndpointPairsSavedMaterials(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", fittedDetectorStub(t))
	db, err := sql.Open("sqlite", "file:jobs-handler-packet-test?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	ctx := t.Context()
	service := internal.New(db, nil)
	opening, err := service.CreateOpening(ctx, internal.Opening{Company: "Acme", Title: "Platform Engineer", Description: "Build services with Go and PostgreSQL."})
	require.NoError(t, err)
	fact, err := service.CreateFact(ctx, internal.Fact{Label: "Migration", Content: "Migrated the billing service to managed Postgres with zero downtime.", Source: "engineering design doc"})
	require.NoError(t, err)
	resume, err := service.CreateResume(ctx, internal.Resume{
		OpeningID: opening.ID, Title: "Acme resume", FactIDs: []string{fact.ID},
		Content: "Jordan Fox\njordan.fox@example.com\n\nExperience\nSenior Engineer, Acme\nJanuary 2020 - December 2024\n- Migrated the billing service to managed Postgres with zero downtime.\n\nSkills\nGo, PostgreSQL",
	})
	require.NoError(t, err)
	letter, err := service.CreateLetter(ctx, internal.CoverLetter{
		OpeningID: opening.ID, Title: "Acme letter", FactIDs: []string{fact.ID},
		Content: "Dear Acme team,\n\nI am applying for the Platform Engineer role. I have worked with Go services and PostgreSQL for four years, mostly on billing and reconciliation tools. Migrated the billing service to managed Postgres with zero downtime, and I enjoy making releases predictable for the team that operates them. I would welcome a conversation about your platform work and how I could contribute to reliable services and clear incident reviews for your customers.\n\nRegards,\nJordan Fox",
	})
	require.NoError(t, err)
	h := New(service)
	body, err := json.Marshal(internal.PacketRequest{
		OpeningID: opening.ID, ResumeID: resume.ID, CoverLetterID: letter.ID,
		PostedAt: "2026-12-28T09:00:00Z", Now: "2026-12-29T12:00:00Z",
	})
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/packet/acceptance", strings.NewReader(string(body))))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var report internal.PacketReport
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &report))
	require.Equal(t, "pass", report.Verdict, "resume: %#v\nletter: %#v", report.Resume.Checks, report.CoverLetter.Checks)
	require.Equal(t, "pass", report.Resume.Verdict)
	require.Equal(t, "pass", report.CoverLetter.Verdict)
	require.NotEmpty(t, report.Resume.ClaimSources)
	require.Equal(t, []string{"engineering design doc"}, report.Resume.ClaimSources[0].Sources)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/jobs/packet/acceptance", strings.NewReader(`{"resumeId":"`+resume.ID+`"}`)))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
