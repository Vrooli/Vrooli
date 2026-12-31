package workspace

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func conditional(m *http.ServeMux, method, path, body, header, value string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/workspace"+path, strings.NewReader(body))
	if header != "" {
		r.Header.Set(header, value)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w
}

func TestConditionalSaves(t *testing.T) {
	_, mux := fixture(t)
	const path = "/brands/sample"
	const draft = `{"id":"sample","name":"Original","ver":0}`
	const changed = `{"id":"sample","name":"Changed","ver":0}`
	create := conditional(mux, "PUT", path, draft, "If-None-Match", "*")
	require.Equal(t, 200, create.Code)
	first := create.Header().Get("ETag")
	require.Regexp(t, `^"[a-f0-9]{64}"$`, first)
	require.Equal(t, 412, conditional(mux, "PUT", path, changed, "If-None-Match", "*").Code)
	var workspace struct{ Revisions map[string]string }
	require.NoError(t, json.Unmarshal([]byte(request(t, mux, "GET", "", "", 200)), &workspace))
	require.Equal(t, first, strconv.Quote(workspace.Revisions["sample"]))
	require.Equal(t, first, conditional(mux, "GET", path, "", "", "").Header().Get("ETag"))
	update := conditional(mux, "PUT", path, changed, "If-Match", first)
	require.Equal(t, 200, update.Code)
	next := update.Header().Get("ETag")
	require.NotEqual(t, first, next)
	require.Equal(t, 412, conditional(mux, "PUT", path, draft, "If-Match", first).Code)
	require.Equal(t, 412, conditional(mux, "DELETE", path, "", "If-Match", first).Code)
	require.Contains(t, request(t, mux, "GET", path, "", 200), "Changed")
	archive := conditional(mux, "DELETE", path, "", "If-Match", next)
	require.Equal(t, 200, archive.Code)
	require.Equal(t, 412, conditional(mux, "PUT", path, draft, "If-Match", next).Code)
	require.Equal(t, 200, conditional(mux, "PUT", path, changed, "If-Match", archive.Header().Get("ETag")).Code)
	settingsTag := strconv.Quote(workspace.Revisions["$settings"])
	preferences := conditional(mux, "PUT", "/settings", `{"outside":["sample"]}`, "If-Match", settingsTag)
	require.Equal(t, 200, preferences.Code)
	require.Equal(t, 412, conditional(mux, "PUT", "/settings", "{}", "If-Match", settingsTag).Code)
	require.NoError(t, json.Unmarshal([]byte(request(t, mux, "GET", "", "", 200)), &workspace))
	require.Equal(t, preferences.Header().Get("ETag"), strconv.Quote(workspace.Revisions["$settings"]))
}

func TestConcurrentDraftEdits(t *testing.T) {
	_, mux := fixture(t)
	const path = "/brands/both"
	first := conditional(mux, "PUT", path, `{"id":"both","name":"Draft","ver":0}`, "If-None-Match", "*")
	require.Equal(t, 200, first.Code)
	tag := first.Header().Get("ETag")
	statuses := make(chan int, 2)
	for _, name := range []string{"Alice", "Bob"} {
		go func() {
			statuses <- conditional(mux, "PUT", path, `{"id":"both","name":"`+name+`","ver":0}`, "If-Match", tag).Code
		}()
	}
	require.ElementsMatch(t, []int{200, 412}, []int{<-statuses, <-statuses})
}
