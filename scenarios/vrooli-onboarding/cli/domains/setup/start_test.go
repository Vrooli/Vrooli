package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"vrooli-onboarding/cli/domains/library"
	"vrooli-onboarding/cli/internal/testlibrary"
)

// computer answers like a small one: two wishes it can do, and one it cannot.
type computer struct {
	t *testing.T
	// unfinished is a change that was started before.
	unfinished bool
	// moves is how often a yes comes too late.
	moves int
	// blocked and failing name an app that cannot be added, or does not start.
	blocked, failing string
	starting         int
	// broken is why the first app does not open.
	broken string

	plans int
	looks int
	said  []string
}

func (c *computer) answer(method, body string) (int, string) {
	c.said = append(c.said, method+" "+body)
	switch method {
	case "GetSetup":
		standing := "SETUP_STANDING_NEW"
		if c.unfinished {
			standing = "SETUP_STANDING_INTERRUPTED"
		}
		return 200, `{"standing":"` + standing + `","paragraph":[{"text":"New versions come "},{"ruleId":"updates"},{"text":"."}],"rules":[{"id":"updates","label":"at night"}],
			"findings":[{"label":"Memory","detail":"16 GB","known":true},{"label":"Graphics","detail":"Nobody could look."}]}`
	case "ListWants":
		return 200, `{"wants":[{"id":"talk","sentence":"Type by talking","appId":"audio","appName":"Audio","available":true},
			{"id":"dinner","sentence":"Plan dinners","appId":"dinner","appName":"Dinner","available":true},
			{"id":"email","sentence":"Draft my email","whyNot":"The app is not here."}]}`
	case "PlanSetup":
		c.plans++
		if c.blocked != "" && strings.Contains(body, c.blocked) {
			return 200, `{"planId":"none","blockers":["It needs 64 GB of memory."]}`
		}
		return 200, fmt.Sprintf(`{"planId":"plan-%d","planDigest":"digest-%d","changes":[{"id":"a","sentence":"Audio is added and stays on."},{"id":"b","sentence":"Records is added.","downloadBytes":"1048576"}],"warnings":["It listens when you ask."]}`, c.plans, c.plans)
	case "ApplyChange":
		if c.moves > 0 {
			c.moves--
			return 409, `{"code":"aborted","message":"something changed since you were asked"}`
		}
		return 200, `{"changeId":"change-1"}`
	case "ListChanges":
		return 200, fmt.Sprintf(`{"changes":[{"changeId":"change-1","sentence":"Audio is added.","finished":%t}]}`, !c.unfinished)
	case "GetChange":
		c.looks++
		first, second, finished := "WORKING", "WAITING", false
		if c.looks > 1 {
			first, second, finished = "DONE", "DONE", true
			if c.failing != "" {
				first, second = "FAILED", "BLOCKED"
			}
		}
		return 200, fmt.Sprintf(`{"changeId":"change-1","finished":%t,"steps":[
			{"change":{"id":"b","kind":"CHANGE_KIND_INSTALL_PART","subjectId":"records","subjectName":"Records","broughtAlong":true},"state":"STEP_STATE_%s","error":"%s"},
			{"change":{"id":"a","kind":"CHANGE_KIND_ADD_APP","subjectId":"audio","subjectName":"Audio"},"state":"STEP_STATE_%s"}]}`, finished, first, c.failing, second)
	case "OpenApp":
		if strings.Contains(body, thisApp) {
			return 200, `{"state":"APP_STATE_ON","url":"http://cepheus.test/"}`
		}
		if c.broken != "" {
			return 500, `{"code":"internal","message":"` + c.broken + `"}`
		}
		if c.starting > 0 {
			c.starting--
			return 200, `{"state":"APP_STATE_STARTING"}`
		}
		return 200, `{"state":"APP_STATE_ON","url":"http://audio.test/"}`
	case "GetJobForm":
		return 200, `{"jobId":"first-note","rules":[{"id":"length","value":"short"}]}`
	case "ListKeys":
		return 200, `{"keys":[{"logicalId":"vrooli/voices","field":"api-key","name":"Voices","state":"KEY_STATE_MISSING","wantedBy":[{"id":"audio","required":true}]},
			{"logicalId":"vrooli/other","field":"api-key","name":"Other","state":"KEY_STATE_MISSING","wantedBy":[{"id":"audio"},{"id":"elsewhere","required":true}]}]}`
	}
	c.t.Errorf("%s was not expected", method)
	return 500, `{}`
}

