package job

import (
	"io"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	"google.golang.org/protobuf/encoding/protojson"
)

var schema = cliapp.ArgSchema{
	Positionals: []cliapp.Positional{{Name: "run"}, {Name: "decision"}},
	Flags: []cliapp.Flag{
		{Name: "target"}, {Name: "job"}, {Name: "choice", Repeated: true}, {Name: "wait", Bool: true}, {Name: "id"}, {Name: "at"}, {Name: "day", Repeated: true}, {Name: "off", Bool: true},
	},
}

// run answers GetJobRun with each of the given runs in turn, for the text and for
// --json alike.
func run(t *testing.T, command string, args []string, runs ...string) (cliapptest.PrimitiveModes, []string) {
	t.Helper()
	followEvery = time.Millisecond
	var asked []string
	at := 0
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method := path.Base(r.URL.Path)
		asked = append(asked, method+" "+string(body))
		switch method {
		case "StartJob":
			at = 0
			_, _ = io.WriteString(w, `{"runId":"r1"}`)
		case "GetJobRun":
			_, _ = io.WriteString(w, runs[min(at, len(runs)-1)])
			at++
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)[command], schema, args, core), asked
}

// This is the line the clock runs. It stays until the job ended, and its exit says
// how that went.
func TestTheClockSeesHowAJobEnded(t *testing.T) {
	line := strings.Fields("--job fix-tests --choice project=work/a=b --choice what=fix --wait")
	const working = `{"runId":"r1","state":"JOB_STATE_WORKING"}`
	modes, asked := run(t, "FirstJobService.StartJob", line, working, working, `{"runId":"r1","state":"JOB_STATE_READY","summary":"All 10 tests pass.","canKeep":true}`)
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "All 10 tests pass.") || !strings.Contains(modes.Human, "job decide r1 keep") {
		t.Errorf("it says %q, %v", modes.Human, modes.HumanErr)
	}
	var request firstjobv1.StartJobRequest
	if err := protojson.Unmarshal([]byte(strings.TrimPrefix(asked[0], "StartJob ")), &request); err != nil {
		t.Fatal(err)
	}
	if request.GetJobId() != "fix-tests" || request.GetChoices()["project"] != "work/a=b" || request.GetChoices()["what"] != "fix" || request.GetIdempotencyKey() == "" {
		t.Errorf("it asks for %v", &request)
	}
	modes, _ = run(t, "FirstJobService.StartJob", line, working, `{"runId":"r1","state":"JOB_STATE_FAILED","error":"It broke.","nextAction":"Try again."}`)
	if modes.HumanErr == nil || !strings.Contains(modes.Human, "Try again.") {
		t.Errorf("a failed job says %q, %v", modes.Human, modes.HumanErr)
	}
}

func TestOnlyKnownDecisionsAreSent(t *testing.T) {
	for word, want := range map[string]string{"keep": "DECISION_KEEP", "discard": "DECISION_DISCARD", "undo": "DECISION_UNDO"} {
		if _, asked := run(t, "FirstJobService.DecideJob", []string{"r1", word}); len(asked) == 0 || !strings.Contains(asked[0], want) {
			t.Errorf("%s asks %v", word, asked)
		}
	}
	if modes, asked := run(t, "FirstJobService.DecideJob", []string{"r1", "maybe"}); modes.HumanErr == nil || len(asked) != 0 {
		t.Errorf("maybe is sent: %v", asked)
	}
}

func TestARepeatIsTyped(t *testing.T) {
	_, asked := run(t, "FirstJobService.SaveRepeat", strings.Fields("--job fix-tests --choice project=a --at 02:00 --day sun --day mon --off"))
	var request firstjobv1.SaveRepeatRequest
	if err := protojson.Unmarshal([]byte(strings.TrimPrefix(asked[0], "SaveRepeat ")), &request); err != nil {
		t.Fatal(err)
	}
	if request.GetAt() != "02:00" || len(request.GetDays()) != 2 || request.GetOn() || request.GetChoices()["project"] != "a" {
		t.Errorf("it asks for %v", &request)
	}
	if modes, asked := run(t, "FirstJobService.SaveRepeat", strings.Fields("--job fix-tests --choice project")); modes.HumanErr == nil || len(asked) != 0 {
		t.Errorf("half a choice is sent: %v", asked)
	}
}
