package shops

import (
	releases "deployment-manager/internal/releases"
	"errors"
	"testing"
)

func TestTrialCanReconcileLostReplyWithoutChangingPublicVersion(t *testing.T) {
	l := testLedger(t)
	ctx := t.Context()
	if _, err := l.DB.ExecContext(ctx, releases.Schema()); err != nil {
		t.Fatal(err)
	}
	public := Request{Key: "public", Action: "observe", App: "hidden", Shop: "website", Profile: "profile", Version: "1", Platform: "linux", Channel: "stable", Digest: "first"}
	if _, err := l.Call(ctx, public, &testAdapter{state: "open"}); err != nil {
		t.Fatal(err)
	}
	trial := public
	trial.Key = "trial"
	trial.Audience = "first_ten"
	trial.Version = "2"
	trial.Action = "open"
	trial.Digest = "next"
	trial.Predecessor = 7
	trial.ApprovalID = "approval"
	owner := &testAdapter{state: "waiting"}
	if _, err := l.Call(ctx, trial, owner); err != nil {
		t.Fatal(err)
	}
	decision, err := l.AuthorizedOpen(ctx, trial.Key, trial.Profile, trial.App, trial.Platform, trial.Version, trial.Digest, trial.Channel, trial.ApprovalID)
	if err != nil || decision.Audience != "first_ten" {
		t.Fatal(decision, err)
	}
	if err := l.BindTrial(ctx, trial.Key, 57); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		app, profile string
		want         bool
	}{{"hidden", "profile", true}, {"hidden", "other", false}, {"other", "profile", false}} {
		if got, err := l.HasTrial(ctx, tc.app, tc.profile); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	if err := l.BindTrial(ctx, trial.Key, 58); err == nil {
		t.Fatal("trial artifact changed")
	}
	if err := l.ConfirmTrial(ctx, "hidden", "profile", "2", 7, 56, "testing"); err != nil {
		t.Fatal(err)
	}
	stop := trial
	stop.Key = "stop"
	stop.Action = "halt"
	stop.TrialArtifact = 57
	if _, err := l.Call(ctx, stop, owner); !errors.Is(err, ErrUnresolved) {
		t.Fatalf("unrelated artifact settled the trial: %v", err)
	}
	if err := l.ConfirmTrial(ctx, "hidden", "profile", "2", 7, 57, "testing"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AuthorizedOpen(ctx, trial.Key, trial.Profile, trial.App, trial.Platform, trial.Version, trial.Digest, trial.Channel, trial.ApprovalID); err == nil {
		t.Fatal("settled decision remained executable")
	}
	if receipt, err := l.Call(ctx, trial, owner); err != nil || receipt.State != "small_test" || owner.calls != 1 {
		t.Fatal(receipt, err, owner.calls)
	}
	if _, err := l.Call(ctx, stop, &testAdapter{state: "halted"}); err != nil {
		t.Fatal(err)
	}
	current, err := l.Latest(ctx, public.App, public.Shop, public.Platform, public.Channel, public.Profile)
	if err != nil || current == nil || current.State != "open" || current.Version != "1" {
		t.Fatal("trial touched the public channel", current, err)
	}
}

func TestTrialRetryRequiresProofOfFailureBeforeHandoff(t *testing.T) {
	for _, tc := range []struct {
		name, operation, release, profile string
		bound, retry                      bool
	}{
		{"failed before handoff", "failed", "failed", "p", false, true},
		{"website reply lost", "failed", "failed", "p", true, false},
		{"worker still running", "running", "failed", "p", false, false},
		{"inconsistent release", "failed", "publishing", "p", false, false},
		{"other profile", "failed", "failed", "other", false, false},
		{"outcome unknown", "ambiguous", "ambiguous", "p", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			l := testLedger(t)
			if _, err := l.DB.ExecContext(ctx, releases.Schema()); err != nil {
				t.Fatal(err)
			}
			q := Request{Key: "original", Action: "open", App: "demo", Shop: "linux", Profile: "p", Platform: "linux", Channel: "stable", Audience: "first_ten", Version: "2", ApprovalID: "review"}
			owner := &testAdapter{state: "waiting"}
			if _, err := l.Call(ctx, q, owner); err != nil {
				t.Fatal(err)
			}
			if tc.bound {
				if err := l.BindTrial(ctx, q.Key, 42); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := l.DB.ExecContext(ctx, `INSERT INTO releases(id,profile_id,git_commit_hash,idempotency_key,readiness_review_key,release_version,status) VALUES('r',?,'commit','original','review','2',?)`, tc.profile, tc.release); err != nil {
				t.Fatal(err)
			}
			if _, err := l.DB.ExecContext(ctx, `INSERT INTO release_operations(id,release_id,profile_id,idempotency_key,status) VALUES('op','r',?,'original',?)`, tc.profile, tc.operation); err != nil {
				t.Fatal(err)
			}
			next := q
			next.Key = "retry"
			_, err := l.Call(ctx, next, owner)
			if !tc.retry {
				if !errors.Is(err, ErrUnresolved) || owner.calls != 1 {
					t.Fatal(err, owner.calls)
				}
				return
			}
			if err != nil || owner.calls != 2 {
				t.Fatal(err, owner.calls)
			}
			if err := l.BindTrial(ctx, q.Key, 44); err == nil {
				t.Fatal("old worker can still contact website")
			}
			if receipt, err := l.Call(ctx, q, owner); err != nil || receipt.State != "refused" || owner.calls != 2 {
				t.Fatal(receipt, err, owner.calls)
			}
		})
	}
}