func (c *computer) asked(method string) []string {
	return slices.DeleteFunc(slices.Clone(c.said), func(said string) bool { return !strings.HasPrefix(said, method+" ") })
}

// walk runs setup start for a person who types these lines, or for nobody.
func (c *computer) walk(typed string, person bool, args ...string) (string, error) {
	c.t.Helper()
	keyboardBefore, waitBefore := keyboard, lookAgain
	c.t.Cleanup(func() { keyboard, lookAgain = keyboardBefore, waitBefore })
	keyboard, lookAgain = func() (io.Reader, bool) { return strings.NewReader(typed), person }, 0
	core := cliapptest.NewTestApp(c.t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		code, answer := c.answer(path.Base(r.URL.Path), string(body))
		w.WriteHeader(code)
		_, _ = io.WriteString(w, testlibrary.Answer(body, answer))
	}))
	var printed bytes.Buffer
	ctx, err := cliapptest.NewTestRunContextFromArgs(cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "want", Repeated: true}}}, args, core, &printed, io.Discard)
	if err != nil {
		c.t.Fatal(err)
	}
	err = start(ctx)
	return printed.String(), err
}

func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("%q is missing, or out of order, in:\n%s", part, text)
		}
		rest = after
	}
}

func TestTheFirstDayInATerminal(t *testing.T) {
	c := &computer{t: t, starting: 2}
	text, err := c.walk("9\n3\n2, 1\nyes\n", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "Memory: 16 GB", "Graphics: Not known.", "New versions come at night.",
		"1. Type by talking (Audio)", "3. Draft my email. Not now: The app is not here.",
		"9 is not in the list.", "Draft my email: The app is not here.",
		"Audio is added and stays on. Records is added. Extra download: 1 MiB.", "Know: It listens when you ask.", "Is this right? (yes/no)",
		"Records ...", "Records: done.", "Audio: done.",
		"Dinner is at http://audio.test/", "vrooli-onboarding job start --job first-note --choice length=short",
		"Audio needs a key: Voices. Give it at http://cepheus.test/keys/vrooli/voices/api-key")
	if strings.Contains(text, "Other") {
		t.Errorf("a key that nothing chosen needs is asked for:\n%s", text)
	}
	if yes := c.asked("ApplyChange"); len(yes) != 1 || !strings.Contains(yes[0], "plan-1") || !strings.Contains(yes[0], "digest-1") {
		t.Errorf("the yes = %v", yes)
	}
	if plan := c.asked("PlanSetup"); len(plan) != 1 || !strings.Contains(plan[0], `"dinner"`) || !strings.Contains(plan[0], `"talk"`) {
		t.Errorf("planned = %v", plan)
	}
}

func TestChoosingByNameAlsoChecksAvailability(t *testing.T) {
	for _, id := range []string{"email", "absent"} {
		c := &computer{t: t}
		if _, err := c.walk("yes\n", true, "--want", id); err == nil || len(c.asked("PlanSetup")) > 0 {
			t.Errorf("unavailable wish %s could be chosen: %v", id, c.said)
		}
	}
	c := &computer{t: t}
	text, err := c.walk("yes\n", true, "--want", "dinner", "--target", "study")
	if err != nil || !strings.Contains(text, "--choice length=short --target study") {
		t.Errorf("suggestion for a different computer: %q, %v", text, err)
	}
}

// The app is added, so the walk goes on: the key that it waits for may be the cause.
func TestAnAppThatDoesNotOpenIsSaidAndTheRestGoesOn(t *testing.T) {
	c := &computer{t: t, broken: "it started and stopped again"}
	text, err := c.walk("2, 1\nyes\n", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "Audio: done.", "does not open yet: it started and stopped again", "Audio needs a key: Voices.")
}

