package communication

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type sendAuthorityFixture struct {
	calls  int
	denyAt int
}

func (a *sendAuthorityFixture) AuthorizeSend(context.Context, ProposalScope, string, Snapshot) error {
	a.calls++
	if a.calls == a.denyAt {
		return errors.New("revoked")
	}
	return nil
}

type approvalFixture struct {
	observation ApprovalObservation
	calls       int
	denyAt      int
}

func (a *approvalFixture) ReadApproval(context.Context, ProposalScope, string, Snapshot, time.Time) (ApprovalObservation, error) {
	a.calls++
	if a.calls == a.denyAt {
		return ApprovalObservation{}, errors.New("stale")
	}
	return a.observation, nil
}

type providerFixture struct {
	calls        int
	receipt      ProviderReceipt
	err          error
	retryReceipt ProviderReceipt
	raw          []byte
}

func (p *providerFixture) Submit(_ context.Context, _ string, _ string, raw []byte) (ProviderReceipt, error) {
	p.calls++
	p.raw = raw
	if p.calls > 1 && p.retryReceipt != (ProviderReceipt{}) {
		return p.retryReceipt, nil
	}
	return p.receipt, p.err
}

func TestSenderRequiresCurrentApprovalAndNeverRepeatsUncertainSubmission(t *testing.T) {
	cases := []struct {
		name                        string
		receipt                     ProviderReceipt
		providerErr                 error
		authorityDeny, approvalDeny int
		expected                    error
		state                       string
		calls                       int
		retryReceipt                ProviderReceipt
	}{
		{name: "sent", receipt: ProviderReceipt{MessageID: "provider-id", ThreadID: "thread"}, state: "sent", calls: 1},
		{name: "timeout", providerErr: errors.New("timeout"), expected: ErrSendOutcomeUnknown, state: "uncertain", calls: 1},
		{name: "proven not dispatched", providerErr: ErrProviderNotDispatched, expected: ErrSendNotDispatched, state: "ready", calls: 1, retryReceipt: ProviderReceipt{MessageID: "provider-id", ThreadID: "thread"}},
		{name: "malformed receipt", expected: ErrSendOutcomeUnknown, state: "uncertain", calls: 1},
		{name: "receipt without thread", receipt: ProviderReceipt{MessageID: "provider-id"}, expected: ErrSendOutcomeUnknown, state: "uncertain", calls: 1},
		{name: "rejected", receipt: ProviderReceipt{Rejected: true}, expected: ErrSendRejected, state: "rejected", calls: 1},
		{name: "grant revoked during preparation", authorityDeny: 2, expected: ErrSendNotAuthorized, state: "ready"},
		{name: "approval revoked during preparation", approvalDeny: 2, expected: ErrSendNotAuthorized, state: "ready"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			if _, err = db.Exec(Schema()); err != nil {
				t.Fatal(err)
			}
			snapshot := exampleSnapshot()
			snapshot.Attachments = nil
			digest, err := snapshot.Digest()
			if err != nil {
				t.Fatal(err)
			}
			scope := ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}
			now := time.Now().UTC()
			decision := DecisionContext{Question: "Send?", Why: "Relevant", FollowUpOwner: "Team", OnReply: "Review", OnSilence: "Review", Verification: RecipientCheck{Status: "unverified", Details: "Not checked"}}
			request, err := BuildDecisionAsk("proposal", snapshot, decision, now.Add(time.Hour), nil)
			if err != nil {
				t.Fatal(err)
			}
			proposals := NewSQLProposalLedger(db)
			if err = proposals.Reserve(ctx, scope, "proposal", request); err != nil {
				t.Fatal(err)
			}
			if err = proposals.Record(ctx, scope, "proposal", "ask", true); err != nil {
				t.Fatal(err)
			}
			auth := &sendAuthorityFixture{denyAt: tc.authorityDeny}
			approval := &approvalFixture{observation: ApprovalObservation{AskID: "ask", Digest: digest, AnsweredBy: "owner", AnsweredAt: now}, denyAt: tc.approvalDeny}
			provider := &providerFixture{receipt: tc.receipt, err: tc.providerErr, retryReceipt: tc.retryReceipt}
			commands := NewSQLSendLedger(db)
			callbacks := 0
			sender := Sender{Authority: auth, Approvals: approval, Commands: commands, Provider: provider, Now: func() time.Time { return now }, AfterSent: func(context.Context, ProposalScope) { callbacks++ }}
			_, err = sender.Send(ctx, scope, "command", "proposal", "binding", "<command@example.test>", snapshot)
			if !errors.Is(err, tc.expected) {
				t.Fatalf("send: %v, want %v", err, tc.expected)
			}
			if provider.calls != tc.calls {
				t.Fatalf("provider calls: %d", provider.calls)
			}
			if (callbacks == 1) != (tc.state == "sent") {
				t.Fatalf("backfill callbacks=%d state=%s", callbacks, tc.state)
			}
			command, err := commands.Get(ctx, scope, "command")
			if err != nil || command.State != tc.state {
				t.Fatalf("state %+v: %v", command, err)
			}
			if tc.calls == 1 {
				if len(provider.raw) == 0 {
					t.Fatal("empty provider message")
				}
				_, err = sender.Send(ctx, scope, "command", "proposal", "binding", "<command@example.test>", snapshot)
				if errors.Is(tc.expected, ErrSendNotDispatched) {
					command, getErr := commands.Get(ctx, scope, "command")
					if err != nil || getErr != nil || command.State != "sent" || provider.calls != 2 {
						t.Fatalf("safe retry: command=%+v send=%v get=%v provider calls=%d", command, err, getErr, provider.calls)
					}
				} else if !errors.Is(err, ErrSendConflict) || provider.calls != 1 {
					t.Fatalf("duplicate submission: %v calls=%d", err, provider.calls)
				}
			}
		})
	}
}
