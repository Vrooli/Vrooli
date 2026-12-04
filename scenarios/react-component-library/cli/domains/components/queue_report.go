package components

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"connectrpc.com/connect"

	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

// queuePollInterval is how often an outstanding run asks where it stands.
const queuePollInterval = 2 * time.Second

// reportQueue tells the person waiting where their run stands in the API's
// browser queue, on stderr, until the returned function is called. The API owns
// the queue and the order; this only reads it, so the command needs no lock of
// its own and stays silent when it starts at once.
func (h *handlers) reportQueue(componentID, version string) (stop func()) {
	return watchQueue(h.queueReader(componentID, version), os.Stderr, queuePollInterval)
}

func (h *handlers) reportPublishQueue(componentID string) func() {
	return watchQueueWithMode(h.queueReader(componentID, ""), os.Stderr, queuePollInterval, true)
}

func (h *handlers) queueReader(componentID, version string) func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
	return func(ctx context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error) {
		resp, err := h.testClient.GetComponentTestQueue(ctx, connect.NewRequest(&componenttestsv1.GetComponentTestQueueRequest{ComponentId: componentID, Version: version}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
}

// watchQueue polls read every interval and writes a line whenever the caller's
// place changes. A read that fails is skipped: the queue is a courtesy, and the
// run it describes reports its own errors.
func watchQueue(read func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error), out io.Writer, interval time.Duration) (stop func()) {
	return watchQueueWithMode(read, out, interval, false)
}

func watchQueueWithMode(read func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error), out io.Writer, interval time.Duration, publish bool) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var last string
		waited := false
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if line := describeQueuePlace(ctx, read, publish); line != "" && line != last {
				if line == placeRunning && !waited {
					last = line
				} else {
					waited = waited || line != placeRunning
					last = line
					fmt.Fprintln(out, line)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

const placeRunning = "component test queue: running now"

// describePlace is the one line for the caller's place, or "" when the queue
// cannot be read or holds nothing of theirs yet.
func describePlace(ctx context.Context, read func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error)) string {
	return describeQueuePlace(ctx, read, false)
}

func describeQueuePlace(ctx context.Context, read func(context.Context) (*componenttestsv1.GetComponentTestQueueResponse, error), publish bool) string {
	queue, err := read(ctx)
	if err != nil || queue == nil {
		return ""
	}
	running, waiting := 0, 0
	var mine *componenttestsv1.ComponentTestQueueEntry
	for _, entry := range queue.GetEntries() {
		if entry.GetRunning() {
			running++
		} else {
			waiting++
		}
		if entry.GetYours() && (mine == nil || !mine.GetRunning() && entry.GetRunning()) {
			mine = entry
		}
	}
	switch {
	case mine == nil:
		return ""
	case mine.GetRunning():
		if publish {
			return fmt.Sprintf("Publishing: browser checks running for %s.", mine.GetLabel())
		}
		return placeRunning
	default:
		return fmt.Sprintf("component test queue: position %d of %d waiting (%d of %d slots busy)", mine.GetPosition(), waiting, running, queue.GetLimit())
	}
}
