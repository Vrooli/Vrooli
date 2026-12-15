package server

import (
	"context"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount/hostedtest"
	"testing"
	"time"
)

func vegaHuman() identity.Principal {
	return identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "local", ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"system-monitor:write"}}
}

func TestVegaOwner(t *testing.T) {
	p := vegaHuman()
	owner := func(workspace string) bool {
		id, err := vegaInstallation().Owner(identity.WithPrincipal(context.Background(), p), workspace)
		return err == nil && len(id) == 64
	}
	if !owner("vega") || owner("remote") {
		t.Fatal("wrong workspace binding")
	}
	p.Scopes = []string{"web-console:write"}
	if owner("vega") {
		t.Fatal("unrelated permission accepted")
	}
	p = vegaHuman()
	p.Source = identity.SourceUIFailOpen
	if owner("vega") {
		t.Fatal("unverified operator accepted")
	}
	p = vegaHuman()
	p.ExpiresAt = time.Now().Add(-time.Second)
	if owner("vega") {
		t.Fatal("expired operator accepted")
	}
}

func TestVegaAccountInterop(t *testing.T) {
	t.Setenv("VEGA_HOSTED_ACCOUNT_SOURCE", "system-monitor-one")
	t.Setenv("VEGA_HOSTED_ORIGIN", "https://vega.example")
	hostedtest.CheckInstallation(t, vegaInstallation(), vegaHuman(), "vega-fixture", "vega-machine")
}
