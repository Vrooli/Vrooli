package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// A fresh local website per journey. Signup and login use separate Chromium
// sessions. The website sees form posts only, never the vault or its API.
type webAccountSite struct {
	mu                     sync.Mutex
	password               string
	registrations, signIns int
}

func (site *webAccountSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.URL.Path != "/signup" && r.URL.Path != "/login" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		fmt.Fprint(w, `<!doctype html><form method="post"><input name="username" id="username"><input type="password" name="password" id="password"><button type="submit" id="submit">Continue</button></form>`)
		return
	}
	site.mu.Lock()
	defer site.mu.Unlock()
	password := r.PostFormValue("password")
	if r.Method != http.MethodPost || password == "" || r.PostFormValue("username") != "robin@example.invalid" {
		w.WriteHeader(403)
		return
	}
	if r.URL.Path == "/signup" {
		if site.password != "" {
			w.WriteHeader(409)
			return
		}
		site.registrations++
		site.password = password
	} else {
		if site.password != password {
			w.WriteHeader(403)
			return
		}
		site.signIns++
	}
	fmt.Fprint(w, `<!doctype html><p id="confirmed">Accepted</p>`)
}

func registerAccountJourney(t *testing.T, p *PasswordManager, router *mux.Router, path string, ask func(createAccessRequestInput) accessRequest) {
	t.Helper()
	site := &webAccountSite{}
	server := httptest.NewTLSServer(site)
	t.Cleanup(server.Close)
	in := createAccessRequestInput{Kind: "new_account", Origin: server.URL, Username: "robin@example.invalid", Reason: "Prepare a server"}
	if path == "lack" {
		in.Kind = "missing_login"
		in.Reason = "Back up the release"
	}
	request := ask(in)
	if !protectedWebFixture() {
		return
	}
	p.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	router.HandleFunc("/api/v1/test-login", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
		defer cancel()
		job, err := p.getAccessRequest(ctx, "local", request.ID)
		if err != nil || job.Status != "approved" || job.Origin != server.URL || job.RequestedBy != request.RequestedBy || job.Operation != "inject" {
			http.Error(w, "login not approved", 409)
			return
		}
		if path == "lack" && job.DecisionReason != "new_account" {
			http.Error(w, "account creation not authorized", 403)
			return
		}
		if err := runWebForm(ctx, p, job, "/signup"); err != nil {
			http.Error(w, "signup: "+err.Error(), 502)
			return
		}
		if err := runWebForm(ctx, p, job, "/login"); err != nil {
			http.Error(w, "fresh sign-in: "+err.Error(), 502)
			return
		}
		site.mu.Lock()
		ok := site.registrations == 1 && site.signIns == 1
		site.mu.Unlock()
		if !ok {
			http.Error(w, "wrong number of accepted forms", 409)
			return
		}
		if _, err := p.finishJob(ctx, "local", job.RequestedBy, job.ID, "Confirmed a fresh sign-in"); err != nil {
			http.Error(w, "could not finish", 409)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodPost)
}

func runWebForm(ctx context.Context, p *PasswordManager, job accessRequest, path string) (result error) {
	s, err := p.createBrowserSession(ctx, "local", job.RequestedBy, browserUseInput{GrantID: job.GrantID, ItemID: job.ItemID, Origin: job.Origin, Account: job.Username, TargetURL: job.Origin + path, Allowed: []string{"login", "submit"}, Selectors: map[string]string{"username": "#username", "password": "#password"}, SubmitSelector: "#submit", SuccessSelector: "#confirmed"})
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer func() {
		_, closeErr := p.closeBrowserSession(context.WithoutCancel(ctx), "local", job.RequestedBy, s.ID, "fixture complete")
		result = errors.Join(result, closeErr)
	}()
	for _, action := range []string{"fill", "submit", "confirm"} {
		for {
			receipt, err := p.browserAction(ctx, "local", job.RequestedBy, s.ID, browserActionInput{Action: action})
			if err != nil {
				return fmt.Errorf("%s: %w", action, err)
			}
			if action != "confirm" || receipt.OperationClass == "protected_confirm_matched" {
				break
			}
			select {
			case <-ctx.Done():
				return errors.New("missing confirmation")
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	return nil
}

// In the protected suite the handoff is bound to a real filled document.
// The owner must prevent further fills until giving the same session back.
func registerWebHandoff(t *testing.T, p *PasswordManager, router *mux.Router, actor string, ask func(createAccessRequestInput) accessRequest) {
	t.Helper()
	request := createAccessRequestInput{Kind: "hands", Origin: "https://example.invalid", Reason: "Complete the human check"}
	if !protectedWebFixture() {
		ask(request)
		return
	}
	ctx := t.Context()
	site := httptest.NewTLSServer(&webAccountSite{password: "invented"})
	t.Cleanup(site.Close)
	p.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	item, err := p.createItem(ctx, "local", "personal", "local-owner", "", createItemInput{Name: "Workshop", Type: "login", Who: "some_agents", URI: site.URL, Username: "robin@example.invalid", Fields: map[string]string{"password": "invented"}})
	if err != nil {
		t.Fatal(err)
	}
	grant, err := p.createGrant(ctx, "local", "local-owner", createGrantInput{VaultID: item.VaultID, ItemID: item.ID, PrincipalType: "agent", PrincipalID: actor, SelectorMode: "current_snapshot", Members: []string{actor}, Operations: []string{"inject"}, Target: site.URL, ExpiresAt: time.Now().Add(3 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	session, err := p.createBrowserSession(ctx, "local", actor, browserUseInput{GrantID: grant.ID, ItemID: item.ID, Origin: site.URL, Account: item.Username, TargetURL: site.URL + "/login", Allowed: []string{"login"}, Selectors: map[string]string{"username": "#username", "password": "#password"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = p.closeBrowserSession(context.Background(), "local", actor, session.ID, "test complete")
	})
	fill := func(ctx context.Context) error {
		_, err := p.browserAction(ctx, "local", actor, session.ID, browserActionInput{Action: "fill"})
		return err
	}
	if err := fill(ctx); err != nil {
		t.Fatal(err)
	}
	request.SessionID = session.ID
	request.Origin = site.URL
	ask(request)
	router.HandleFunc("/api/v1/test-fill", func(w http.ResponseWriter, r *http.Request) {
		if err := fill(r.Context()); err != nil {
			if errors.Is(err, errAccessDenied) {
				w.WriteHeader(403)
				return
			}
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
	}).Methods(http.MethodPost)
}

func protectedWebFixture() bool {
	return os.Getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") == "1" && strings.HasPrefix(os.Getenv("VROOLI_VARIANT"), "protected-")
}
