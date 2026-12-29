package studio

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

func TestEditorialHTTPConflictAndRetry(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, prose.EnsureSchema(db))
	router := mux.NewRouter()
	Module(prose.NewStudio(prose.New(db))).Mount(router)
	post := func(path, body, key, tag string, status int) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/studio/"+path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("If-Match", tag)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	var project prose.DeskProject
	require.NoError(t, json.Unmarshal([]byte(post("projects", `{"title":"Test","pieces":[{"title":"One","text":"First"}]}`, "create", "", 200)), &project))
	p := "pieces/" + project.Pieces[0].ID
	body := `{"message":"Private","candidate":"Second"}`
	post(p+"/requests", body, "edit", "", 428)
	var q prose.EditorialRequest
	require.NoError(t, json.Unmarshal([]byte(post(p+"/requests", body, "edit", `"1"`, 200)), &q))
	post(p+"/requests", `{"message":"Different"}`, "edit", `"1"`, 409)
	var c prose.Comparison
	require.NoError(t, json.Unmarshal([]byte(post(p+"/compare", `{"requestId":"`+q.ID+`"}`, "", `"1"`, 200)), &c))
	apply := `{"action":"apply","token":"` + c.Token + `"}`
	decisions := "requests/" + q.ID + "/decisions"
	ack := post(decisions, apply, "accept", `"1"`, 200)
	require.JSONEq(t, ack, post(decisions, apply, "accept", `"1"`, 200))
	conflict := post(decisions, apply, "race", `"1"`, 412)
	require.Contains(t, conflict, p+"/versions")
	require.Contains(t, conflict, `"text":"Second"`)
	require.NotContains(t, post(p+"/handback", "{}", "export", `"2"`, 200), "Private")
}

func TestEditorialInstructionalRouteThroughPublicHandler(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, prose.EnsureSchema(db))
	router := mux.NewRouter()
	Module(prose.NewStudio(prose.New(db))).Mount(router)
	post := func(path, body, key, tag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/studio/"+path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("If-Match", tag)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	var project prose.DeskProject
	created := post("projects", `{"title":"Guide","pieces":[{"title":"Steps","text":"Open Settings and select Export."}]}`, "create", "")
	require.Equal(t, 200, created.Code, created.Body.String())
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &project))
	p := "pieces/" + project.Pieces[0].ID

	accepted := post(p+"/requests", `{"message":"Rewrite for a new reader","route":"instructional","count":1}`, "rewrite", `"1"`)
	require.Equal(t, 200, accepted.Code, accepted.Body.String())
	var q prose.EditorialRequest
	require.NoError(t, json.Unmarshal(accepted.Body.Bytes(), &q))
	require.Equal(t, prose.RewriteRouteInstructional, q.Route)
	require.NotEmpty(t, q.RunID)
	require.Equal(t, "queued", q.Status)

	read := httptest.NewRecorder()
	router.ServeHTTP(read, httptest.NewRequest("GET", "/api/v1/studio/requests/"+q.ID, nil))
	require.Equal(t, 200, read.Code, read.Body.String())
	var stored prose.EditorialRequest
	require.NoError(t, json.Unmarshal(read.Body.Bytes(), &stored))
	require.Equal(t, prose.RewriteRouteInstructional, stored.Route)

	passage := post(p+"/requests", `{"message":"Rewrite","route":"instructional","passage":"Settings"}`, "passage", `"1"`)
	require.Equal(t, 400, passage.Code, passage.Body.String())
	require.Contains(t, passage.Body.String(), "whole piece")
	unknown := post(p+"/requests", `{"message":"Rewrite","route":"fiction"}`, "unknown", `"1"`)
	require.Equal(t, 400, unknown.Code, unknown.Body.String())
	require.Contains(t, unknown.Body.String(), "unknown rewrite route")
}
