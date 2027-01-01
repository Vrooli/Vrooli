package channelmanager

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/vrooli/api-core/database"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"channel-manager/integrations/assetstudio"
	core "channel-manager/internal/channelmanager"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
)

const initialWorkspace = `{"s":{"name":"Launch","goal":"Sale","url":"https://shop.example/launch","accounts":[{"p":"LinkedIn","h":"Product","proof":"owner review","mode":"Ready"}],"posts":[%s],"msgs":[%s],"logs":[],"checks":[],"paused":false},"prefs":{"zone":"UTC","gap":30,"theme":"Dark"}}`
const approved = `{"id":1,"a":0,"rev":1,"art":4,"name":"Opening","copy":"Open today","d":"2028-01-01","t":"10:20","st":"Scheduled"}`
const published = `{"id":1,"a":0,"rev":1,"art":4,"name":"Opening","copy":"Open today","d":"2028-01-01","t":"10:20","st":"Published","receipt":"https://linkedin.com/posts/launch-1"}`

func workspaceAPI(t *testing.T, path string, assets assetstudio.Resolver) (http.Handler, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(core.Schema())
	require.NoError(t, err)
	router := mux.NewRouter()
	clock := scheduletest.New(time.Date(2028, 1, 1, 9, 0, 0, 0, time.UTC))
	moduleWithClock(nil, core.NewStore(db), nil, nil, assets, clock).Mount(router)
	return router, db
}
func saveBody(rev int, post, msg string) string {
	return fmt.Sprintf(`{"revision":%d,"state":%s}`, rev, fmt.Sprintf(initialWorkspace, post, msg))
}
func callWorkspace(t *testing.T, h http.Handler, body string, status int) string {
	t.Helper()
	method := "PUT"
	if body == "" {
		method = "GET"
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/workspace", strings.NewReader(body)))
	require.Equal(t, status, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	return w.Body.String()
}

func seedLegacyWorkspace(t *testing.T, db *sql.DB, post string) {
	t.Helper()
	_, err := core.NewStore(db).SaveWorkspace(t.Context(), core.Workspace{State: []byte(fmt.Sprintf(initialWorkspace, post, ""))})
	require.NoError(t, err)
}

func TestWorkspaceReopenAndStaleEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.db")
	h, db := workspaceAPI(t, path, nil)
	require.JSONEq(t, `{"revision":0,"state":null}`, callWorkspace(t, h, "", 200))
	seedLegacyWorkspace(t, db, approved)
	callWorkspace(t, h, saveBody(0, "", ""), 409)
	require.NoError(t, db.Close())
	h, _ = workspaceAPI(t, path, nil)
	require.JSONEq(t, saveBody(1, approved, ""), callWorkspace(t, h, "", 200))
}

func TestWorkspaceConcurrentWriters(t *testing.T) {
	h, _ := workspaceAPI(t, ":memory:", nil)
	for rev := 0; rev < 2; rev++ {
		var wg sync.WaitGroup
		statuses := make(chan int, 12)
		for i := range cap(statuses) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := httptest.NewRecorder()
				b := strings.Replace(saveBody(rev, "", ""), "Launch", fmt.Sprintf("Campaign %d", i), 1)
				h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/v1/workspace", strings.NewReader(b)))
				statuses <- w.Code
			}()
		}
		wg.Wait()
		close(statuses)
		wins := 0
		for code := range statuses {
			if code == 200 {
				wins++
			} else {
				require.Equal(t, 409, code)
			}
		}
		require.Equal(t, 1, wins)
	}
}

func TestWorkspaceCannotGrantOrRetryPublication(t *testing.T) {
	h, db := workspaceAPI(t, ":memory:", nil)
	uncertain := strings.Replace(approved, "Scheduled", "Uncertain", 1)
	draft := strings.Replace(approved, "Scheduled", "Draft", 1)
	for _, post := range []string{published, approved, uncertain, strings.Replace(draft, `"id":1`, `"id":1,"releaseId":"invented"`, 1)} {
		callWorkspace(t, h, saveBody(0, post, ""), 422)
	}
	seedLegacyWorkspace(t, db, uncertain)
	for _, post := range []string{approved, draft, "", strings.Replace(published, "Open today", "tampered", 1), strings.Replace(published, "linkedin.com", "linkedin.com.fake.example", 1), strings.Replace(published, "https://linkedin.com/posts/launch-1", "fake123", 1)} {
		callWorkspace(t, h, saveBody(1, post, ""), 422)
	}
	reported := strings.Replace(published, "10:20", "08:50", 1)
	callWorkspace(t, h, saveBody(1, reported, ""), 200)
	callWorkspace(t, h, saveBody(2, "", ""), 422)
	callWorkspace(t, h, saveBody(2, strings.Replace(reported, "Open today", "edited", 1), ""), 422)
}

