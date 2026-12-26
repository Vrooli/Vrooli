package naming

import (
	"strings"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// UnnamedTask is what a task is called that nobody gave a name.
const UnnamedTask = "A task"

// Task is what to call a task. System Monitor calls one that nobody named by
// its command, cut short with three dots. A command can hold a password, so it
// comes back by itself and never as the title.
func Task(spec *tasksv1.TaskSpec) (title, command string) {
	title = spec.GetTitle()
	whole := strings.TrimSpace(strings.Join(spec.GetCommand().GetArgv(), " "))
	start, cut := strings.CutSuffix(title, "...")
	if title != "" && (title == whole || cut && strings.HasPrefix(whole, start)) {
		return UnnamedTask, title
	}
	return title, ""
}
