package domains

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

var (
	watchIdleTimeout    = 45 * time.Second
	watchReconnectLimit = 3
	watchRetryDelay     = 500 * time.Millisecond
)

var (
	errWatchTerminal   = errors.New("job terminal")
	errWatchResnapshot = errors.New("stream resnapshot")
)

type trainingStream func(context.Context, string, io.Writer) error

func (o trainingOptions) output() io.Writer {
	if o.out != nil {
		return o.out
	}
	return os.Stdout
}

func (o trainingOptions) initialCursor() string {
	if o.fromEvent <= 0 && o.fromProgress <= 0 {
		return ""
	}
	events, progress := max(o.fromEvent, 0), max(o.fromProgress, 0)
	return fmt.Sprintf("%d.%d", events, progress)
}

func parseWatchCursor(value string) (int, int, bool) {
	if value == "" {
		return 0, 0, true
	}
	var events, progress int
	if n, _ := fmt.Sscanf(value, "%d.%d", &events, &progress); n != 2 || events < 0 || progress < 0 {
		return 0, 0, false
	}
	if fmt.Sprintf("%d.%d", events, progress) != value {
		return 0, 0, false
	}
	return events, progress, true
}

func (o trainingOptions) eventStream(core *cliapp.ScenarioApp, id string) trainingStream {
	return func(ctx context.Context, cursor string, out io.Writer) error {
		if core == nil || core.APIClient == nil {
			return errors.New("live event stream unavailable")
		}
		path := core.APIPath("/models/jobs/" + id + "/events")
		if cursor != "" {
			path += "?cursor=" + url.QueryEscape(cursor)
		}
		_, err := core.APIClient.WithoutTimeout().DownloadTo(ctx, path, out)
		return err
	}
}

func jobState(data []byte) (string, error) {
	var job struct {
		State string `json:"state"`
	}
	if json.Unmarshal(data, &job) != nil {
		return "", errors.New("invalid job status")
	}
	return job.State, nil
}

func jobFailedState(state string) bool {
	switch state {
	case "cancelled", "failed", "rejected", "interrupted":
		return true
	default:
		return false
	}
}

func jobFinished(data []byte, out io.Writer) (bool, error) {
	state, err := jobState(data)
	if err != nil {
		return true, err
	}
	if jobFailedState(state) {
		return true, fmt.Errorf("job %s", state)
	}
	switch state {
	case "qualified", "exported", "evaluated":
		_, err := fmt.Fprintln(out, string(data))
		return true, err
	default:
		return false, nil
	}
}

func jobTimeout(id, cursor string) error {
	command := "prose-studio training watch " + id
	if events, progress, ok := parseWatchCursor(cursor); ok && (events > 0 || progress > 0) {
		command += fmt.Sprintf(" --from-event %d --from-progress %d", events, progress)
	}
	return fmt.Errorf("timeout. Continue with %s", command)
}

func (o trainingOptions) waitForJobUntil(data []byte, send trainingSend, end time.Time, out io.Writer, cursor string) error {
	var err error
	for {
		done, finishErr := jobFinished(data, out)
		if done {
			return finishErr
		}
		if time.Now().After(end) {
			return jobTimeout(strings.TrimPrefix(o.path, "/models/jobs/"), cursor)
		}
		time.Sleep(min(2*time.Second, time.Until(end)))
		data, err = send(o.method, o.path, nil, "")
		if err != nil {
			return err
		}
	}
}

type watchOutcome struct {
	terminal   bool
	resnapshot bool
	timeout    bool
}

func (o trainingOptions) watchOnce(stream trainingStream, sink *watchSink, deadline time.Time) watchOutcome {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	idleCtx, idleCancel := context.WithCancel(ctx)
	defer idleCancel()
	stop, done := make(chan struct{}), make(chan struct{})
	go cancelWhenIdle(idleCtx, idleCancel, stop, done, &sink.last)
	err := stream(idleCtx, sink.cursor, sink)
	close(stop)
	<-done
	if sink.terminal != "" {
		return watchOutcome{terminal: true}
	}
	if errors.Is(err, errWatchResnapshot) {
		return watchOutcome{resnapshot: true}
	}
	if !time.Now().Before(deadline) {
		return watchOutcome{timeout: true}
	}
	return watchOutcome{}
}

