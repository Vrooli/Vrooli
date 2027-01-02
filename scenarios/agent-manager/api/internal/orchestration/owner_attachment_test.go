package orchestration

import (
	"context"
	"os"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
)

// A valid, live attached run whose attach carried no verified delegation is
// unattributed. When the existing owner infrastructure already knows the
// human who started its web-console session (a session-scoped standing grant),
// VerifyIdentityToken recovers and projects that owner. It attributes only —
// it never authorizes — and leaves the run untouched when nothing matches.
func TestVerifyIdentityTokenAttachesOwnerFromSessionGrant(t *testing.T) {
	ctx := context.Background()
	_, repos, events := testutil.SetupTestDBWithRepos(t)
	now := time.Now().UTC()
	grants := newMemStandingGrants()
	o := New(nil, nil, repos.Runs,
		WithEvents(events),
		WithIdentitySecret([]byte("owner-attachment-test-secret")),
		WithStandingGrants(grants),
		WithClock(func() time.Time { return now }),
	)
	attached, err := o.AttachRun(ctx, AttachRunRequest{HarnessKind: "opencode", HarnessSession: "owner-attach", ProcessID: os.Getpid(), WebConsoleSessionID: "wc-owner-attach"})
	if err != nil {
		t.Fatal(err)
	}
	if attached.Run.OwnerSubject != "" {
		t.Fatalf("fixture is already attributed: %q", attached.Run.OwnerSubject)
	}

	before, err := o.VerifyIdentityToken(ctx, attached.Token)
	if err != nil || before == nil || !before.Valid {
		t.Fatalf("unattributed run must still verify: %+v err=%v", before, err)
	}
	if before.Claims.Subject != "" {
		t.Fatalf("unattributed run must not gain a subject from nowhere: %q", before.Claims.Subject)
	}

	if err := grants.Put(ctx, &domain.StandingGrant{
		ID: "grant-1", Subject: "owner-9", SessionID: "wc-owner-attach", State: domain.StandingGrantApproved,
		ApprovedBy: "owner-9", ApprovedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	after, err := o.VerifyIdentityToken(ctx, attached.Token)
	if err != nil || after == nil || !after.Valid {
		t.Fatalf("verify failed after the session grant existed: %+v err=%v", after, err)
	}
	if after.Claims.Subject != "owner-9" {
		t.Fatalf("owner was not attached: subject=%q", after.Claims.Subject)
	}
	if after.Claims.Meta["owner_attached"] != "session-grant" {
		t.Fatalf("attachment was not marked: meta=%v", after.Claims.Meta)
	}
	if after.RunStatus != domain.RunStatusRunning {
		t.Fatalf("run status changed: %q", after.RunStatus)
	}
}

// A grant for a different web-console session must never attribute this run,
// and a revoked/expired grant names no active owner.
func TestVerifyIdentityTokenDoesNotAttachForeignOrStaleSessionOwner(t *testing.T) {
	ctx := context.Background()
	_, repos, events := testutil.SetupTestDBWithRepos(t)
	now := time.Now().UTC()
	grants := newMemStandingGrants()
	o := New(nil, nil, repos.Runs,
		WithEvents(events),
		WithIdentitySecret([]byte("owner-attachment-test-secret")),
		WithStandingGrants(grants),
		WithClock(func() time.Time { return now }),
	)
	attached, err := o.AttachRun(ctx, AttachRunRequest{HarnessKind: "opencode", HarnessSession: "owner-attach-neg", ProcessID: os.Getpid(), WebConsoleSessionID: "wc-target"})
	if err != nil {
		t.Fatal(err)
	}

	put := func(id, subject, session string, expires time.Time) {
		t.Helper()
		if err := grants.Put(ctx, &domain.StandingGrant{
			ID: id, Subject: subject, SessionID: session, State: domain.StandingGrantApproved,
			ApprovedBy: subject, ApprovedAt: now, ExpiresAt: expires,
		}); err != nil {
			t.Fatal(err)
		}
	}
	put("foreign", "someone-else", "wc-other", now.Add(time.Hour))
	put("stale", "old-owner", "wc-target", now.Add(-time.Minute))

	verified, err := o.VerifyIdentityToken(ctx, attached.Token)
	if err != nil || verified == nil || !verified.Valid {
		t.Fatalf("verify failed: %+v err=%v", verified, err)
	}
	if verified.Claims.Subject != "" {
		t.Fatalf("foreign or stale grant attributed the run: %q", verified.Claims.Subject)
	}
}
