package components

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

func entry(label string, running bool, position int32, yours bool) *componenttestsv1.ComponentTestQueueEntry {
	return &componenttestsv1.ComponentTestQueueEntry{Label: label, Running: running, Position: position, Yours: yours}
}

func TestDescribePlaceNamesThePositionOfTheCallersOwnRun(t *testing.T) {
	read := func(entries ...*componenttestsv1.ComponentTestQueueEntry) func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
		return func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
			return &componenttestsv1.GetComponentTestQueueResponse{Limit: 2, Entries: entries}, nil
		}
	}
	ctx := context.Background()
	if got := describePlace(ctx, read(entry("a@1", true, 0, false), entry("b@1", true, 0, false), entry("c@1", false, 1, false), entry("me@1", false, 2, true))); got != "component test queue: position 2 of 2 waiting (2 of 2 slots busy)" {
		t.Fatalf("waiting: %q", got)
	}
	if got := describePlace(ctx, read(entry("me@1", true, 0, true))); got != placeRunning {
		t.Fatalf("running: %q", got)
	}
	if got := describePlace(ctx, read(entry("other@1", true, 0, false))); got != "" {
		t.Fatalf("nothing of the caller's yet should be silent: %q", got)
	}
	// A publish proves two versions; the furthest along is the one reported.
	if got := describePlace(ctx, read(entry("me@1.1.0-draft.1", false, 1, true), entry("me@1.1.0", true, 0, true))); got != placeRunning {
		t.Fatalf("two entries: %q", got)
	}
}

func TestPublishQueueNamesBothBrowserRuns(t *testing.T) {
	for _, version := range []string{"1.1.0-draft.1", "1.1.0"} {
		label := "rcl:Button@" + version
		read := func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
			return &componenttestsv1.GetComponentTestQueueResponse{Limit: 2, Entries: []*componenttestsv1.ComponentTestQueueEntry{entry(label, true, 0, true)}}, nil
		}
		if got, want := describeQueuePlace(context.Background(), read, true), "Publishing: browser checks running for "+label+"."; got != want {
			t.Fatalf("running: %q, want %q", got, want)
		}
	}
}

// The line is written when the place changes, stays silent while it does not,
// and a run that starts at once says nothing at all.
func TestWatchQueuePrintsOnlyChangesAndStaysQuietWhenItStartsAtOnce(t *testing.T) {
	script := func(places ...*componenttestsv1.ComponentTestQueueEntry) (func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error), func() int) {
		var mu sync.Mutex
		calls := 0
		return func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
				mu.Lock()
				defer mu.Unlock()
				place := places[min(calls, len(places)-1)]
				calls++
				return &componenttestsv1.GetComponentTestQueueResponse{Limit: 1, Entries: []*componenttestsv1.ComponentTestQueueEntry{place}}, nil
			}, func() int {
				mu.Lock()
				defer mu.Unlock()
				return calls
			}
	}
	waitFor := func(calls func() int, n int) {
		for deadline := time.Now().Add(2 * time.Second); calls() < n; {
			if time.Now().After(deadline) {
				t.Fatalf("poller made %d of %d calls", calls(), n)
			}
			time.Sleep(time.Millisecond)
		}
	}

	var out bytes.Buffer
	read, calls := script(entry("me@1", false, 2, true), entry("me@1", false, 2, true), entry("me@1", false, 1, true), entry("me@1", true, 0, true))
	stop := watchQueue(read, &out, time.Millisecond)
	waitFor(calls, 5)
	stop()
	want := "component test queue: position 2 of 1 waiting (0 of 1 slots busy)\n" +
		"component test queue: position 1 of 1 waiting (0 of 1 slots busy)\n" +
		placeRunning + "\n"
	if out.String() != want {
		t.Fatalf("output:\n%s\nwant:\n%s", out.String(), want)
	}

	out.Reset()
	read, calls = script(entry("me@1", true, 0, true))
	stop = watchQueue(read, &out, time.Millisecond)
	waitFor(calls, 3)
	stop()
	if out.Len() != 0 {
		t.Fatalf("a run that starts at once printed %q", out.String())
	}
}
