// Package updatelog keeps what the last install or way back said, for a person
// whose window closed while it went on.
package updatelog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
)

const (
	begun  = "Begun: "
	ended  = "Ended: "
	worked = "done, "
	failed = "with a problem, "
	// tail is how much of the end is read to find out how it ended.
	tail = 16 << 10
)

// Log writes one run. Until Begin it writes nothing.
type Log struct {
	home string
	file *os.File
}

func New(home string) *Log { return &Log{home: home} }

// Path is where the last run is kept.
func Path(home string) (string, error) {
	logs, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyLogs)
	return filepath.Join(logs, "vrooli-update.log"), err
}

// Begin keeps this run instead of the last one. A look or a refusal doesn't get
// this far. Without the file the run goes on.
func (l *Log) Begin(what string) {
	if l.file != nil {
		return
	}
	path, err := Path(l.home)
	if err != nil {
		return
	}
	if _, err := config.EnsureOwnedDir(filepath.Dir(path)); err != nil {
		return
	}
	if l.file, err = os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err != nil {
		l.file = nil
		return
	}
	_, _ = fmt.Fprintf(l.file, "%s%s, %s\n", begun, what, time.Now().Format(time.RFC3339))
}

// End says how it ended.
func (l *Log) End(ok bool) {
	if l.file == nil {
		return
	}
	how := failed
	if ok {
		how = worked
	}
	_, _ = fmt.Fprintf(l.file, "%s%s%s\n", ended, how, time.Now().Format(time.RFC3339))
	_ = l.file.Close()
	l.file = nil
}

// SayWhere tells the person at the window about the file.
func (l *Log) SayWhere(out io.Writer) {
	if l.file != nil {
		_, _ = fmt.Fprintln(out, "  If this window closes, it goes on. To see what happened: vrooli runtime update status")
	}
}

// Both writes to a window and to the log. A window that is gone is no error,
// because what was begun has to be finished.
func (l *Log) Both(window io.Writer) io.Writer { return both{window: window, log: l} }

type both struct {
	window io.Writer
	log    *Log
}

func (b both) Write(text []byte) (int, error) {
	if b.log.file != nil {
		_, _ = b.log.file.Write(text)
	}
	_, _ = b.window.Write(text)
	return len(text), nil
}

// Result is how the last run ended.
type Result string

const (
	Done   Result = "done"
	Failed Result = "failed"
	// NotEnded is a run that goes on now, or was broken off.
	NotEnded Result = "not_ended"
)

// Run is the last run.
type Run struct {
	What   string `json:"what"` // "install, <time>" or "way back, <time>"
	Result Result `json:"result"`
	Said   string `json:"said"` // its last lines
	Log    string `json:"log"`
}

// Last is nil when there was no run yet.
func Last(home string) (*Run, error) {
	path, err := Path(home)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path) // #nosec G304 -- the one file above.
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	head := make([]byte, 256)
	n, err := file.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	first, _, _ := strings.Cut(string(head[:n]), "\n")
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	end, err := io.ReadAll(io.NewSectionReader(file, max(0, info.Size()-tail), tail))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(end)), "\n")
	run := &Run{What: strings.TrimPrefix(first, begun), Result: NotEnded, Log: path}
	switch last := lines[len(lines)-1]; {
	case strings.HasPrefix(last, ended+worked):
		run.Result = Done
	case strings.HasPrefix(last, ended+failed):
		run.Result = Failed
	}
	run.Said = strings.Join(lines[max(0, len(lines)-8):], "\n")
	return run, nil
}
