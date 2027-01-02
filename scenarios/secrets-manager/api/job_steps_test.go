package main

import (
	"errors"
	"testing"
	"time"
)

func fixtureProposal() *moneyProposal {
	return &moneyProposal{"12.50", "USD", "Invented refund", "Fixture customer", "txn-example-42"}
}

func exerciseReceipt(t *testing.T, p *PasswordManager, r accessRequest) {
	t.Helper()
	if r.Proposal == nil || *r.Proposal != *fixtureProposal() {
		t.Fatal("lost proposal")
	}
	ctx := t.Context()
	consume := func(actor, digest string, v *moneyProposal) error {
		_, err := p.consumeReceipt(ctx, r.WorkspaceID, actor, r.ID, digest, v, "simulated")
		return err
	}
	if consume("another", r.RequestDigest, r.Proposal) == nil || consume(r.RequestedBy, "bad digest", r.Proposal) == nil {
		t.Fatal("wrong actor or proof accepted")
	}
	for i := 0; i < 5; i++ {
		proposal := *r.Proposal
		fields := []*string{&proposal.Amount, &proposal.Currency, &proposal.Purpose, &proposal.Counterparty, &proposal.Reference}
		*fields[i] = []string{"12.51", "GBP", "Other reason", "Other party", "txn-other"}[i]
		if consume(r.RequestedBy, r.RequestDigest, &proposal) == nil {
			t.Fatal("changed proposal accepted")
		}
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		m := p
		if !p.memory {
			m = newPasswordManager(p.db)
		}
		go func() {
			_, err := m.consumeReceipt(ctx, r.WorkspaceID, r.RequestedBy, r.ID, r.RequestDigest, r.Proposal, "simulated")
			results <- err
		}()
	}
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("expected one winner %v %v", a, b)
	}
	got, err := p.getAccessRequest(ctx, r.WorkspaceID, r.ID)
	if err != nil || got.Result != "simulated" || got.Status != "consumed" || got.GrantID != "" {
		t.Fatalf("missing result %v %v", got, err)
	}
}

func TestJobExactHandoff(t *testing.T) {
	ctx := t.Context()
	p, item, g := credentialUseFixture(t)
	exec := &recordingBrowserExecutor{}
	p.SetTrustedBrowserExecutor(exec)
	const ws = "workspace-a"
	const actor = "agent-a"
	s, err := p.createBrowserSession(ctx, ws, actor, browserUseInput{GrantID: g.ID, ItemID: item.ID, Origin: g.Target, Account: item.Username, DocumentID: "document-1", Allowed: []string{"login", "submit"}})
	if err != nil {
		t.Fatal(err)
	}
	fill := func() error {
		_, err := p.browserAction(ctx, ws, actor, s.ID, browserActionInput{Action: "fill", Origin: s.Origin, DocumentID: s.DocumentID})
		return err
	}
	if err := fill(); err != nil {
		t.Fatal(err)
	}
	takeover := func() accessRequest {
		in := createAccessRequestInput{Kind: "hands", Origin: s.Origin, SessionID: s.ID, Reason: "invented human check"}
		if _, err := p.createAccessRequest(ctx, ws, "different", in); err == nil {
			t.Fatal("took another worker's session")
		}
		req, err := p.createAccessRequest(ctx, ws, actor, in)
		if err != nil {
			t.Fatal(err)
		}
		req, err = p.decideJob(ctx, ws, "owner", req.ID, req.RequestDigest, "approved", "", "job")
		if err != nil || req.Status != "owner_turn" {
			t.Fatalf("takeover %s %v", req.Status, err)
		}
		return req
	}
	r := takeover()
	if len(exec.cleared) == 0 || fill() == nil || p.setDrivingPaused(ctx, ws, g.ID, false) == nil {
		t.Fatal("handoff was not protected")
	}
	if _, err := p.giveBack(ctx, ws, "owner", r.ID, "wrong"); err == nil {
		t.Fatal("wrong handoff digest")
	}
	if got, err := p.giveBack(ctx, ws, "owner", r.ID, r.RequestDigest); err != nil || got.Status != "returned" {
		t.Fatalf("return %v %v", got, err)
	}
	if err := fill(); err != nil {
		t.Fatal(err)
	}
	r = takeover()
	if err := p.lock(ctx, ws, item.VaultID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.giveBack(ctx, ws, "owner", r.ID, r.RequestDigest); err == nil {
		t.Fatal("resumed locked session")
	}
}

func TestJobReceiptInvalidation(t *testing.T) {
	p := newPasswordManager(nil)
	ctx := t.Context()
	const ws = "local"
	for _, amount := range []string{"0", "-1", "1e3", " 1.20", "1.00000001"} {
		v := fixtureProposal()
		v.Amount = amount
		if _, err := p.createAccessRequest(ctx, ws, "worker", createAccessRequestInput{Kind: "money", Reason: "invented", Proposal: v}); err == nil {
			t.Fatal("invalid amount accepted")
		}
	}
	issue := func() accessRequest {
		r, err := p.createAccessRequest(ctx, ws, "worker", createAccessRequestInput{Kind: "money", Reason: "test", Proposal: fixtureProposal()})
		if err != nil {
			t.Fatal(err)
		}
		r, err = p.decideJob(ctx, ws, "owner", r.ID, r.RequestDigest, "approved", "", "job")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	consume := func(r accessRequest) error {
		_, err := p.consumeReceipt(ctx, ws, "worker", r.ID, r.RequestDigest, r.Proposal, "simulated")
		return err
	}
	expired := issue()
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	p.requests[expired.ID] = expired
	if consume(expired) == nil {
		t.Fatal("expired receipt used")
	}
	stopped := issue()
	if _, err := p.exitEveryone(ctx, ws); err != nil || consume(stopped) == nil {
		t.Fatal("receipt survived exit")
	}
	if err := consume(issue()); err != nil {
		t.Fatal(err)
	}
	if err := consume(issue()); !errors.Is(err, errDecisionConflict) {
		t.Fatalf("reference reused %v", err)
	}
}
