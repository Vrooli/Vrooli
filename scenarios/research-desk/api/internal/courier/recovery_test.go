package courier

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A pass with no Events route leaves the source item intact. A fresh courier
// must discover it and deliver the same subject once the route returns.
func TestPendingNeedsYouRetriesAfterRouteAndCourierRestart(t *testing.T) {
	r := newRig(t, "desk")
	r.hub.sendErr = errors.New("vrooli-events is not reachable, so nothing can be sent: offline")

	failed := r.pass(t)
	key := AskPrefix + commission + "/AV4"
	step := r.step(failed, key)
	if step.Done || !strings.Contains(step.Why, "vrooli-events is not reachable") || r.hub.open(key) != 0 {
		t.Fatalf("offline pass must preserve the item and explain the missed route: step=%+v open=%d", step, r.hub.open(key))
	}

	r.hub.sendErr = nil
	restarted := &Courier{Reader: r.courier.Reader, Writer: r.courier.Writer, Hub: r.hub, Clock: r.clock, Logger: r.courier.Logger}
	plan, err := restarted.Pass(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	step = r.step(plan, key)
	if !step.Done || step.Action != ActAsk || r.hub.open(key) != 1 {
		t.Fatalf("restarted courier must deliver the still-pending item: step=%+v open=%d", step, r.hub.open(key))
	}
	if got := len(r.hub.raised); got != 1 {
		t.Fatalf("recovery must publish one ask, got %d", got)
	}

	ref := r.hub.asks[key].RequesterRef
	plan, err = restarted.Pass(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := len(r.hub.raised); got != 1 || r.hub.open(key) != 1 || r.hub.asks[key].RequesterRef != ref {
		t.Fatalf("a repeated pass must keep one current ask with the same request identity: raised=%d open=%d ref=%q want=%q", got, r.hub.open(key), r.hub.asks[key].RequesterRef, ref)
	}
}
