package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"prose-studio/internal/prose"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	_ "modernc.org/sqlite"
)

func setup(t *testing.T) service {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema() + prose.Schema()); err != nil {
		t.Fatal(err)
	}
	return service{db: db}
}
func call(s service, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://localhost/api/v1/settings/"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5242"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "same-attempt")
	res := httptest.NewRecorder()
	s.handle(res, req)
	return res
}
func TestVersionedDefaults(t *testing.T) {
	s := setup(t)
	for _, test := range []struct {
		body string
		want int
	}{
		{`{"voice":"amy","revision":2}`, 409},
		{`{"voice":"amy","revision":0}`, 200},
		{`{"voice":"joe","revision":0}`, 409},
		{`{"revision":1,"trainingTarget":"paid"}`, 400},
		{`{"owner":"other"}`, 400},
		{`null`, 400},
		{`{}`, 400},
	} {
		if res := call(s, "PUT", "defaults", test.body); res.Code != test.want {
			t.Fatalf("%s: %d %s", test.body, res.Code, res.Body)
		}
	}
	if res := call(s, "GET", "defaults", ""); !strings.Contains(res.Body.String(), `"voice":"amy"`) {
		t.Fatal(res.Body)
	}
}
func TestRemoteAndForgedIdentity(t *testing.T) {
	s := setup(t)
	for _, header := range []string{"X-Forwarded-For", "X-Agent-Identity-Token", "Sec-Fetch-Site"} {
		req := httptest.NewRequest("GET", "http://localhost/api/v1/settings/backup", nil)
		req.RemoteAddr = "127.0.0.1:4444"
		req.Header.Set(header, "198.51.100.9")
		req.Header.Set("X-User", "owner")
		res := httptest.NewRecorder()
		s.handle(res, req)
		if res.Code != 403 {
			t.Errorf("%s allowed: %d", header, res.Code)
		}
	}
}
func TestMembershipAndUsageIdentity(t *testing.T) {
	s := setup(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer customer" {
			t.Error("missing session")
		}
		if r.URL.Path == "/api/v1/business-accounts" {
			fmt.Fprint(w, `{"accounts":[{"id":"mine"},{"id":"mismatch"}]}`)
			return
		}
		if r.URL.Query().Get("business_account_id") == "other" {
			t.Error("cross-account request")
		}
		fmt.Fprint(w, `{"business_account_id":"mine","remaining":{"ai_credits":48},"token":"private"}`)
	}))
	defer server.Close()
	s.accountSession = func(ctx context.Context) (*accountview.View, error) {
		return accountview.Read(ctx, server.URL, "customer")
	}
	for id, status := range map[string]int{"mine": 200, "other": 403, "mismatch": 502, "": 403} {
		res := call(s, "GET", "usage?business_account_id="+id, "")
		if res.Code != status || strings.Contains(res.Body.String(), "private") || strings.Contains(res.Body.String(), "48") != (status == 200) {
			t.Errorf("%s %d %s", id, res.Code, res.Body)
		}
	}
	if res := call(s, "GET", "accounts", ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"id":"mine"`) || !strings.Contains(res.Body.String(), `"id":"mismatch"`) || strings.Contains(res.Body.String(), "private") {
		t.Errorf("accounts: %d %s", res.Code, res.Body)
	}
}
func TestRestoreCopiesAndReplay(t *testing.T) {
	s := setup(t)
	_, err := s.db.Exec(`
 INSERT INTO desk_projects(owner,id,title,artwork,format,updated_at) VALUES('local','p','Title','book','book','now'),('foreign','other','hidden','','','now');
 INSERT INTO desk_pieces(owner,id,project_id,position,generation,head_id,title,format,text,words,run_id,version,updated_at,source,reviewed_id,reviewed_generation) VALUES('local','d','p',0,1,'v','A','book','日本語',1,'private-run',1,'now','source','v',1);
 INSERT INTO desk_versions(owner,id,piece_id,title,format,text,label,actor,created_at,parent_id,restore_id,run_id,version) VALUES('local','v','d','A','book','日本語','First','writer','now','','','private-run',1);
 INSERT INTO desk_notes(owner,id,piece_id,revision_id,text,quote,created_at) VALUES('local','n','d','v','note','日','now');
 INSERT INTO desk_requests(owner,id,piece_id,base_id,run_id,created_at,status,payload) VALUES('local','q','d','v','private-run','now','pending','{"message":"edit","token":"private-token"}');`)
	if err != nil {
		t.Fatal(err)
	}
	res := call(s, "GET", "backup", "")
	raw := res.Body.String()
	if res.Code != 200 || strings.Contains(raw, "private") || strings.Contains(raw, "hidden") {
		t.Fatal(raw)
	}
	bad := strings.Replace(raw, `"revision_id":"v"`, `"revision_id":"missing"`, 1)
	if res := call(s, "POST", "restore", bad); res.Code != 400 {
		t.Fatal(res.Code, res.Body)
	}
	for range 2 {
		if res := call(s, "POST", "restore", raw); res.Code != 200 {
			t.Fatal(res.Code, res.Body)
		}
	}
	if res := call(s, "POST", "restore", bad); res.Code != 409 {
		t.Fatal(res.Code, res.Body)
	}
	var n int
	err = s.db.QueryRow(`SELECT COUNT(*) FROM desk_pieces d JOIN desk_notes n ON n.piece_id=d.id JOIN desk_versions v ON v.id=d.head_id JOIN desk_requests q ON q.piece_id=d.id WHERE n.revision_id=d.head_id AND v.piece_id=d.id AND d.text='日本語' AND d.source='source' AND d.reviewed_id=d.head_id AND d.run_id='' AND q.status='saved' AND d.project_id!='p'`).Scan(&n)
	if err != nil || n != 1 {
		t.Fatal(err, n)
	}
	if err = s.db.QueryRow("SELECT COUNT(*) FROM desk_projects WHERE owner='local'").Scan(&n); err != nil || n != 2 {
		t.Fatal(err, n)
	}
}
func TestComputeRelay(t *testing.T) {
	s := setup(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer server.Close()
	var called string
	relay := s.relay(func(ctx context.Context, target string) (string, error) { called = target; return server.URL, nil })
	for _, route := range relay.Routes {
		if strings.Contains(route.Procedure, "ApplyChange") || strings.Contains(route.Procedure, "PlanTask") {
			t.Fatal("paid dispatch exposed")
		}
		called = ""
		req := httptest.NewRequest("POST", "http://localhost"+route.Procedure, strings.NewReader("{}"))
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		relay.ServeHTTP(res, req)
		if route.Look && (res.Code != 200 || called != route.Target || route.Capability != route.Target+":read") {
			t.Fatal(route, res.Code, called)
		}
		if !route.Look && (res.Code == 200 || called != "" || route.Capability != "vrooli-bridge:write") {
			t.Fatal(route, res.Code, called)
		}
	}
}

func TestDoorMountRejectsAgentBeforeSignIn(t *testing.T) {
	router := mux.NewRouter()
	Module(nil).Mount(router)
	req := httptest.NewRequest("POST", "http://localhost/api/v1/auth/session", nil)
	req.Header.Set("X-Agent-Identity-Token", "untrusted")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 403 {
		t.Fatal(res.Code, res.Body)
	}
}

func TestUnfinishedDraftRestoresWithoutOverwritingCurrentWork(t *testing.T) {
	s := setup(t)
	if _, err := s.db.Exec(`INSERT INTO desk_intake VALUES('local',1,'{"text":"A partial draft","source":"My notes","runId":"private-run"}')`); err != nil {
		t.Fatal(err)
	}
	raw := call(s, "GET", "backup", "").Body.String()
	if strings.Contains(raw, "private-run") {
		t.Fatal(raw)
	}
	if _, err := s.db.Exec(`UPDATE desk_intake SET draft='{"text":"Current draft"}'`); err != nil {
		t.Fatal(err)
	}
	if res := call(s, "POST", "restore", raw); res.Code != 200 {
		t.Fatal(res.Body)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM desk_pieces p JOIN desk_projects d ON d.id=p.project_id WHERE d.unfiled=1 AND p.text='A partial draft' AND p.source='My notes' AND (SELECT json_extract(draft,'$.text') FROM desk_intake WHERE owner='local')='Current draft'`).Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
}

