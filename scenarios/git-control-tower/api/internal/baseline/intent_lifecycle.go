package baseline

import (
	"fmt"

	diffflow "git-control-tower/internal/baseline/diffintent/flow/generated"
	snapshotflow "git-control-tower/internal/baseline/snapshotintent/flow/generated"
)

// TransitionSnapshotIntent is the pure production owner for durable
// snapshot-intent status. An empty current value means no row exists yet.
func TransitionSnapshotIntent(current string, event snapshotflow.Event) (string, error) {
	from := snapshotflow.Status(current)
	if current == "" {
		from = snapshotflow.SnapshotIntentLifecycleAbsent
	}
	to, err := snapshotflow.TransitionSnapshotIntentLifecycleStatus(from, event)
	if err != nil {
		return current, err
	}
	return string(to), nil
}

func transitionSnapshotIntentStatus(current, next string) (string, error) {
	from := snapshotflow.Status(current)
	if current == "" {
		from = snapshotflow.SnapshotIntentLifecycleAbsent
	}
	var event snapshotflow.Event
	switch next {
	case "pending":
		event = snapshotflow.SnapshotIntentLifecycleBegin
	case "ready":
		event = snapshotflow.SnapshotIntentLifecycleSettleReady
		if from == snapshotflow.SnapshotIntentLifecycleAbsent {
			event = snapshotflow.SnapshotIntentLifecycleRestoreReady
		}
	case "failed":
		event = snapshotflow.SnapshotIntentLifecycleSettleFailed
		if from == snapshotflow.SnapshotIntentLifecycleAbsent {
			event = snapshotflow.SnapshotIntentLifecycleRestoreFailed
		}
	default:
		return current, fmt.Errorf("unknown snapshot intent status %q", next)
	}
	return TransitionSnapshotIntent(current, event)
}

// TransitionDiffIntentStatus is the pure production owner for durable
// diff-intent status. Test Genie owns child execution; this graph only records
// GCT's admission and terminal comparison projection.
func TransitionDiffIntent(current string, event diffflow.Event) (string, error) {
	from := diffflow.Status(current)
	if current == "" {
		from = diffflow.DiffIntentLifecycleAbsent
	}
	to, err := diffflow.TransitionDiffIntentLifecycleStatus(from, event)
	if err != nil {
		return current, err
	}
	return string(to), nil
}

func transitionDiffIntentStatus(current, next string) (string, error) {
	from := diffflow.Status(current)
	if current == "" {
		from = diffflow.DiffIntentLifecycleAbsent
	}
	var event diffflow.Event
	switch next {
	case "pending":
		event = diffflow.DiffIntentLifecycleBegin
	case "ready":
		event = diffflow.DiffIntentLifecycleSettleReady
		if from == diffflow.DiffIntentLifecycleAbsent {
			event = diffflow.DiffIntentLifecycleRestoreReady
		}
	case "failed":
		event = diffflow.DiffIntentLifecycleSettleFailed
		if from == diffflow.DiffIntentLifecycleAbsent {
			event = diffflow.DiffIntentLifecycleRestoreFailed
		}
	default:
		return current, fmt.Errorf("unknown diff intent status %q", next)
	}
	return TransitionDiffIntent(current, event)
}
