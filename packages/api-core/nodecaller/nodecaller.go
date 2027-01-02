// Package nodecaller lets an app know who asks from another computer. The control
// plane signs who asks for one call, the agent here brings it along, and the app
// checks that it is the control plane this computer joined. That one may do
// everything here, up to the limit that a person at this computer set.
package nodecaller

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	goodFor = 2 * time.Minute
	// clocks is how far the clocks of two computers may be apart.
	clocks   = 5 * time.Minute
	mostBody = 16 << 20
)

// Signer holds the identity key of a control plane.
type Signer interface{ Sign([]byte) []byte }

// Sign says which person asks for one call on another computer. It is good
// for this node, scenario, procedure and body only, once and for a short time.
func Sign(signer Signer, nodeID, scenario, procedure, person string, body []byte, now time.Time) (*channelv1.SignedCaller, error) {
	return sign(signer, channelv1.CallerKind_CALLER_KIND_PERSON, nodeID, scenario, procedure, person, body, now)
}

// SignApp is Sign for an app that asks while no person is there. The name is the
// app's id, from its own verified proof.
func SignApp(signer Signer, nodeID, scenario, procedure, app string, body []byte, now time.Time) (*channelv1.SignedCaller, error) {
	return sign(signer, channelv1.CallerKind_CALLER_KIND_APP, nodeID, scenario, procedure, app, body, now)
}

func sign(signer Signer, kind channelv1.CallerKind, nodeID, scenario, procedure, subject string, body []byte, now time.Time) (*channelv1.SignedCaller, error) {
	if signer == nil {
		return nil, errors.New("nodecaller: the control plane has no identity key")
	}
	sum := sha256.Sum256(body)
	caller, err := proto.Marshal(&channelv1.Caller{
		Kind: kind, NodeId: nodeID, Scenario: scenario, Procedure: "/" + strings.Trim(procedure, "/"), RequestSha256: sum[:], Subject: subject,
		IssuedAt: timestamppb.New(now), ExpiresAt: timestamppb.New(now.Add(goodFor)), Nonce: rand.Text(),
	})
	if err != nil {
		return nil, err
	}
	return &channelv1.SignedCaller{Caller: caller, Signature: signer.Sign(nodestate.CallerProof(caller))}, nil
}

// Carried says that the agent on this computer brought a request from another
// one. It arrives from this computer's own address, so an app that trusts that
// address must not trust this request.
func Carried(req *http.Request) bool { return req != nil && Marked(req.Header) }

// Marked is Carried for a handler that has only the headers.
func Marked(header http.Header) bool {
	return len(header.Values(nodestate.CarriedHeader)) != 0 || len(header.Values(nodestate.CallerHeader)) != 0
}

// FromApp starts the subject of an app that asks while no person is there. A
// person's subject starts with FromPerson.
const (
	FromPerson = "other-computer:"
	FromApp    = FromPerson + "service:"
)

// Provider knows the person or app that asks from the computer that this one
// joined. They may do everything up to the limit of this computer.
type Provider struct {
	// Scenario is the app that is asked.
	Scenario string
	// StateDir is the folder of the agent on this computer.
	StateDir string
	// Scopes are what a level holds in this app. The level is one of
	// nodestate.Levels, and nodestate.LevelFull when this computer has no limit.
	Scopes func(level string) []string
	Now    func() time.Time

	mu   sync.Mutex
	used map[string]time.Time
}

var _ authn.Provider = (*Provider)(nil)

func (p *Provider) Source() identity.AuthSource { return identity.SourceOtherComputer }