func cancelWhenIdle(ctx context.Context, cancel context.CancelFunc, stop <-chan struct{}, done chan<- struct{}, last *atomic.Int64) {
	defer close(done)
	interval := max(watchIdleTimeout/3, 10*time.Millisecond)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			if time.Since(time.Unix(0, last.Load())) >= watchIdleTimeout {
				cancel()
				return
			}
		}
	}
}

func (o trainingOptions) watchJob(core *cliapp.ScenarioApp, data []byte, send trainingSend) error {
	id := strings.TrimPrefix(o.path, "/models/jobs/")
	return o.watchWithStream(o.eventStream(core, id), data, send)
}

func (o trainingOptions) watchWithStream(stream trainingStream, data []byte, send trainingSend) error {
	deadline := time.Now().Add(o.wait)
	out := o.output()
	if done, err := jobFinished(data, out); done {
		return err
	}
	id := strings.TrimPrefix(o.path, "/models/jobs/")
	cursor := o.initialCursor()
	failures := 0
	for {
		if !time.Now().Before(deadline) {
			return jobTimeout(id, cursor)
		}
		next, done, err := o.watchStep(stream, send, out, id, cursor, deadline, &failures)
		cursor = next
		if done {
			return err
		}
	}
}

func (o trainingOptions) watchStep(stream trainingStream, send trainingSend, out io.Writer, id, cursor string, deadline time.Time, failures *int) (string, bool, error) {
	sink, err := newWatchSink(id, out, cursor)
	if err != nil {
		return cursor, true, err
	}
	outcome := o.watchOnce(stream, sink, deadline)
	cursor = sink.cursor
	if done, err := o.reconcileWatch(send, out, sink, outcome); done {
		return cursor, true, err
	}
	if outcome.resnapshot {
		return "0.0", false, nil
	}
	if outcome.timeout {
		return cursor, true, jobTimeout(id, cursor)
	}
	sink.noticeLost()
	if done, err := o.recoverAfterDisconnect(send, out, failures, sink.lines > 0); done {
		return cursor, true, err
	}
	if *failures >= watchReconnectLimit {
		return cursor, true, o.pollAfterDisconnect(send, out, deadline, cursor)
	}
	if !watchSleep(min(time.Duration(*failures)*watchRetryDelay, time.Until(deadline))) {
		return cursor, true, jobTimeout(id, cursor)
	}
	return cursor, false, nil
}

func (o trainingOptions) recoverAfterDisconnect(send trainingSend, out io.Writer, failures *int, progressed bool) (bool, error) {
	if progressed {
		*failures = 0
	}
	*failures = *failures + 1
	fresh, err := send("GET", o.path, nil, "")
	if err != nil {
		if *failures >= watchReconnectLimit {
			return true, err
		}
		return false, nil
	}
	return jobFinished(fresh, out)
}

func (o trainingOptions) reconcileWatch(send trainingSend, out io.Writer, sink *watchSink, outcome watchOutcome) (bool, error) {
	if !outcome.terminal {
		return false, nil
	}
	fresh, err := send("GET", o.path, nil, "")
	if err != nil {
		if jobFailedState(sink.terminal) {
			return true, fmt.Errorf("job %s", sink.terminal)
		}
		return true, err
	}
	return jobFinished(fresh, out)
}

func (o trainingOptions) pollAfterDisconnect(send trainingSend, out io.Writer, deadline time.Time, cursor string) error {
	fresh, err := send("GET", o.path, nil, "")
	if err != nil {
		return err
	}
	return o.waitForJobUntil(fresh, send, deadline, out, cursor)
}

func watchSleep(duration time.Duration) bool {
	if duration <= 0 {
		return false
	}
	time.Sleep(duration)
	return true
}
