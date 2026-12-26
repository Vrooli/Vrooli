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
// A request that presents an agent identity is that run and never the owner,
// even where a loopback caller would otherwise be the owner. A verified run may
// request its configured inbox audience; a credential-free direct loopback
// call receives the local-agent audience, and the handler applies the same
// data-driven decision permission to both. Otherwise the owner's verified login,
// cookie or bearer makes an
// owner reader; otherwise a bearer that is a verified ask-reader service token
// reads the asks that service raised as events; a bearer that is a verified
// sender service token reads the asks that service sent directly. A caller
// with no identity outside direct loopback, or whose supplied credential does
// not verify, gets owneridentity.ErrUnauthenticated.
func ReaderFor(ctx context.Context, headers http.Header, owner Verifier, services ServiceVerifiers) (hub.AskAudience, error) {
	return ReaderForPeer(ctx, headers, owner, services, "")
}

// ReaderForPeer resolves the caller's ask audience. A credential-free caller
// connected directly from loopback is admitted as a local agent; its access is
// still subject to the data-driven agent permission policy in the handler.
// Supplied credentials, including invalid ones, are always verified and never
// downgraded to the local-agent path.
func ReaderForPeer(ctx context.Context, headers http.Header, owner Verifier, services ServiceVerifiers, peerAddr string) (hub.AskAudience, error) {
	if ownerCtx, ok := ownerFromContext(ctx); ok && ownerCtx.refused {
		return hub.AskAudience{}, owneridentity.ErrUnauthenticated
	}
	if !hasProducerCredential(headers) && strings.TrimSpace(headers.Get("X-Vrooli-Identity-Subject")) == "" && loopbackPeer(peerAddr) {
		return hub.AskAudience{All: true}, nil
	}
	agent := provenance.FromContext(ctx)
	if strings.TrimSpace(headers.Get(cliutil.HeaderAgentIdentityToken)) != "" || agent.IsAgent() {
		if !agent.IsVerifiedAgent() || strings.TrimSpace(agent.RunID) == "" {
			return hub.AskAudience{}, owneridentity.ErrUnauthenticated
		}
		return hub.AskAudience{
			CreatedBy:    "run:" + strings.TrimSpace(agent.RunID),
			Conversation: strings.TrimSpace(agent.ConversationID),
			Subject:      strings.TrimSpace(agent.Subject),
		}, nil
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
	return hub.AskAudience{}, owneridentity.ErrUnauthenticated
}

func loopbackPeer(peerAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(peerAddr))
	if err != nil {
		host = strings.Trim(strings.TrimSpace(peerAddr), "[]")
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