// VerifyRequest reads the body to check it, and puts it back.
func (p *Provider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	if req == nil || len(req.Header.Values(nodestate.CallerHeader)) == 0 {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, p.Source())
	}
	caller, class := p.check(req)
	if class != "" {
		return identity.Principal{}, identity.NewFailure(class, p.Source())
	}
	kind, subject := identity.ActorHuman, FromPerson+caller.GetSubject()
	if caller.GetKind() == channelv1.CallerKind_CALLER_KIND_APP {
		kind, subject = identity.ActorService, FromApp+caller.GetSubject()
	}
	// With an error the level is the lowest, and that is what counts.
	level, _ := nodestate.AllowedLevel(p.StateDir)
	return identity.Principal{
		Kind: kind, Subject: subject, Realm: string(p.Source()), Scopes: p.Scopes(level),
		Verified: true, Source: p.Source(), Sources: []identity.AuthSource{p.Source()}, ExpiresAt: caller.GetExpiresAt().AsTime(),
	}, nil
}

func (p *Provider) check(req *http.Request) (*channelv1.Caller, identity.FailureClass) {
	values := req.Header.Values(nodestate.CallerHeader)
	raw, err := base64.RawURLEncoding.DecodeString(values[0])
	signed, caller := &channelv1.SignedCaller{}, &channelv1.Caller{}
	if len(values) != 1 || err != nil || proto.Unmarshal(raw, signed) != nil || !authn.FromThisComputer(req) {
		return nil, identity.FailureInvalid
	}
	key, err := os.ReadFile(nodestate.ControlPlaneKeyPath(p.StateDir)) // #nosec G304 -- the agent's own state folder.
	if err != nil {
		return nil, identity.FailureUnavailable
	}
	pinned, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(key)))
	if err != nil || len(pinned) != ed25519.PublicKeySize {
		return nil, identity.FailureUnavailable
	}
	if !ed25519.Verify(pinned, nodestate.CallerProof(signed.GetCaller()), signed.GetSignature()) || proto.Unmarshal(signed.GetCaller(), caller) != nil {
		return nil, identity.FailureInvalid
	}
	node, err := os.ReadFile(nodestate.NodeIDPath(p.StateDir)) // #nosec G304 -- the agent's own state folder.
	if err != nil {
		return nil, identity.FailureUnavailable
	}
	if caller.GetNodeId() == "" || caller.GetNodeId() != strings.TrimSpace(string(node)) || caller.GetScenario() != p.Scenario ||
		caller.GetProcedure() != req.URL.Path || req.URL.RawQuery != "" || caller.GetSubject() == "" || caller.GetNonce() == "" {
		return nil, identity.FailureInvalid
	}
	switch caller.GetKind() {
	case channelv1.CallerKind_CALLER_KIND_PERSON:
		// Nobody is taken for an app by their name.
		if strings.HasPrefix(FromPerson+caller.GetSubject(), FromApp) {
			return nil, identity.FailureInvalid
		}
	case channelv1.CallerKind_CALLER_KIND_APP:
	default:
		return nil, identity.FailureInvalid
	}
	body, err := takeBody(req)
	if err != nil {
		return nil, identity.FailureInvalid
	}
	if sum := sha256.Sum256(body); subtle.ConstantTimeCompare(sum[:], caller.GetRequestSha256()) != 1 {
		return nil, identity.FailureInvalid
	}
	return caller, p.once(caller)
}

// once refuses a caller that is too old, or that was here before.
func (p *Provider) once(caller *channelv1.Caller) identity.FailureClass {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	at, issued, expires := now(), caller.GetIssuedAt().AsTime(), caller.GetExpiresAt().AsTime()
	if expires.Sub(issued) > goodFor || at.Add(clocks).Before(issued) || !at.Before(expires.Add(clocks)) {
		return identity.FailureExpired
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for nonce, until := range p.used {
		if !at.Before(until) {
			delete(p.used, nonce)
		}
	}
	if _, seen := p.used[caller.GetNonce()]; seen {
		return identity.FailureInvalid
	}
	if p.used == nil {
		p.used = map[string]time.Time{}
	}
	p.used[caller.GetNonce()] = expires.Add(clocks)
	return ""
}

func takeBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, mostBody+1))
	if err = errors.Join(err, req.Body.Close()); err != nil {
		return nil, err
	}
	if len(body) > mostBody {
		return nil, errors.New("the request is too large to check")
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}
