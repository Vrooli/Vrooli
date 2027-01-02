//go:build rehearsal && linux

package rehearsal

import (
	"fmt"
	"strings"
	"sync"
)

// causes is the first thing that went wrong in each story. The programs' own
// words are long, so these are said again after everything else.
var causes struct {
	sync.Mutex
	of    map[string]string
	order []string
}

func (t *town) cause(text string) {
	causes.Lock()
	defer causes.Unlock()
	if _, known := causes.of[t.Name()]; known {
		return
	}
	if causes.of == nil {
		causes.of = map[string]string{}
	}
	causes.of[t.Name()] = strings.TrimSpace(text)
	causes.order = append(causes.order, t.Name())
}

func (t *town) Errorf(format string, args ...any) {
	t.Helper()
	t.cause(fmt.Sprintf(format, args...))
	t.T.Errorf(format, args...)
}

func (t *town) Error(args ...any) {
	t.Helper()
	t.cause(fmt.Sprintln(args...))
	t.T.Error(args...)
}

func (t *town) Fatalf(format string, args ...any) {
	t.Helper()
	t.cause(fmt.Sprintf(format, args...))
	t.T.Fatalf(format, args...)
}

func (t *town) Fatal(args ...any) {
	t.Helper()
	t.cause(fmt.Sprintln(args...))
	t.T.Fatal(args...)
}

// noted makes sure that a story never fails without a reason.
func (t *town) noted() {
	if t.Failed() {
		t.cause("it gave no reason, which is a fault of the rehearsal itself")
	}
}

func sayWhatFailed() {
	causes.Lock()
	defer causes.Unlock()
	for _, name := range causes.order {
		first, _, _ := strings.Cut(causes.of[name], "\n")
		fmt.Printf("failed: %s: %.300s\n", name, first)
	}
}
