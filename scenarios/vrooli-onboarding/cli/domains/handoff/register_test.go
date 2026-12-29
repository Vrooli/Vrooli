package handoff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"vrooli-onboarding/cli/internal/testlibrary"
)

// computer answers a plan, and does it in two looks.
type computer struct {
	plan   string // The answer to PlanChange.
	moves  int    // How often a yes comes too late.
	away   int    // How often nobody answers while the change goes on.
	failed bool
	asked  map[string][]string
}

func (c *computer) handoff(t *testing.T, selection string, args ...string) (string, error) {
	t.Helper()
	before := lookAgain
	t.Cleanup(func() { lookAgain = before })
	lookAgain, c.asked = 0, map[string][]string{}
	if c.plan == "" {
		c.plan = `{"planId":"p","planDigest":"d","changes":[{"id":"a","sentence":"Notes is added."}]}`
	}
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method := path.Base(r.URL.Path)
		c.asked[method] = append(c.asked[method], strings.ReplaceAll(string(body), " ", ""))
		switch method {
		case "PlanChange":
			_, _ = io.WriteString(w, testlibrary.Answer(body, c.plan))
		case "ApplyChange":
			if c.moves > 0 {
				c.moves--
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"code":"aborted","message":"something changed"}`)
				return
			}
			_, _ = io.WriteString(w, testlibrary.Answer(body, `{"changeId":"c1"}`))
		case "GetChange":
			if c.away > 0 {
				c.away--
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			state := `"state":"STEP_STATE_DONE"`
			if c.failed {
				state = `"state":"STEP_STATE_FAILED","error":"It did not start.","nextAction":"Start it again."`
			}
			_, _ = io.WriteString(w, testlibrary.Answer(body, fmt.Sprintf(`{"changeId":"c1","finished":%t,"steps":[{"change":{"id":"a","kind":"CHANGE_KIND_ADD_APP","subjectId":"notes","subjectName":"Notes"},%s}]}`, len(c.asked["GetChange"]) > 1, state)))
		default:
			t.Errorf("%s was not expected", method)
		}
	}))
	file := filepath.Join(t.TempDir(), "selection.json")
	if err := os.WriteFile(file, []byte(selection), 0o600); err != nil {
		t.Fatal(err)
	}
	var printed bytes.Buffer
	ctx, err := cliapptest.NewTestRunContextFromArgs(cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "selection"}, {Name: "target"}}}, append([]string{"--selection", file}, args...), core, &printed, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	err = apply(ctx)
	return printed.String(), err
}

func TestASelectionBecomesOneChange(t *testing.T) {
	c := &computer{away: 2}
	text, err := c.handoff(t, `{"schema_version":"v1","target":"node-7","scenarios":["notes","mail","notes","all"],"optional_resources":["records","enabled"],
		"operating_mode":{"mail":"when_needed"},"field_presence":{"scenarios":"set"},"apply":true}`, "--json")
	if err != nil {
		t.Fatal(err)
	}
	want := `"wishes":[{"setMode":{"appId":"mail","mode":"MODE_WHEN_NEEDED"}},{"addApp":{"appId":"notes"}},{"setPart":{"partId":"records","on":true}}]`
	if asked := c.asked["PlanChange"]; len(asked) != 1 || !strings.Contains(asked[0], want) {
		t.Errorf("asked %v, want %s", asked, want)
	}
	// Bridge reads the items from one line of the output.
	var answer struct{ Items []item }
	if strings.Count(text, "\n") != 1 || json.Unmarshal([]byte(text), &answer) != nil {
		t.Fatalf("not one line of JSON: %q", text)
	}
	if len(answer.Items) != 1 || answer.Items[0] != (item{ID: "a", Kind: "add_app", Name: "notes", Disposition: "done"}) {
		t.Errorf("items = %+v", answer.Items)
	}
}

func TestNothingToChangeIsDone(t *testing.T) {
	for name, selection := range map[string]string{
		"what is here already":  `{"scenarios":["all"],"optional_resources":["none"]}`,
		"nothing new in a plan": `{"scenarios":["notes"]}`,
	} {
		c := &computer{plan: `{"planId":"p"}`}
		text, err := c.handoff(t, selection)
		if err != nil || !strings.Contains(text, "already so") || len(c.asked["ApplyChange"]) != 0 {
			t.Errorf("%s: %q, %v, asked %v", name, text, err, c.asked)
		}
	}
}

func TestSomethingInTheWayChangesNothingAndFails(t *testing.T) {
	c := &computer{plan: `{"planId":"none","blockers":["Notes needs 64 GB of memory."]}`}
	_, err := c.handoff(t, `{"scenarios":["notes"]}`, "--json")
	if err == nil || !strings.Contains(err.Error(), "Notes needs 64 GB of memory.") || len(c.asked["ApplyChange"]) != 0 {
		t.Fatalf("err = %v, asked = %v", err, c.asked)
	}
	mustNotLookIncomplete(t, err)
}

func TestAStepThatFailedIsNamedAndFails(t *testing.T) {
	c := &computer{failed: true}
	text, err := c.handoff(t, `{"scenarios":["notes"]}`, "--json")
	if err == nil || !strings.Contains(text, `"disposition":"failed","error":"It did not start.","remediation":"Start it again."`) {
		t.Fatalf("%q, %v", text, err)
	}
	mustNotLookIncomplete(t, err)
}

// mustNotLookIncomplete: to Bridge, code 2 means that everything is here and only
// waits for a person.
func mustNotLookIncomplete(t *testing.T, err error) {
	t.Helper()
	if coded, ok := err.(interface{ ExitCode() int }); ok && coded.ExitCode() == 2 {
		t.Errorf("%v ends with code 2", err)
	}
}

func TestAPlanThatMovedIsMadeAgain(t *testing.T) {
	c := &computer{moves: 2}
	if _, err := c.handoff(t, `{"scenarios":["notes"]}`); err != nil || len(c.asked["PlanChange"]) != 3 {
		t.Errorf("err = %v, asked %d times", err, len(c.asked["PlanChange"]))
	}
	c = &computer{moves: 9}
	if _, err := c.handoff(t, `{"scenarios":["notes"]}`); err == nil || len(c.asked["PlanChange"]) != planTries {
		t.Errorf("err = %v, asked %d times", err, len(c.asked["PlanChange"]))
	}
}

func TestASelectionThatCannotBeReadChangesNothing(t *testing.T) {
	for _, selection := range []string{`{"schema_version":"v9","scenarios":["notes"]}`, `{"scenarios":["notes"],"operating_mode":{"notes":"sometimes"}}`, `{"scenarios":`} {
		c := &computer{}
		if _, err := c.handoff(t, selection); err == nil || len(c.asked) != 0 {
			t.Errorf("%s: err = %v, asked = %v", selection, err, c.asked)
		}
	}
}
