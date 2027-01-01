package review

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"

	"tech-tree-designer/internal/artifact"
)

// An independent owner can explicitly publish this exact selection. An
// automated run needs a verified, live delegation for this exact operation
// and target. A Swarm plan reference, workspace role or host is never a grant.
const capability = "tech-tree-designer:write"
const publish = "proposal.publish"
const generate = "proposal.generate"

type operationAuthority struct{}

func exactRule(grant *identity.OperationGrant, operation, target string) bool {
	if grant == nil {
		return false
	}
	if len(grant.Rules) == 0 {
		return slices.Contains(grant.Targets, target) && slices.Contains(grant.Operations, operation)
	}
	for _, rule := range grant.Rules {
		if slices.Contains(rule.Targets, target) && slices.Contains(rule.Operations, operation) {
			return true
		}
	}
	return false
}

func admit(ctx context.Context, ref, selection, operation string) (string, error) {
	target := "tech-tree-designer:proposal/" + selection
	actor, grant, err := authn.AdmitOperation(ctx, capability, operation, target)
	if err != nil {
		return "", denied("sign in as an independent owner or supply a current grant for %s on this exact selection", operation)
	}
	if actor.IsHuman() {
		if _, err := authn.RequireIndependentHuman(ctx); err != nil || !authn.ProvenOwner(actor, capability) || ref != "owner@"+selection {
			return "", denied("publication requires an independent, verified owner confirming this selection")
		}
	} else if grant == nil || grant.ID != ref || !exactRule(grant, operation, target) {
		return "", denied("operation grant does not match this selection")
	}
	return actor.Subject, nil
}

func (operationAuthority) Check(ctx context.Context, ref string, p *pb.Proposal, e *pb.Entry) error {
	if p.Selection == nil || !slices.Contains(p.Selection.Paths, e.Path) {
		return denied("the file is outside the reviewed selection")
	}
	if _, err := admit(ctx, ref, p.Selection.Digest, publish); err != nil {
		return err
	}
	if e.Kind == "protocol" {
		if _, err := admit(ctx, ref, p.Selection.Digest, generate); err != nil {
			return err
		}
	}
	return nil
}

type sourceOwner struct{ store *artifact.Store }

func (o sourceOwner) Lookup(ctx context.Context, operation string) (string, error) {
	return o.store.Lookup(ctx, operation)
}

func canInstall(e *pb.Entry) bool {
	// Changes to agent instructions, workflows, requirements, experiences or
	// generated files require their own owner and are deliberately ineligible.
	return (e.Kind == "document" && !strings.EqualFold(path.Base(e.Path), "AGENTS.md") && !strings.EqualFold(path.Base(e.Path), "SKILL.md")) || e.Kind == "protocol"
}

func (o sourceOwner) Apply(ctx context.Context, operation, ref string, p *pb.Proposal, e *pb.Entry, text string) (string, error) {
	classified, err := classify(e.Path)
	if err != nil || !canInstall(classified) || e.Operation == "remove" || e.Owner != classified.Owner || classified.Kind != e.Kind ||
		operation != "atlas-review-"+digest([]byte(p.Selection.Digest+"/"+e.Path)) || selectionDigest(p) != p.Selection.Digest {
		return "", denied("unsupported publication")
	}
	actor, err := admit(ctx, ref, p.Selection.Digest, publish)
	if err != nil {
		return "", err
	}
	return o.store.Install(ctx, artifact.Request{
		Path: e.Path, Operation: operation, ExpectedDigest: e.BaseDigest, ExpectedMode: e.BaseMode, Digest: e.Digest, Actor: actor, Text: text,
		Authorize: func(ctx context.Context) error { return (operationAuthority{}).Check(ctx, ref, p, e) },
	})
}

func (s *Service) owner(e *pb.Entry) Owner {
	if o := s.owners[e.Owner]; o != nil {
		return o
	}
	if canInstall(e) && s.files != nil {
		return sourceOwner{s.files}
	}
	return nil
}

func (s *Service) qualify(ctx context.Context, ref string, p *pb.Proposal, entries []*pb.Entry) error {
	if ref == "" || s.authority == nil {
		return denied("a verified publication grant is required")
	}
	if s.repository() != p.Repository {
		return precondition("a reviewed revision cannot be published to a different checkout")
	}
	for _, e := range entries {
		if e.Owner != local && s.owner(e) == nil {
			return precondition("no qualified application adapter for %s (%s)", e.Owner, e.Kind)
		}
		if err := s.authority.Check(ctx, ref, p, e); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) repository() string {
	if s.root == "" {
		return "Vrooli · repository unavailable"
	}
	return fmt.Sprintf("Vrooli · %s", digest([]byte(s.root))[:24])
}

func fileConflict(err error) bool { return errors.Is(err, artifact.ErrConflict) }
