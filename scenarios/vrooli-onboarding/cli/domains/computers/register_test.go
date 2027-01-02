package computers

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// schema is what the manifest says of a command, so a flag that is used here and
// not declared there fails.
func schema(t *testing.T, method string) cliapp.ArgSchema {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range manifest.FindGroup("computers").Commands {
		if command.Binding.Method == method {
			args, err := cliapp.ManifestArgs(command)
			if err != nil {
				t.Fatal(err)
			}
			return args
		}
	}
	t.Fatalf("no command asks %s", method)
	return cliapp.ArgSchema{}
}

// run types one command and gives back what it says and what it asks. The answers
// come in turn, and the last one stays.
func run(t *testing.T, method, line string, answers ...string) (cliapptest.PrimitiveModes, []string) {
	t.Helper()
	followEvery = time.Millisecond
	var asked []string
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if got := path.Base(r.URL.Path); got != method {
			t.Errorf("%s asks for %s", method, got)
		}
		_, _ = io.WriteString(w, answers[min(len(asked), len(answers)-1)])
		asked = append(asked, string(body))
	}))
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)["ComputersService."+method], schema(t, method), strings.Fields(line), core), asked
}

func read[T proto.Message](t *testing.T, asked []string, into T) T {
	t.Helper()
	if len(asked) == 0 {
		t.Fatal("nothing was asked")
	}
	if err := protojson.Unmarshal([]byte(asked[0]), into); err != nil {
		t.Fatal(err)
	}
	return into
}

func TestTheListSaysWhatSleepsAndWhatCosts(t *testing.T) {
	modes, _ := run(t, "ListComputers", "", `{"costsUnknown":"We cannot see the bills now.","computers":[
		{"target":"local","name":"desk","presence":"PRESENCE_HERE","appCount":7},
		{"target":"n1","name":"attic","presence":"PRESENCE_ASLEEP","lastHeardAt":"2026-12-24T23:10:00Z","level":"LEVEL_LOOK_ONLY","waitingCount":2},
		{"target":"n2","name":"gpu","presence":"PRESENCE_ONLINE","level":"LEVEL_ANYTHING","rental":{"costPerHour":"$0.60","costSoFar":"$1.80","stillCostsWhenOff":true}}]}`)
	for _, want := range []string{"We cannot see the bills now.", "local: desk. This computer. 7 apps", "n1: attic. Asleep since", "look_only. 2 changes wait", "$0.60 an hour, $1.80 so far. It costs money until you give it back"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("%q is not in\n%s", want, modes.Human)
		}
	}
}

func TestAYesNeedsALevelAndANoHasNone(t *testing.T) {
	_, asked := run(t, "AnswerKnock", "k1 --level run_jobs", `{"target":"n1"}`)
	if got := read(t, asked, &computersv1.AnswerKnockRequest{}); !got.GetYes() || got.GetId() != "k1" || got.GetLevel() != computersv1.Level_LEVEL_RUN_JOBS {
		t.Errorf("a yes asks %v", got)
	}
	_, asked = run(t, "AnswerKnock", "k1 --no", `{}`)
	if got := read(t, asked, &computersv1.AnswerKnockRequest{}); got.GetYes() || got.GetLevel() != computersv1.Level_LEVEL_UNSPECIFIED {
		t.Errorf("a no asks %v", got)
	}
	for _, line := range []string{"k1", "k1 --no --level anything"} {
		if modes, asked := run(t, "AnswerKnock", line, `{}`); modes.HumanErr == nil || len(asked) != 0 {
			t.Errorf("%q was sent as %q", line, asked)
		}
	}
}

func TestAChangeIsLeftForAComputer(t *testing.T) {
	line := "--target n1 --restart notes --mode mail=put_away"
	modes, asked := run(t, "QueueChange", line, `{"waiting":{"id":"w1","sentence":"Notes restarts.","droppedAt":"2027-01-01T10:00:00Z"}}`)
	got := read(t, asked, &computersv1.QueueChangeRequest{})
	if got.GetTarget() != "n1" || len(got.GetWishes()) != 2 || got.GetIdempotencyKey() == "" {
		t.Errorf("it asks %v", got)
	}
	if !strings.Contains(modes.Human, "Notes restarts. Waits until 1 January") {
		t.Errorf("it says %s", modes.Human)
	}
	_, again := run(t, "QueueChange", line, `{"waiting":{}}`)
	_, other := run(t, "QueueChange", "--target n2 --restart notes --mode mail=put_away", `{"waiting":{}}`)
	if key := read(t, again, &computersv1.QueueChangeRequest{}).GetIdempotencyKey(); key != got.GetIdempotencyKey() {
		t.Error("the same line twice is two changes")
	}
	if key := read(t, other, &computersv1.QueueChangeRequest{}).GetIdempotencyKey(); key == got.GetIdempotencyKey() {
		t.Error("two computers share one change")
	}
	if modes, asked := run(t, "QueueChange", "--target n1", `{}`); modes.HumanErr == nil || len(asked) != 0 {
		t.Error("an empty change was sent")
	}
}