func TestOnlyTheWordYesIsAYes(t *testing.T) {
	for _, typed := range []string{"1\nno\n", "1\ny\n", "1\nyes please\n", "1\n\n", "1\n", "\n", ""} {
		c := &computer{t: t}
		text, err := c.walk(typed, true)
		if err != nil || len(c.asked("ApplyChange")) != 0 || !strings.HasSuffix(text, "Nothing was changed.\n") {
			t.Errorf("%q: %v, %v\n%s", typed, err, c.asked("ApplyChange"), text)
		}
	}
}

func TestAPlanThatMovedIsShownAgain(t *testing.T) {
	c := &computer{t: t, moves: 1}
	text, err := c.walk("1\nyes\nyes\n", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "Is this right?", "Something changed since you were asked, so nothing was done.", "Audio is added", "Is this right?", "Audio: done.")
	if yes := c.asked("ApplyChange"); len(yes) != 2 || !strings.Contains(yes[1], "digest-2") {
		t.Errorf("said yes to %v", yes)
	}
	c = &computer{t: t, moves: 1}
	if _, err := c.walk("1\nyes\nno\n", true); err != nil || len(c.asked("ApplyChange")) != 1 {
		t.Errorf("one yes was used twice: %v, %v", err, c.asked("ApplyChange"))
	}
}

func TestWhatIsInTheWayIsSaidAndSomethingElseCanBeChosen(t *testing.T) {
	c := &computer{t: t, blocked: "dinner"}
	text, err := c.walk("2\n1\nyes\n", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "In the way: It needs 64 GB of memory.", "What do you want?", "Audio: done.")

	c = &computer{t: t, blocked: "dinner"}
	_, err = c.walk("yes\n", true, "--want", "dinner")
	var refused *library.ExitError
	if !errors.As(err, &refused) || len(c.asked("ApplyChange")) != 0 {
		t.Errorf("a named wish that cannot be: %v", err)
	}
}

func TestANamedWishIsNotAskedFor(t *testing.T) {
	c := &computer{t: t}
	text, err := c.walk("yes\n", true, "--want", "talk")
	if err != nil || strings.Contains(text, "What do you want?") {
		t.Fatalf("%v\n%s", err, text)
	}
	inOrder(t, text, "Is this right?", "Audio is at http://audio.test/")
}

func TestAnEarlierStartGoesOn(t *testing.T) {
	c := &computer{t: t, unfinished: true}
	text, err := c.walk("", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "This was started earlier, and goes on from here. Audio is added.", "Audio: done.", "Audio is at http://audio.test/")
	if strings.Contains(text, "What do you want?") || len(c.asked("PlanSetup")) != 0 {
		t.Errorf("it started from the beginning:\n%s", text)
	}
	c = &computer{t: t, unfinished: true, failing: "Its port is taken."}
	text, err = c.walk("\n", true)
	if err != nil {
		t.Fatal(err)
	}
	inOrder(t, text, "Records: not done. Its port is taken.", "Not everything was done.", "What do you want?")
}

func TestAStepThatFailsEndsWithANo(t *testing.T) {
	c := &computer{t: t, failing: "Its port is taken."}
	text, err := c.walk("1\nyes\n", true)
	var refused *library.ExitError
	if !errors.As(err, &refused) || strings.Contains(text, "is at") {
		t.Errorf("%v\n%s", err, text)
	}
	inOrder(t, text, "Records: not done. Its port is taken.", "Audio: not done.")
}

// A script, a pipe and an agent see the plan. They cannot say yes here.
func TestWithoutAKeyboardNothingIsAskedOrChanged(t *testing.T) {
	for _, args := range [][]string{{"--want", "talk"}, {"--want", "talk", "--json"}, {}, {"--json"}} {
		c := &computer{t: t}
		text, err := c.walk("yes\nyes\n", slices.Contains(args, "--json"), args...)
		if err != nil || len(c.asked("ApplyChange")) != 0 || strings.Contains(text, "Is this right?") {
			t.Errorf("%v: %v, %v\n%s", args, err, c.said, text)
		}
		switch {
		case slices.Contains(args, "--json"):
			if !json.Valid([]byte(text)) {
				t.Errorf("%v is not JSON:\n%s", args, text)
			}
		case len(args) > 0:
			inOrder(t, text, "Audio is added", "library apply --plan-id plan-1 --plan-digest digest-1")
		default:
			inOrder(t, text, "Type by talking", "setup start --want")
		}
	}
}
