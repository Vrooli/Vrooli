package baseline

import (
	"testing"

	membergenerated "git-control-tower/internal/baseline/collectionmember/flow/generated"
	diffgenerated "git-control-tower/internal/baseline/diffintent/flow/generated"
	snapshotgenerated "git-control-tower/internal/baseline/snapshotintent/flow/generated"
)

// These replays exercise the exact pure transition owners called before
// durable status writes. Child execution and verdict production stay external.
func TestSnapshotIntentLifecycleProductionReplay(t *testing.T) {
	snapshotgenerated.RunReplay(t, func(state snapshotgenerated.Status, event snapshotgenerated.Event) (snapshotgenerated.Status, error) {
		return productionSnapshotIntentTransition(state, event)
	})
}

func productionSnapshotIntentTransition(state snapshotgenerated.Status, event snapshotgenerated.Event) (snapshotgenerated.Status, error) {
	current := string(state)
	if state == snapshotgenerated.SnapshotIntentLifecycleAbsent {
		current = ""
	}
	next, err := TransitionSnapshotIntent(current, event)
	if next == "" {
		return snapshotgenerated.SnapshotIntentLifecycleAbsent, err
	}
	return snapshotgenerated.Status(next), err
}

func TestDiffIntentLifecycleProductionReplay(t *testing.T) {
	diffgenerated.RunReplay(t, func(state diffgenerated.Status, event diffgenerated.Event) (diffgenerated.Status, error) {
		return productionDiffIntentTransition(state, event)
	})
}

func productionDiffIntentTransition(state diffgenerated.Status, event diffgenerated.Event) (diffgenerated.Status, error) {
	current := string(state)
	if state == diffgenerated.DiffIntentLifecycleAbsent {
		current = ""
	}
	next, err := TransitionDiffIntent(current, event)
	if next == "" {
		return diffgenerated.DiffIntentLifecycleAbsent, err
	}
	return diffgenerated.Status(next), err
}

func TestCollectionMemberCaptureLifecycleProductionReplay(t *testing.T) {
	membergenerated.RunReplay(t, func(state membergenerated.Status, event membergenerated.Event) (membergenerated.Status, error) {
		got, err := TransitionCollectionMemberCapture(CollectionMemberStatus(state), event)
		return membergenerated.Status(got), err
	})
}

func TestIntentAndCollectionMemberOwnersRejectReopen(t *testing.T) {
	if got, err := transitionSnapshotIntentStatus("ready", "pending"); err == nil || got != "ready" {
		t.Fatalf("snapshot ready -> pending = %q, %v; want unchanged rejection", got, err)
	}
	if got, err := transitionDiffIntentStatus("failed", "ready"); err == nil || got != "failed" {
		t.Fatalf("diff failed -> ready = %q, %v; want unchanged rejection", got, err)
	}
	if got, err := transitionCollectionMemberStatus(CollectionMemberFailed, CollectionMemberReady); err == nil || got != CollectionMemberFailed {
		t.Fatalf("member failed -> ready = %q, %v; want unchanged rejection", got, err)
	}
}
