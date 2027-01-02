package updatelog

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type closedWindow struct{}

func (closedWindow) Write([]byte) (int, error) { return 0, errors.New("input/output error") }

func TestTheLastRunTellsHowItEnded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_HOME", "")
	if run, err := Last(home); run != nil || err != nil {
		t.Fatalf("before any run: %+v, %v", run, err)
	}
	for _, tc := range []struct {
		what string
		end  func(*Log)
		want Result
	}{
		{"install", func(l *Log) { l.End(true) }, Done},
		{"way back", func(l *Log) { l.End(false) }, Failed},
		{"install", func(*Log) {}, NotEnded},
	} {
		log := New(home)
		out := log.Both(closedWindow{})
		_, _ = fmt.Fprintln(out, "a look writes nothing")
		log.Begin(tc.what)
		log.Begin("something else")
		_, _ = fmt.Fprint(out, strings.Repeat("a long line\n", 4000), "the last word\n")
		tc.end(log)
		run, err := Last(home)
		if err != nil || run.Result != tc.want || !strings.HasPrefix(run.What, tc.what+", ") || !strings.Contains(run.Said, "the last word") || strings.Contains(run.Said, "a look") {
			t.Errorf("%s: %+v, %v", tc.what, run, err)
		}
	}
}

// A command whose output can't be written is counted as failed, so a closed
// window must look like one that is still there.
func TestAClosedWindowIsNoError(t *testing.T) {
	t.Setenv("VROOLI_HOME", "")
	if n, err := New(t.TempDir()).Both(closedWindow{}).Write([]byte("word")); n != 4 || err != nil {
		t.Errorf("wrote %d, %v", n, err)
	}
}