func TestWorkspaceInvalidData(t *testing.T) {
	h, _ := workspaceAPI(t, ":memory:", nil)
	for _, bad := range []string{`{}`, `{"revision":0,"state":[]}`, saveBody(0, "", "") + "{}", `{"state":{},"revision":-1}`} {
		callWorkspace(t, h, bad, 400)
	}
	callWorkspace(t, h, `{"revision":0,"state":"`+strings.Repeat("x", maxWorkspaceBytes)+`"}`, 413)
	for _, pair := range [][2]string{{"UTC", "invalid/Zone"}, {"owner review", ""}, {"2028", "2027"}, {"10:20", "12:60"}, {`"a":0`, `"a":3`}, {"Scheduled", "Other"}, {"https://shop", "javascript://shop"}} {
		callWorkspace(t, h, strings.Replace(saveBody(0, approved, ""), pair[0], pair[1], 1), 422)
	}
	other := strings.Replace(approved, `"id":1`, `"id":2`, 1)
	callWorkspace(t, h, saveBody(0, approved+","+other, ""), 422)
	external := strings.Replace(published, `"id":1`, `"id":1,"external":true`, 1)
	callWorkspace(t, h, saveBody(0, external, ""), 200)
}

func TestWorkspaceClaimsCannotBypassMediaReview(t *testing.T) {
	resolver := &assetResolverStub{reference: assetstudio.Reference{ID: "asset-2", AI: true}}
	h, _ := workspaceAPI(t, ":memory:", resolver)
	post := strings.Replace(approved, `"art":4`, `"art":1,"released":"asset-2","alt":"Logo"`, 1)
	callWorkspace(t, h, saveBody(0, post, ""), 422)
	post = strings.Replace(post, "Open today", "AI-generated illustration", 1)
	callWorkspace(t, h, saveBody(0, post, ""), 422)
	callWorkspace(t, h, saveBody(0, strings.Replace(post, "Scheduled", "Review", 1), ""), 200)
	require.Empty(t, resolver.calls, "draft saves must not impersonate approval")
}

func TestReceiptIdentity(t *testing.T) {
	account := workspaceAccount{P: "YouTube"}
	key := receiptKey("https://youtu.be/b19", account, true)
	require.NotEmpty(t, key)
	require.Equal(t, key, receiptKey("https://www.youtube.com/watch?v=b19&utm=1", account, true))
	require.Equal(t, key, receiptKey("https://youtube.com/shorts/b19", account, true))
	require.Empty(t, receiptKey("https://x.com/other/status/99", workspaceAccount{P: "X", H: "@product"}, true))
	require.NotEmpty(t, receiptKey("https://x.com/Product/status/99", workspaceAccount{P: "X", H: "@product"}, true))
}

func TestManualReceiptUsesActualPublicationTime(t *testing.T) {
	h, db := workspaceAPI(t, ":memory:", nil)
	seedLegacyWorkspace(t, db, strings.Replace(approved, "Scheduled", "Uncertain", 1))
	callWorkspace(t, h, saveBody(1, strings.Replace(published, "10:20", "11:15", 1), ""), 422)
	callWorkspace(t, h, saveBody(1, strings.Replace(published, "10:20", "08:55", 1), ""), 200)
}

func TestRoutedOperatorLedgerNeverLeaksIntoLiveCache(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "primary.db")})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.InstallTestPool(ctx, filepath.Join(t.TempDir(), "lease.db"), "operator-case", time.Minute))
	routed := database.WithTestMode(ctx)
	for _, c := range []context.Context{ctx, routed} {
		_, err := db.ExecContext(c, core.Schema())
		require.NoError(t, err)
	}
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 2, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	require.NoError(t, err)
	router := mux.NewRouter()
	moduleWithDependencies(service, core.NewStore(db), nil, nil).Mount(router)
	call := func(c context.Context, method, path, body string, status int) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(c, method, "/api/v1/channel-manager/"+path, strings.NewReader(body))
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	call(routed, "POST", "identities", `{"id":"leased","purpose":"brand","platform_id":"x","environment_ref":"fixture"}`, 201)
	require.Contains(t, call(routed, "GET", "overview", "", 200), "leased")
	require.NotContains(t, call(ctx, "GET", "overview", "", 200), "leased")
	call(ctx, "POST", "identities", `{"id":"actual","purpose":"brand","platform_id":"x","environment_ref":"owner"}`, 201)
	require.NotContains(t, call(routed, "GET", "overview", "", 200), "actual")
	_, err = db.ExecContext(routed, "DELETE FROM channel_manager_state")
	require.NoError(t, err)
	require.NotContains(t, call(routed, "GET", "overview", "", 200), "leased")
	require.Contains(t, call(ctx, "GET", "overview", "", 200), "actual")
}

func TestProfileZoneKeepsScheduledInstant(t *testing.T) {
	h, db := workspaceAPI(t, ":memory:", nil)
	seedLegacyWorkspace(t, db, approved)
	next := strings.Replace(saveBody(1, approved, ""), "UTC", "America/New_York", 1)
	callWorkspace(t, h, next, 422)
	callWorkspace(t, h, strings.Replace(next, "10:20", "05:20", 1), 200)
}
