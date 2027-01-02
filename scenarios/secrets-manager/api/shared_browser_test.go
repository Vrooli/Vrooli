package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/protectedbrowser"
)

type sharedFixture struct{ recordingBrowserExecutor }

func (e *sharedFixture) Prepare(_ context.Context, _ browserSession, in browserUseInput) (string, error) {
	if in.TargetURL != "https://login.example.test/login" {
		return "", errAccessDenied
	}
	return "trusted-document", nil
}

func TestSharedBrowser(t *testing.T) {
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"})
	t.Setenv("SECRETS_MANAGER_WORKSPACE_ID", "local")
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	t.Run("memory", func(t *testing.T) { exercisePublicBrowser(t, newPasswordManager(nil), false) })
	t.Run("private", func(t *testing.T) {
		p := newPasswordManager(openDesktopTestDatabase(t))
		if _, err := p.ensureVault(t.Context(), "local", "personal"); err != nil {
			t.Fatal(err)
		}
		if err := p.lock(t.Context(), "local", "personal", false); err != nil {
			t.Fatal(err)
		}
		exercisePublicBrowser(t, p, true)
	})
}
func exercisePublicBrowser(t *testing.T, p *PasswordManager, private bool) {
	ex := &sharedFixture{}
	ex.submission = protectedbrowser.SubmissionDispatched
	p.SetTrustedBrowserExecutor(ex)
	router := mux.NewRouter()
	(&passwordManagerHandlers{manager: p}).RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	var api http.Handler = ownerAuthBoundary(router, nil, nil, p)
	if private {
		api = privateAPI(p.db, p, router)
	}
	post := func(in sharedBrowserInput, status int) string {
		body, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "/api/v1/shared/browser", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("status %d %s", w.Code, w.Body)
		}
		var result map[string]string
		json.Unmarshal(w.Body.Bytes(), &result)
		return result["session"]
	}
	login := func(who string) string {
		return newLogin(t, p, "test", createItemInput{Who: who, Username: "private-account", URI: "https://login.example.test/login", Fields: map[string]string{"password": "private-password"}}).ID
	}
	in := sharedBrowserInput{Action: "fill", Origin: "https://login.example.test", ItemID: login(itemWhoSomeAgents)}
	post(in, 403)
	in.ItemID = login(itemWhoEveryAgent)
	bad := in
	bad.Origin = "https://other.example.test"
	post(bad, 403)
	id := post(in, 200)
	if id == "" || ex.filled["password"] != "private-password" {
		t.Fatal("protected fill missing")
	}
	post(in, 403)
	post(sharedBrowserInput{Session: strings.Split(id, ".")[0], Action: "submit"}, 403)
	post(sharedBrowserInput{Session: id, Action: "clear"}, 200)
	post(sharedBrowserInput{Session: id, Action: "submit"}, 403)
	id = post(in, 200)
	post(sharedBrowserInput{Session: id, Action: "submit"}, 200)
	post(sharedBrowserInput{Session: id, Action: "submit"}, 403)
	id = post(in, 200)
	if err := p.setTrashed(t.Context(), "local", "personal", in.ItemID, true); err != nil {
		t.Fatal(err)
	}
	post(sharedBrowserInput{Session: id, Action: "submit"}, 403)
}

func testPublicBrowserDriver(t *testing.T) {
	submitted := make(chan bool, 1)
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			submitted <- r.PostFormValue("username") == "sample" && r.PostFormValue("password") == "invented"
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form method="post" action="/session"><input name="username" autocomplete="username"><input name="password" type="password"><button type="submit">Continue</button></form>`))
	}))
	defer page.Close()
	p := newPasswordManager(nil)
	p.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	item := newLogin(t, p, "Shared fixture", createItemInput{Who: itemWhoEveryAgent, Username: "sample", URI: page.URL + "/login", Fields: map[string]string{"password": "invented"}})
	filled, err := p.sharedBrowser(t.Context(), sharedBrowserInput{Action: "fill", Origin: page.URL, ItemID: item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(submitted) > 0 {
		t.Fatal("fill submitted the form")
	}
	if _, err = p.sharedBrowser(t.Context(), sharedBrowserInput{Action: "submit", Session: filled["session"]}); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-submitted:
		if !ok {
			t.Fatal("incorrect fixture fields")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("missing form submission")
	}
}
