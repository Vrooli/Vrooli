package runtimehandlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
)

// openTasks is a variable for tests.
var openTasks = runtimeapp.OpenTasks

// taskWindow is how long from now no task may start.
const taskWindow = time.Hour

// noTaskOpen refuses while a task of the queue runs or may start. The queue of
// an older version forgets the result of a task that runs while its supervisor
// is exchanged, and runs it a second time. A queue that can't be read is up to
// a person: a broken version must never be a reason to keep it.
func noTaskOpen(ctx context.Context, home string, goOnAnyway func(why string) bool) error {
	tasks, err := openTasks(ctx, home, time.Now().Add(taskWindow))
	if err != nil {
		why := fmt.Sprintf("Vrooli's task queue can't be read: %v\nIf a task is running, it may run twice or lose its result.\n", err)
		if goOnAnyway(why) {
			return nil
		}
		return errors.New(why + "Nothing was changed.")
	}
	if len(tasks) == 0 {
		return nil
	}
	end, putOff := taskCommands(ctx, home)
	var text strings.Builder
	text.WriteString("Tasks are open in Vrooli's queue. One that runs now could run twice or lose its result. Nothing was changed.\n")
	for _, task := range tasks {
		if task.Running {
			fmt.Fprintf(&text, "  %s (%s) is running. Wait for its end, or end it: %s\n", task.ID, task.Owner, fmt.Sprintf(end, task.ID))
			continue
		}
		when := "at any moment"
		if task.NotBefore.After(time.Now()) {
			when = "after " + task.NotBefore.Local().Format("15:04")
		}
		fmt.Fprintf(&text, "  %s (%s) may start %s. Put it off: %s\n", task.ID, task.Owner, when, fmt.Sprintf(putOff, task.ID))
	}
	return errors.New(strings.TrimSuffix(text.String(), "\n"))
}

// taskCommands are the installed vrooli's words, because that is the one a
// person types. The one from before this queue has others.
func taskCommands(ctx context.Context, home string) (end, putOff string) {
	program, err := installedProgram(home)
	if err == nil {
		err = runInstalled(ctx, program, home, nil, io.Discard, io.Discard, "capacity", "job-cancel", "--help")
	}
	if err != nil {
		return "vrooli capacity queue cancel %s", "vrooli capacity queue reschedule %s --after 4h"
	}
	return "vrooli capacity job-cancel %s", "vrooli capacity job-reschedule %s --at 4h"
}
