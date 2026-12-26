package rentaltest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"compute-manager/internal/module"
	"compute-manager/internal/ownership"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// As is who a request comes from, already verified.
type As func(context.Context) context.Context

func Nobody(ctx context.Context) context.Context { return ctx }

// Person is signed in at this computer.
func Person(ctx context.Context) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "me", Source: identity.SourcePersonalLocal})
}

func Agent(ctx context.Context) context.Context {
	return provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-1", Subject: "rigel"})
}

func Service(subject, audience string, scopes ...string) As {
	return func(ctx context.Context) context.Context {
		return identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorService, Verified: true, Subject: subject, Audience: audience, Scopes: scopes})
	}
}

const asHeader = "X-Test-As"

// Site is a module behind a real server.
type Site struct {
	URL    string
	Client *http.Client
}

// Serve runs a module as the app does, for the people named here. Requests by
// "elsewhere" come from another computer, and those by "phone" from a device at
// home.
func Serve(t *testing.T, m module.Module, people map[string]As) *Site {
	t.Helper()
	router := mux.NewRouter()
	m.Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if as := people[r.Header.Get(asHeader)]; as != nil {
			ctx = as(ctx)
		}
		ownership.AtHome(router).ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(server.Close)
	return &Site{URL: server.URL, Client: server.Client()}
}

// By makes a client's requests come from one of those people.
func By(name string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(asHeader, name)
			switch name {
			case "elsewhere":
				req.Header().Set("X-Forwarded-For", "203.0.113.9")
			case "phone":
				req.Header().Set("X-Forwarded-For", "192.168.1.9")
				req.Header().Set("X-Forwarded-Host", "192.168.1.2:3000")
				req.Header().Set("Origin", "http://192.168.1.2:3000")
			}
			return next(ctx, req)
		}
	}))
}