func TestAMoveIsPlannedThenAgreedThenFollowed(t *testing.T) {
	modes, asked := run(t, "PlanMove", "notes --to n1", `{"planId":"p","planDigest":"d","goesAlong":["Its rules"],"missingThere":["Weather key"]}`)
	if got := read(t, asked, &computersv1.PlanMoveRequest{}); got.GetFrom() != "local" || got.GetTo() != "n1" || got.GetAppId() != "notes" {
		t.Errorf("it asks %v", got)
	}
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "computers move --plan-id p --plan-digest d") || !strings.Contains(modes.Human, "Missing there: Weather key") {
		t.Errorf("the plan says %s, %v", modes.Human, modes.HumanErr)
	}
	modes, _ = run(t, "PlanMove", "notes --to n1", `{"planId":"p","planDigest":"d","blockers":["attic sleeps."]}`)
	if modes.HumanErr == nil || strings.Contains(modes.Human, "--plan-id") || !strings.Contains(modes.Human, "attic sleeps.") {
		t.Errorf("a plan with something in the way says %s, %v", modes.Human, modes.HumanErr)
	}
	const step = `"steps":[{"change":{"sentence":"Notes is copied."},"state":"STEP_STATE_DONE"}]`
	modes, asked = run(t, "GetMove", "m1 --wait", `{}`, `{}`, `{"finished":true,"sentence":"Notes runs on attic.",`+step+`}`)
	if modes.HumanErr != nil || len(asked) < 3 || !strings.Contains(modes.Human, "Notes runs on attic.") || !strings.Contains(modes.Human, "done: Notes is copied.") {
		t.Errorf("a move says %s, %v after %d questions", modes.Human, modes.HumanErr, len(asked))
	}
	if modes, _ = run(t, "GetMove", "m1", `{"finished":true,"wentBack":true,"sentence":"Notes stays here."}`); modes.HumanErr == nil {
		t.Error("a move that went back ends as if it worked")
	}
}

// The bill has ended only when the provider said so, and until then the command to
// ask again is shown.
func TestGivingBackIsFollowedUntilTheProviderConfirms(t *testing.T) {
	modes, asked := run(t, "GiveBack", "n2 --name gpu", `{"status":"We asked the provider to delete it."}`)
	if got := read(t, asked, &computersv1.GiveBackRequest{}); got.GetTarget() != "n2" || got.GetConfirmName() != "gpu" {
		t.Errorf("it asks %v", got)
	}
	if !strings.Contains(modes.Human, "give-back n2") {
		t.Errorf("it says %s", modes.Human)
	}
	modes, _ = run(t, "GiveBack", "n2", `{"providerConfirmed":true,"status":"It is gone.","cost":"It cost $2.00."}`)
	if strings.Contains(modes.Human, "give-back n2") || !strings.Contains(modes.Human, "It cost $2.00.") {
		t.Errorf("it says %s", modes.Human)
	}
}

func TestInviteShowsTheMinimalSetupOnlyWhenConfirmed(t *testing.T) {
	const setup = `{"profile":"minimal","limit":"look-only","releaseVersion":"v1.2.3","controlPlaneUrl":"http://studio.example.test","installBaseUrl":"https://downloads.example.test/v1.2.3/install","windowsCommand":"REVIEWED-SETUP"}`
	modes, _ := run(t, "CreateInvite", "", setup)
	for _, want := range []string{"v1.2.3", "http://studio.example.test", "unencrypted", "https://downloads.example.test/v1.2.3/install", "administrator approval", "no apps", "look-only", "REVIEWED-SETUP", "computers knocks"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("%q missing from %q (%v)", want, modes.Human, modes.HumanErr)
		}
	}
	for _, older := range []string{`{"windowsCommand":"REVIEWED-SETUP"}`, strings.Replace(setup, "look-only", "full-control", 1), strings.Replace(setup, "minimal", "production", 1)} {
		if modes, _ := run(t, "CreateInvite", "", older); modes.HumanErr == nil || strings.Contains(modes.Human, "REVIEWED-SETUP") {
			t.Errorf("showed an unverified command for %q", older)
		}
	}
}

func TestCompareRequestAndKeyBeforeChoosingAccess(t *testing.T) {
	modes, _ := run(t, "ListKnocks", "", `{"knocks":[{"id":"k1","name":"Den","os":"Windows","words":["lamp","river","seven"],"keyFingerprint":"fp-2b4c10a7"}]}`)
	for _, want := range []string{"k1", "lamp river seven", "fp-2b4c10a7", "--level look_only", "--no", "existing permissions"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("%q missing from %q (%v)", want, modes.Human, modes.HumanErr)
		}
	}
}
