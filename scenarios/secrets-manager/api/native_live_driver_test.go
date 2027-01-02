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
)

func TestNativeLiveDriverPopup(t *testing.T) {
	browser := os.Getenv("PHERKAD_TEST_CHROMIUM")
	if browser == "" || os.Getenv("DEVICE_CONTROL_PROTECTED_FIXTURE") != "1" || !strings.HasPrefix(os.Getenv("VROOLI_VARIANT"), "protected-") {
		t.Skip("requires Device Control protected Chromium fixture")
	}
	browserProfile(t, browser, "strict", true)
}

// The protected browser reports only whether the synthetic field was filled
// or cleared. The owner's regular browser has a different page on this origin.
func serveDriveSite(w http.ResponseWriter, r *http.Request, events chan<- string) bool {
	switch r.URL.Path {
	case "/agent":
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><form onsubmit="return false"><input type=password id=password><button id=submit>Go</button></form>
<script>document.querySelector('#password').addEventListener('input',e=>{
fetch(e.target.value==='fixture-secret'?'/filled':e.target.value===''?'/cleared':'/unexpected',{method:'POST'})
})</script>`))
	case "/filled", "/cleared", "/unexpected":
		select {
		case events <- r.URL.Path:
		default:
		}
		w.WriteHeader(204)
	default:
		return false
	}
	return true
}

type popupDrive struct {
	p       *PasswordManager
	driver  *browserDriverExecutor
	req     accessRequest
	input   browserUseInput
	session browserSession
	events  <-chan string
	step    int
}

// Run a real agent action after each committed owner decision, before the
// popup refreshes. Failed decisions (including bad proof) never advance it.
func observePopupDrive(t *testing.T, next http.Handler, p *PasswordManager, item VaultItem, req accessRequest, events <-chan string) http.Handler {
	driver := newBrowserDriverExecutor()
	p.SetTrustedBrowserExecutor(driver)
	d := popupDrive{p: p, driver: driver, req: req, events: events, input: browserUseInput{ItemID: item.ID, Origin: item.URI, Account: item.Username, TargetURL: item.URI + "/agent", Selectors: map[string]string{"password": "#password"}, Allowed: []string{"login", "submit"}, SubmitSelector: "#submit", SuccessSelector: "#signed-in"}}
	var mu sync.Mutex
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if d.step != 4 {
			t.Errorf("completed %d of 4 live popup checks", d.step)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = driver.Close(ctx, d.session)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if r.Method != "POST" || !(path == "/api/v1/access-requests/"+req.ID+"/approve" || path == "/api/v1/native-host/drive" || strings.HasSuffix(path, "/revoke") && strings.HasPrefix(path, "/api/v1/grants/")) {
			next.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		response := httptest.NewRecorder()
		next.ServeHTTP(response, r)
		if response.Code >= 200 && response.Code < 300 {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			if err := d.check(ctx); err != nil {
				t.Errorf("step %d: %v", d.step, err)
				http.Error(w, "protected page check failed", 500)
				return
			}
			t.Log([]string{"Approved Echo and observed real managed Chromium fill", "Pause cleared the field and blocked fill, submit and replacement", "Resume restored fill in the same protected session", "Leave revoked grant, removed driver binding and blocked fill"}[d.step])
			d.step++
		}
		for k, v := range response.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(response.Code)
		_, _ = response.Body.WriteTo(w)
	})
}

func (d *popupDrive) action(ctx context.Context, action string) error {
	_, err := d.p.browserAction(ctx, "local", d.req.RequestedBy, d.session.ID, browserActionInput{Action: action, Origin: d.session.Origin, DocumentID: d.session.DocumentID})
	return err
}

func (d *popupDrive) observe(ctx context.Context, want string) error {
	select {
	case got := <-d.events:
		if got != want {
			return fmt.Errorf("expected %s, observed %s", want, got)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("missing %s event", want)
	}
}

func (d *popupDrive) check(ctx context.Context) error {
	switch d.step {
	case 0:
		req, err := d.p.getAccessRequest(ctx, "local", d.req.ID)
		if err != nil {
			return err
		}
		d.input.GrantID = req.Places[0].GrantID
		d.session, err = d.p.createBrowserSession(ctx, "local", d.req.RequestedBy, d.input)
		if err != nil {
			return fmt.Errorf("start session: %w", err)
		}
	case 1:
		if d.p.driverStates("local")[d.input.GrantID] != "paused" {
			return errors.New("not paused")
		}
		if err := d.observe(ctx, "/cleared"); err != nil {
			return err
		}
		for _, action := range []string{"fill", "submit"} {
			if !errors.Is(d.action(ctx, action), errAccessDenied) {
				return fmt.Errorf("%s not denied", action)
			}
		}
		if _, err := d.p.createBrowserSession(ctx, "local", d.req.RequestedBy, d.input); !errors.Is(err, errAccessDenied) {
			return errors.New("replacement not denied")
		}
		return nil
	case 2:
		if d.p.driverStates("local")[d.input.GrantID] != "driving" {
			return errors.New("not resumed")
		}
	case 3:
		g, err := d.p.getGrant(ctx, "local", d.input.GrantID)
		if err != nil || g.Status != "revoked" {
			return errors.New("grant not revoked")
		}
		if _, ok := d.driver.binding(d.session.ID); ok || d.action(ctx, "fill") == nil {
			return errors.New("protected browser still accessible")
		}
		return nil
	default:
		return errors.New("unexpected owner action")
	}
	if err := d.action(ctx, "fill"); err != nil {
		return fmt.Errorf("fill: %w", err)
	}
	return d.observe(ctx, "/filled")
}
