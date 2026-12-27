package setup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type commands struct {
	Name     string     `json:"name"`
	Groups   []commands `json:"groups"`
	Commands []struct {
		Name       string `json:"name"`
		Governance struct {
			RunEligible          bool  `json:"run_eligible"`
			RequiresConfirmation *bool `json:"requires_confirmation"`
		} `json:"governance"`
	} `json:"commands"`
}

// alone lists the commands that an app lets run without a person.
func (c commands) alone(before string) (list []string) {
	for _, command := range c.Commands {
		if command.Governance.RunEligible && (command.Governance.RequiresConfirmation == nil || !*command.Governance.RequiresConfirmation) {
			list = append(list, strings.TrimSpace(before+" "+command.Name))
		}
	}
	for _, group := range c.Groups {
		list = append(list, group.alone(strings.TrimSpace(before+" "+group.Name))...)
	}
	return list
}

// The clock refuses a command that waits for a person. Then a rule or a job that
// repeats could be chosen on the screen and never be set.
func TestTheClockMayRunWhatWePutOnIt(t *testing.T) {
	read := func(path string, into any) {
		t.Helper()
		raw, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	var repeats struct {
		App     string   `json:"clock_app"`
		Command []string `json:"clock_command"`
	}
	read("../firstjob/jobs.json", &repeats)
	ours := []Job{{ID: "a job that repeats", App: repeats.App, Command: repeats.Command}}
	for _, words := range data.Rules {
		if words.Job != nil {
			ours = append(ours, *words.Job)
		}
	}
	if len(ours) < 2 {
		t.Fatal("no rule uses the clock")
	}
	for _, job := range ours {
		var known commands
		read("../../../../"+job.App+"/cli/manifest.json", &known)
		if command := strings.Join(job.Command, " "); !slices.Contains(known.alone(""), command) {
			t.Errorf("%s: the clock may not run %s %s", job.ID, job.App, command)
		}
	}
}
