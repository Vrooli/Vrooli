package firstjob

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Said is what a project's own tests printed.
type Said struct {
	ExitCode int
	Output   string
	TimedOut bool
}

// Checks is how many passed and failed. Failing names some of the failed ones,
// when the output tells.
type Checks struct {
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Failing []string `json:"failing,omitempty"`
	// Counted is false when only the end of the run is known, not the number.
	Counted bool `json:"counted"`
}

func (c Checks) all() int { return c.Passed + c.Failed }

var colours = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

// count reads the result. A run that ended badly has at least one failure, also
// when its output names none: nothing is called good that did not end well.
func (k toolkit) count(said Said) Checks {
	output := colours.ReplaceAllString(said.Output, "")
	var checks Checks
	if k.Events {
		checks = countEvents(output)
	} else {
		for _, pair := range k.Count {
			passed, sawPassed := sum(pair.Passed, output)
			failed, sawFailed := sum(pair.Failed, output)
			if sawPassed || sawFailed {
				checks = Checks{Passed: passed, Failed: failed, Counted: true}
				break
			}
		}
	}
	bad := said.ExitCode != 0 || said.TimedOut
	switch {
	case bad && checks.Failed == 0:
		checks.Failed, checks.Counted = 1, false
	case !bad && checks.all() == 0:
		checks.Passed, checks.Counted = 1, false
	}
	return checks
}

func sum(pattern, text string) (total int, found bool) {
	for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(match[1]); err == nil {
			total, found = total+number, true
		}
	}
	return total, found
}

type testEvent struct{ Action, Package, Test, Output string }

func events(output string) []testEvent {
	var list []testEvent
	for line := range strings.Lines(output) {
		var event testEvent
		if json.Unmarshal([]byte(line), &event) == nil && event.Action != "" {
			list = append(list, event)
		}
	}
	return list
}

// countEvents counts tests, and packages that did not even build. A test with
// parts is counted by its parts.
func countEvents(output string) Checks {
	type key struct{ pkg, test string }
	ended, parents, failedIn := map[key]string{}, map[key]bool{}, map[string]bool{}
	var order []key
	for _, event := range events(output) {
		if event.Action != "pass" && event.Action != "fail" {
			continue
		}
		at := key{event.Package, event.Test}
		if _, seen := ended[at]; !seen {
			order = append(order, at)
		}
		ended[at] = event.Action
		for name := event.Test; strings.Contains(name, "/"); {
			name = name[:strings.LastIndex(name, "/")]
			parents[key{event.Package, name}] = true
		}
		if event.Test != "" && event.Action == "fail" {
			failedIn[event.Package] = true
		}
	}
	var checks Checks
	for _, at := range order {
		switch {
		case at.test == "" && (ended[at] == "pass" || failedIn[at.pkg]):
		case at.test != "" && parents[at]:
		case ended[at] == "pass":
			checks.Passed++
		default:
			checks.Failed++
			name := at.test
			if name == "" {
				name = at.pkg
			}
			checks.Failing = append(checks.Failing, name)
		}
	}
	checks.Counted = checks.all() > 0
	slices.Sort(checks.Failing)
	return checks
}

// tail returns the end of the output in plain text, as an agent reads it best.
func (k toolkit) tail(said Said, limit int) string {
	output := colours.ReplaceAllString(said.Output, "")
	if k.Events {
		var plain strings.Builder
		for _, event := range events(output) {
			plain.WriteString(event.Output)
		}
		if plain.Len() > 0 {
			output = plain.String()
		}
	}
	output = strings.TrimSpace(output)
	if len(output) > limit {
		output = "..." + strings.ToValidUTF8(output[len(output)-limit:], "")
	}
	return output
}

func (k toolkit) shown() string {
	if k.Shown != "" {
		return k.Shown
	}
	return strings.Join(k.Command, " ")
}
