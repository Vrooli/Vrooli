package identity

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/askreader"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"

	"notification-hub/internal/hub"
)

// An ask carries the questions, answers and notes the operator exchanged with
// one requester, and the sender's host paths. Readers are the owner, a verified
// producer with its scoped audience, or a credential-free direct loopback
// caller evaluated under the configured agent permission policy. The service
// principal names, audience and scope are api-core's askreader contract, shared
// with every scenario that reads its asks back.

// Creator is the identity recorded on an ask a producer sends: "run:<run id>"
// for a verified agent run, "owner:<subject>" for the owner, and "" for a
// caller with no identity. Local-agent access is not a producer identity and
// is not persisted as creator provenance.
func (p Producer) Creator() string {
	if p.Anonymous() {
		return ""
	}
	return p.Key
}

// Audience is the audience a verified producer reads back what it sent: the
// owner reads everything, and a run reads its conversation and, naming the exact
// subject key, the asks of the same owner. A credential-free loopback agent
// receives the configured inbox audience; its permission is checked by the
// handler.
func (p Producer) Audience() hub.AskAudience {
	switch {
	case p.Anonymous():
		return hub.AskAudience{}
	case strings.HasPrefix(p.Key, "owner:"):
		return hub.OwnerAudience()
	}
	return hub.AskAudience{
		CreatedBy: p.Key, Conversation: p.Conversation, Subject: p.Subject,
		DirectSubjectSource: p.Source,
	}
}

// ReaderFor resolves which asks the caller of GetAsk, ListAsks or Wait may see.
//
// Identity is attribution, not a read gate (operator intent, 2026-12-18): the
// owner sees the owner view, a verified run or service keeps its own scope, and
// an unresolvable credential is admitted as a best-effort agent whose access the
// handler governs with the configured agent permission policy. See ReaderForPeer.
func ReaderFor(ctx context.Context, headers http.Header, owner Verifier, services ServiceVerifiers) (hub.AskAudience, error) {
	return ReaderForPeer(ctx, headers, owner, services, "")
}

// ReaderForPeer resolves the caller's ask audience. A credential-free caller
// connected directly from loopback is admitted as a local agent; its access is
// still subject to the data-driven agent permission policy in the handler.
//
// A caller that PRESENTS a credential the Hub cannot resolve — an unverifiable
// run token, a refused owner assertion, or a service credential whose exchange
// failed — is not refused. Identity is attribution, not a hard gate (operator
// intent, 2026-12-18): it is admitted as a best-effort local agent, and the
// configured agent permission policy (open by default) governs. A caller with
// no credential at all from a non-loopback peer is still refused, so an
// anonymous remote caller cannot enumerate every decision.
func ReaderForPeer(ctx context.Context, headers http.Header, owner Verifier, services ServiceVerifiers, peerAddr string) (hub.AskAudience, error) {
	// A presented agent run identity is never the owner, even with an owner
	// header: the run governs. A presented-but-unverified run token is the
	// best-effort local-agent class.
	agent := provenance.FromContext(ctx)
	if strings.TrimSpace(headers.Get(cliutil.HeaderAgentIdentityToken)) != "" || agent.IsAgent() {
		if agent.IsVerifiedAgent() && strings.TrimSpace(agent.RunID) != "" {
			return hub.AskAudience{
				CreatedBy:    "run:" + strings.TrimSpace(agent.RunID),
				Conversation: strings.TrimSpace(agent.ConversationID),
				Subject:      strings.TrimSpace(agent.Subject),
			}, nil
		}
		// A presented-but-unverified run token is the best-effort local-agent
		// class, marked degraded so host-file routes still refuse it.
		return hub.AskAudience{All: true, Degraded: true}, nil
	}
	if _, err := ReadSubject(ctx, headers, owner); err == nil {
		return hub.OwnerAudience(), nil
	}
	if source, err := askreader.VerifiedSource(ctx, services.AskReaders, headers); err == nil {
		return hub.AskAudience{Source: source}, nil
	} else if strings.TrimSpace(headers.Get("Authorization")) != "" {
		// Keep the public refusal generic, but retain the role verifier's
		// noncredential diagnostic so configured JWKS and claim mismatches can
		// be separated without logging bearer material.
		slog.Warn("ask-reader service identity refused", "reason", err)
	}
	if source, err := hubsender.VerifiedSource(ctx, services.Senders, headers); err == nil {
		// A sender reads back the asks it sent, as a run does; it never reads the
		// asks another scenario raised.
		return hub.AskAudience{CreatedBy: serviceKeyPrefix + source, DirectSubjectSource: source}, nil
	}
	// A credential-free direct loopback caller is the trusted local-agent class
	// (not degraded). A presented-but-unresolvable credential is the same class
	// but marked degraded, so host-file routes still refuse it while the open
	// decision surface admits it. A caller that offered no credential at all from
	// a non-loopback peer is still refused.
	trustedLocal := loopbackPeer(peerAddr) && !credentialPresented(ctx, headers)
	if trustedLocal {
		return hub.AskAudience{All: true}, nil
	}
	if credentialPresented(ctx, headers) || loopbackPeer(peerAddr) {
		return hub.AskAudience{All: true, Degraded: true}, nil
	}
	return hub.AskAudience{}, owneridentity.ErrUnauthenticated
}

// isOwnerRefused reports a request whose presented owner credential failed to
// verify. It is used to decide the best-effort agent class.
func isOwnerRefused(ctx context.Context) bool {
	owner, ok := ownerFromContext(ctx)
	return ok && owner.refused
}

// credentialPresented reports that the caller offered an identity the Hub tried
// and failed to resolve, so it may be admitted as a best-effort agent. A
// refused owner context is a presented owner credential that failed to verify.
func credentialPresented(ctx context.Context, headers http.Header) bool {
	return isOwnerRefused(ctx) || hasProducerCredential(headers) || strings.TrimSpace(headers.Get("X-Vrooli-Identity-Subject")) != ""
}

func loopbackPeer(peerAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(peerAddr))
	if err != nil {
		host = strings.Trim(strings.TrimSpace(peerAddr), "[]")
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
