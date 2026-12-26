package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A second browser must receive the login, and only the loopback API may
// receive the key. The approval itself comes from the real private UI.
type privateJobFixture struct {
	manager          *PasswordManager
	requestID        string
	site             *webAccountSite
	origin, endpoint string
	uses             atomic.Int32
}

func seedPrivateJob(t *testing.T, p *PasswordManager) *privateJobFixture {
	t.Helper()
	ctx := t.Context()
	f := &privateJobFixture{manager: p, site: &webAccountSite{password: "fixture-login-only"}}
	web := httptest.NewTLSServer(f.site)
	t.Cleanup(web.Close)
	f.origin = web.URL
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-api-only" || r.URL.Path != "/read" {
			http.Error(w, "unexpected credential", 403)
			return
		}
		f.uses.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(endpoint.Close)
	f.endpoint = endpoint.URL
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(p.lock(ctx, "local", "personal", false))
	actor := newPlanetPrincipal("local", "codex", "release")
	check(p.ensurePlanet(ctx, "local", actor, "codex", "release"))
	_, err := p.namePlanet(ctx, "local", actor, "Echo")
	check(err)
	var places []accessRequestPlace
	for _, input := range []createItemInput{
		{Type: "login", Name: "Release site", Who: "some_agents", URI: web.URL, Username: "robin@example.invalid", Fields: map[string]string{"password": f.site.password}},
		{Type: "api_credential", Name: "Release API", Who: "some_agents", URI: endpoint.URL, Fields: map[string]string{"token": "fixture-api-only"}},
	} {
		item, err := p.createItem(ctx, "local", "personal", "local-owner", "", input)
		check(err)
		operation := "use"
		if input.Type == "login" {
			operation = "inject"
		}
		places = append(places, accessRequestPlace{ItemID: item.ID, Operation: operation})
	}
	job, err := p.createAccessRequest(ctx, "local", actor, createAccessRequestInput{Places: places, Reason: "Check the release"})
	check(err)
	if len(job.GrantIDs) != 0 || job.Status != "pending" {
		t.Fatal("job bypassed owner decision")
	}
	f.requestID = job.ID
	check(p.lock(ctx, "local", "personal", true))
	return f
}

func (f *privateJobFixture) verify(ctx context.Context) error {
	p := f.manager
	job, err := p.getAccessRequest(ctx, "local", f.requestID)
	if err != nil || job.Status != "approved" || len(job.GrantIDs) != 2 {
		return fmt.Errorf("missing approved pair: %s (%v)", job.Status, err)
	}
	job.Origin, job.Username = f.origin, "robin@example.invalid"
	job.GrantID, job.ItemID = job.GrantIDs[0], job.Places[0].ItemID
	if err := runWebForm(ctx, p, job, "/login"); err != nil {
		return err
	}
	f.site.mu.Lock()
	signed := f.site.signIns
	f.site.mu.Unlock()
	if signed != 1 {
		return fmt.Errorf("expected one confirmed site sign-in, saw %d", signed)
	}
	return f.checkKeyAndFinish(ctx, job)
}

func (f *privateJobFixture) checkKeyAndFinish(ctx context.Context, job accessRequest) error {
	p := f.manager
	session, token, err := p.createBrokerSession(ctx, "local", job.RequestedBy, brokerSessionInput{ItemID: job.Places[1].ItemID, GrantID: job.GrantIDs[1], TargetOrigin: f.endpoint, AllowInternal: true})
	if err != nil {
		return err
	}
	read := func() error {
		res, err := p.brokerOperation(ctx, "local", job.RequestedBy, session.ID, token, brokerOperationInput{Method: "GET", Path: "/read"})
		if err != nil {
			return err
		}
		if res.Status != 204 {
			return fmt.Errorf("unexpected API response %d", res.Status)
		}
		return nil
	}
	if err := read(); err != nil {
		return err
	}
	if _, err := p.finishJob(ctx, "local", job.RequestedBy, job.ID, "Confirmed login and key read"); err != nil {
		return err
	}
	if read() == nil || f.uses.Load() != 1 {
		return fmt.Errorf("credential still usable after job ended")
	}
	return nil
}

func verifyPrivateJobs(t *testing.T, jobs []*privateJobFixture) {
	t.Helper()
	for _, f := range jobs {
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		err := f.verify(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		t.Log("Passkey job confirmed one protected sign-in, one API read and rejection after finish")
	}
}
