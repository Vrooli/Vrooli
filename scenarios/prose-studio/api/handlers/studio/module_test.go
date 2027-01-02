package studio

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
	prosehandler "prose-studio/handlers/prose"
	"prose-studio/internal/prose"
)

func TestMountedWorkspace(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, prose.EnsureSchema(db))
	router := mux.NewRouter()
	service := prose.New(db)
	prosehandler.Module(service).Mount(router)
	Module(prose.NewStudio(service)).Mount(router)
	call := func(method, path, payload string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://localhost/api/v1/"+path, strings.NewReader(payload))
		req.RemoteAddr = "127.0.0.1:54321"
		router.ServeHTTP(w, req)
		require.Equal(t, code, w.Code, w.Body.String())
		return w.Body.String()
	}
	require.JSONEq(t, `[]`, call("GET", "studio/voices", "", 200))
	require.Contains(t, call("POST", "prose/styles", `{"key":"client notes","exemplars":["Confidential style sample"],"version":1}`, 200), `"version":1`)
	require.JSONEq(t, `[{"key":"client notes","version":1}]`, call("GET", "studio/voices", "", 200))
	require.Contains(t, call("GET", "studio/voices?key=client%20notes", "", 200), "Confidential style sample")
	voiceRun := call("POST", "studio/write", `{"voice":"client notes","message":"Hello"}`, 202)
	require.Contains(t, voiceRun, `"localOnly":true`)
	require.Contains(t, voiceRun, `"voiceVersions":[{"key":"client notes","version":1}]`)
	require.NotContains(t, voiceRun, "Confidential style sample")
	require.NotContains(t, call("GET", "studio/runs", "", 200), "Confidential style sample")
	require.Contains(t, call("GET", "studio/situations", "", 200), "educational-video")
	call("PUT", "studio/situations", `{"id":"referral","title":"Referral","instructions":"Mention referral"}`, 200)
	var example prose.Run
	require.NoError(t, json.Unmarshal([]byte(call("POST", "studio/save", `{"showcase":true,"situation":"email","draft":"sample copy","context":"private context"}`, 200)), &example))
	call("PUT", "studio/showcase/rating", `{"run":"`+example.ID+`","version":1,"score":4,"note":"clear ask"}`, 200)
	catalog := call("GET", "studio/showcase", "", 200)
	require.Contains(t, catalog, "clear ask")
	require.NotContains(t, catalog, "sample copy")
	require.NotContains(t, catalog, "private context")
	require.NotContains(t, call("GET", "studio/runs", "", 200), example.ID)
	var saved prose.Run
	require.NoError(t, json.Unmarshal([]byte(call("POST", "studio/save", `{"situation":"referral","draft":"My referral"}`, 200)), &saved))
	require.Contains(t, call("GET", "studio/runs/"+saved.ID, "", 200), "My referral")
	_, err = db.Exec(`INSERT INTO studio_runs(id,created,status,payload) VALUES('sample','2026-01-01','done',?)`, `{"id":"sample","status":"done","request":{"context":"private notes"},"material":{"facts":[{"content":"job evidence"}]},"steps":[{"name":"draft"}],"drafts":["unused","**Read** [work](https://example.org/?key=secret)"]}`)
	require.NoError(t, err)
	require.JSONEq(t, `{"text":"Read work","generated":true}`, call("GET", "studio/runs/sample?view=sample&version=2", "", 200))
	require.JSONEq(t, `{"text":"My referral","generated":false}`, call("GET", "studio/runs/"+saved.ID+"?view=sample&version=1", "", 200))
	for _, suffix := range []string{"", "&version=0", "&version=3", "&version=abc"} {
		call("GET", "studio/runs/sample?view=sample"+suffix, "", 400)
	}
	receipt := call("GET", "studio/runs/"+saved.ID+"?view=receipt", "", 200)
	require.NotContains(t, receipt, "My referral")
	require.Contains(t, receipt, `"steps":[]`)
	call("POST", "studio/write", `{"message":"new article","model":"author.generator"}`, 400)
	call("GET", "studio/runs/missing", "", 404)
	call("GET", "studio/runs/"+saved.ID+"/handoff", "", 400)
	call("POST", "studio/runs/"+saved.ID+"/recover", `{}`, 400)
	_, err = db.Exec(`INSERT INTO studio_runs(id,created,status,payload) VALUES('lookup','2026-01-01','failed',?)`, `{"id":"lookup","status":"failed","error":"research: abstained","request":{"message":"Private request","context":"Private context","research":true,"researchQuery":"public topic"},"evidence":{"query":"Private fallback","recovery":[{"url":"https://example.org/?secret=yes","action":"user_review","skill":"browser-agent-access","receiptId":"receipt-1"}]}}`)
	require.NoError(t, err)
	summary := call("GET", "studio/runs?view=summary", "", 200)
	require.Contains(t, summary, `"summary":true`)
	require.Contains(t, summary, "Private request")
	for _, hidden := range []string{"Confidential style sample", "My referral", "Private context", "Private fallback", "secret=yes", "public topic", "receipt-1", "voiceVersions"} {
		require.NotContains(t, summary, hidden)
	}
	call("GET", "studio/runs?view=unknown", "", 400)
	handoff := call("GET", "studio/runs/lookup/handoff", "", 200)
	require.NotContains(t, handoff, "Private")
	require.NotContains(t, handoff, "secret")
	require.Contains(t, handoff, "receipt-1")
	require.Contains(t, handoff, "public topic")
	result := call("POST", "studio/runs/lookup/recover", `{"browserSources":[{"url":"https://example.org/","retrievedAt":"2026-01-01T00:00:00Z","excerpt":"Tuesday"}]}`, 202)
	require.NotContains(t, result, "Private")
	require.Contains(t, result, `"recoveredFrom":"lookup"`)
	call("POST", "studio/write", `{"message":"brief","unknown":true}`, 400)
	call("POST", "studio/write", `{"message":"brief","localOnly":true}`, 202)
	require.Contains(t, call("GET", "models/roles", "", 200), "write.default")
	require.Contains(t, call("POST", "formats/export", `{"text":"test","format":"docx"}`, 200), "word/document.xml")
	require.Contains(t, call("POST", "inspection/resume/match", `{"resume":"Go","job":"Go"}`, 200), `"missing":[]`)
}
