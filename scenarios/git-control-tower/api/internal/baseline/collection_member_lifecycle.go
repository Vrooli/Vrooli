package baseline

import (
	"fmt"

	memberflow "git-control-tower/internal/baseline/collectionmember/flow/generated"
)

// TransitionCollectionMemberCapture is the pure production owner for persisted
// collection capture coverage. The child run and its verdict remain owned by
// Test Genie; this transition records only GCT's member evidence standing.
func TransitionCollectionMemberCapture(current CollectionMemberStatus, event memberflow.Event) (CollectionMemberStatus, error) {
	from := memberflow.Status(current)
	to, err := memberflow.TransitionCollectionMemberCaptureStatus(from, event)
	if err != nil {
		return current, err
	}
	return CollectionMemberStatus(to), nil
}

func transitionCollectionMemberStatus(current, next CollectionMemberStatus) (CollectionMemberStatus, error) {
	event := memberflow.Event("")
	switch next {
	case CollectionMemberPending:
		if current != CollectionMemberPending {
			return current, fmt.Errorf("collection member cannot reopen from %q to pending", current)
		}
		event = memberflow.CollectionMemberCaptureCaptureStarted
	case CollectionMemberReady:
		event = memberflow.CollectionMemberCaptureCaptureReady
	case CollectionMemberFailed:
		event = memberflow.CollectionMemberCaptureCaptureFailed
	case CollectionMemberSkipped:
		event = memberflow.CollectionMemberCaptureMarkSkipped
	case CollectionMemberStale:
		event = memberflow.CollectionMemberCaptureMarkStale
	default:
		return current, fmt.Errorf("unknown collection member status %q", next)
	}
	return TransitionCollectionMemberCapture(current, event)
}
