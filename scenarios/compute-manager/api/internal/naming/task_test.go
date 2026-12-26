package naming

import (
	"strings"
	"testing"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// A command may hold a password, and a title is kept and shown to more people.
func TestATaskIsNeverCalledByItsCommand(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	long := []string{"backup", "--password", "swordfish", "--to", strings.Repeat("far", 30)}
	for name, c := range map[string]struct {
		title string
		argv  []string
		want  string
		typed bool
	}{
		"named by a person":           {"Nightly backup", long, "Nightly backup", false},
		"named after a short command": {"backup --password swordfish", long[:3], UnnamedTask, true},
		"named after a long command":  {strings.Join(long, " ")[:57] + "...", long, UnnamedTask, true},
		"a name that ends in dots":    {"Wait for it...", long, "Wait for it...", false},
		"a kind of task, not typed":   {"Render", nil, "Render", false},
		"no title and nothing typed":  {"", nil, "", false},
	} {
		title, command := Task(&tasksv1.TaskSpec{Title: c.title, Command: &tasksv1.Command{Argv: c.argv}})
		if title != c.want || (command != "") != c.typed || c.typed && command != c.title {
			t.Errorf("%s: %q, typed %q", name, title, command)
		}
	}
}
