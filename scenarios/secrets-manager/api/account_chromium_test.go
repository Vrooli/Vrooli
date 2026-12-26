package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func testAccountMaintenanceChromium(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var mu sync.Mutex
	password := fmt.Sprintf("invented-%d", time.Now().UnixNano())
	var observed []string
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodGet {
			_, _ = fmt.Fprint(w, `<!doctype html><form method="post"><input id="username" name="username"><input type="password" id="password" name="password"><input type="password" id="new-password" name="new"><input id="code" name="code"><button type="submit" id="submit">Continue</button></form>`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		observed = append(observed, r.URL.Path)
		if r.PostFormValue("username") != "invented" || r.PostFormValue("password") != password || r.PostFormValue("code") != "137924" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/change-password":
			if r.PostFormValue("new") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			password = r.PostFormValue("new")
			_, _ = fmt.Fprint(w, `<!doctype html><p id="changed">Changed</p>`)
		case "/login":
			_, _ = fmt.Fprint(w, `<!doctype html><p id="signed-in">Signed in</p>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer site.Close()
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", site.URL)
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "required")
	p := newPasswordManager(openWorkspaceSecurityDB(t))
	p.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	item, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Name: "Invented", Username: "invented", URI: site.URL, Fields: map[string]string{"password": password}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{Revision: 1, Action: "stage", Password: "invented-next"}, nil); err != nil {
		t.Fatal(err)
	}
	result, err := p.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{Revision: 1, Action: "verify", Code: "137924"}, nil)
	mu.Lock()
	defer mu.Unlock()
	if err != nil || result.Status != "verified" || password != "invented-next" || fmt.Sprint(observed) != "[/change-password /login]" {
		t.Fatalf("rotation %s: %v, submitted %v", result.Status, err, observed)
	}
}
