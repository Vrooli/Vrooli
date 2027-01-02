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

func TestDeskHTTP(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	require.NoError(t, prose.EnsureSchema(db))
	router := mux.NewRouter()
	Module(prose.NewStudio(prose.New(db))).Mount(router)
	call := func(method, path, body, tag, key string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/studio/"+path, strings.NewReader(body))
		req.Header.Set("If-Match", tag)
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		if status == 200 && !strings.Contains(path, "?") && !strings.HasSuffix(path, "versions") {
			require.NotEmpty(t, w.Header().Get("ETag"))
		}
		return w.Body.String()
	}
	require.JSONEq(t, `{"generation":0,"draft":null}`, call("GET", "intake", "", "", "", 200))
	call("PUT", "intake", `{"draft":{"text":"private"}}`, `"0"`, "", 200)
	call("PUT", "intake", `{"draft":null}`, `"0"`, "", 412)
	body := `{"title":"Shared title","pieces":[{"title":"One","text":"First"},{"title":"Two","text":"Deep passage","format":"Email"}]}`
	data := call("POST", "projects", body, "", "start", 200)
	require.JSONEq(t, data, call("POST", "projects", body, "", "start", 200))
	call("POST", "projects", `{"title":"Different"}`, "", "start", 409)
	var project prose.DeskProject
	require.NoError(t, json.Unmarshal([]byte(data), &project))
	require.Len(t, project.Pieces, 2)
	require.NotContains(t, data, "Deep passage")
	id := project.Pieces[1].ID
	path := "pieces/" + id
	call("PUT", path+"/working", `{"text":"Rejected"}`, "", "", 428)
	var p prose.DeskPiece
	require.NoError(t, json.Unmarshal([]byte(call("POST", path+"/notes", `{"text":"Please expand","quote":"Deep"}`, `"1"`, "", 200)), &p))
	require.True(t, p.Notes[0].Anchored)
	require.Contains(t, call("GET", "projects?format=Email&status=open&q=expand", "", "", "", 200), `"matchedPieceId":"`+id+`"`)
	require.Contains(t, call("GET", "search?q=expand", "", "", "", 200), `"kind":"note"`)
	call("PATCH", path+"/notes/"+p.Notes[0].ID, `{"resolved":true,"reason":"Kept for clarity"}`, `"2"`, "", 200)
	call("PUT", path+"/working", `{"text":"Changed passage","reviewed":true}`, `"3"`, "", 200)
	require.Contains(t, call("PUT", path+"/working", `{"text":"stale"}`, `"3"`, "", 412), "Changed passage")
	require.Contains(t, call("PUT", path+"/working", `{"text":"Keep me too"}`, `"4"`, "", 200), `"status":"changed"`)
	require.Contains(t, call("POST", path+"/restore", `{"revisionId":"`+p.HeadID+`"}`, `"5"`, "", 200), "Deep passage")
	history := call("GET", path+"/versions", "", "", "", 200)
	for _, want := range []string{"Changed passage", "Keep me too", "Deep passage", "Restored version"} {
		require.Contains(t, history, want)
	}
	call("PATCH", "projects/"+project.ID, `{"order":["`+id+`","`+id+`"]}`, `"1"`, "", 400)
	call("PATCH", "projects/"+project.ID, `{"archived":true}`, `"1"`, "", 200)
	require.Contains(t, call("GET", "projects?scope=all", "", "", "", 200), `"total":0`)
	require.Contains(t, call("GET", "projects?scope=archived", "", "", "", 200), `"total":1`)
}
