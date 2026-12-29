package signin

import (
	"context"
	"net/http"
	"os/user"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/provenance"
)

// personHere is the person at this computer. It takes no sign-in: whoever opens
// the page or runs a command here is them, as the user this program runs as. A
// request that came from anywhere else says nothing about who sits here, also when
// the page server or a tunnel on this computer hands it on.
type personHere struct {
	currentUser func() (*user.User, error)
}

func newPersonHere() authn.Provider {
	return personHere{currentUser: user.Current}
}

func (personHere) Source() identity.AuthSource {
	return identity.SourcePersonalLocal
}

func (p personHere) VerifyRequest(ctx context.Context, req *http.Request) (identity.Principal, error) {
	// The agent brings requests of another computer from this one's own address.
	// Who asks there is known by callers, or not at all. A request from elsewhere is
	// no failed proof either: the owner may bring another one through the tunnel.
	if nodecaller.Carried(req) || !madeHere(req) {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.Source())
	}
	if provenance.FromContext(ctx).IsVerifiedAgent() {
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, p.Source())
	}
	lookup := p.currentUser
	if lookup == nil {
		lookup = user.Current
	}
	current, err := lookup()
	if err != nil || current == nil || strings.TrimSpace(current.Uid) == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureUnavailable, p.Source())
	}
	return identity.Principal{
		Kind: identity.ActorHuman, Subject: "osuser:" + strings.TrimSpace(current.Uid),
		Realm: "personal_local", Scopes: []string{
			"vrooli-onboarding:read", "vrooli-onboarding:write", "vrooli-onboarding:destructive",
		}, Verified: true, Source: p.Source(), Sources: []identity.AuthSource{p.Source()},
	}, nil
}

// madeHere says that a request was made on this computer, and by no page from
// elsewhere: a browser names the page that asks, and any website can post to an
// address of this computer.
func madeHere(req *http.Request) bool {
	if !authn.FromThisComputer(req) {
		return false
	}
	for _, origin := range req.Header.Values("Origin") {
		page, err := discovery.ParseHTTPOrigin(origin)
		if err != nil || !authn.FromThisComputer(&http.Request{RemoteAddr: req.RemoteAddr, Host: page.Host}) {
			return false
		}
	}
	return true
}

var _ authn.Provider = personHere{}