func TestRestoreCannotGrantTrainingPermission(t *testing.T) {
	s := setup(t)
	raw := call(s, "GET", "backup", "").Body.String()
	copy := strings.Replace(raw, `"corpora":[]`, `"corpora":[{"corpus":{"name":"Practice"},"samples":[{"text":"My own words.","authorId":"a","use":"train","rights":"own","evidence":"unverified","localInference":true}]}]`, 1)
	if res := call(s, "POST", "restore", copy); res.Code != 200 {
		t.Fatal(res.Code, res.Body)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM training_samples s JOIN training_corpora c ON s.corpus=c.id WHERE c.payload->>'$.archived'=1 AND s.payload->>'$.use'='exclude' AND s.payload->>'$.rights'='unknown' AND s.payload->>'$.localInference'=0`).Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	if res := call(s, "GET", "backup", ""); !strings.Contains(res.Body.String(), "My own words.") || strings.Contains(res.Body.String(), "unverified") {
		t.Fatal(res.Body)
	}
}

func TestNoRentalTaskOrTransferAuthority(t *testing.T) {
	router := mux.NewRouter()
	Module(nil).Mount(router)
	for _, path := range []string{
		rentalconnect.RentalServiceApplyChangeProcedure,
		"/vrooli.system_monitor.v1.tasks.TaskService/PlanTask",
		"/v1/blobs/example",
	} {
		for range 2 {
			req := httptest.NewRequest(http.MethodPost, "http://localhost"+path, strings.NewReader(`{"digest":"invented","idempotencyKey":"same-request"}`))
			req.RemoteAddr = "127.0.0.1:4444"
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != http.StatusNotFound {
				t.Fatalf("%s exposed through settings (%d)", path, res.Code)
			}
		}
	}
}

func TestPreviewRollsBackAndBindsConfirmedContents(t *testing.T) {
	s := setup(t)
	_, err := s.db.Exec("INSERT INTO desk_projects(owner,id,title,artwork,format,updated_at) VALUES('local','p','Original','book','book','now')")
	if err != nil {
		t.Fatal(err)
	}
	raw := call(s, "GET", "backup", "").Body.String()
	var report struct {
		Digest  string
		Summary map[string]int
	}
	preview := call(s, "POST", "restore-preview", raw)
	if preview.Code != 200 || json.Unmarshal(preview.Body.Bytes(), &report) != nil || len(report.Digest) != 64 || report.Summary["projects"] != 1 {
		t.Fatal(preview.Body)
	}
	invalid := strings.Replace(raw, `"id":"p"`, `"id":""`, 1)
	if got := call(s, "POST", "restore-preview", invalid); got.Code != 400 {
		t.Fatal(got.Body)
	}
	confirm := func(file string) int {
		req := httptest.NewRequest("POST", "http://localhost/api/v1/settings/restore", strings.NewReader(file))
		req.RemoteAddr = "127.0.0.1:5242"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "confirmed")
		req.Header.Set("If-Match", strconv.Quote(report.Digest))
		w := httptest.NewRecorder()
		s.handle(w, req)
		return w.Code
	}
	if got := confirm(strings.Replace(raw, "Original", "Changed", 1)); got != 412 {
		t.Fatal(got)
	}
	var projects, receipts int
	if err := s.db.QueryRow("SELECT (SELECT count(*) FROM desk_projects),(SELECT count(*) FROM studio_restores)").Scan(&projects, &receipts); err != nil || projects != 1 || receipts != 0 {
		t.Fatal(projects, receipts, err)
	}
	if got := confirm(raw); got != 200 {
		t.Fatal(got)
	}
}
