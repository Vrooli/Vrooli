package setup

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/encoding/protojson"
	"vrooli-onboarding/cli/internal/testlibrary"
)

var schema = cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "file"}, {Name: "want", Repeated: true}}}

// run answers each method by a function of what was asked.
func run(t *testing.T, command string, args []string, answer func(method, body string) string) (cliapptest.PrimitiveModes, []string) {
	t.Helper()
	var asked []string
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method := path.Base(r.URL.Path)
		asked = append(asked, method+" "+string(body))
		_, _ = io.WriteString(w, testlibrary.Answer(body, answer(method, string(body))))
	}))
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)[command], schema, args, core), asked
}

func TestAnExportCanBePlannedAgain(t *testing.T) {
	const exported = `{"computer":{"name":"Desk","target":"local"},"setup":{"apps":[{"appId":"notes","mode":"MODE_ALWAYS_ON"}],"rules":{"updates":"nightly"}}}`
	for name, content := range map[string]string{
		"the whole answer": exported,
		"the setup alone":  `{"apps":[{"app_id":"notes","mode":"MODE_ALWAYS_ON"}],"rules":{"updates":"nightly"}}`,
	} {
		file := filepath.Join(t.TempDir(), "setup.json")
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		modes, asked := run(t, "SetupService.PlanSetup", []string{"--file", file, "--want", "talk"}, func(string, string) string { return `{}` })
		if modes.HumanErr != nil || len(asked) == 0 {
			t.Fatalf("%s: %v", name, modes.HumanErr)
		}
		var request setupv1.PlanSetupRequest
		if err := protojson.Unmarshal([]byte(strings.TrimPrefix(asked[0], "PlanSetup ")), &request); err != nil {
			t.Fatal(err)
		}
		if got := request.GetSetup(); len(got.GetApps()) != 1 || got.GetApps()[0].GetAppId() != "notes" || got.GetRules()["updates"] != "nightly" || len(got.GetWants()) != 1 {
			t.Errorf("%s asks for %v", name, got)
		}
	}
}

func TestAHalfUnderstoodSetupIsNotSent(t *testing.T) {
	file := filepath.Join(t.TempDir(), "setup.json")
	if err := os.WriteFile(file, []byte(`{"apps":[],"rulez":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--file", file}, {"--file", file + ".gone"}, {}} {
		if modes, asked := run(t, "SetupService.PlanSetup", args, func(string, string) string { return `{}` }); modes.HumanErr == nil || len(asked) != 0 {
			t.Errorf("%v is sent: %v", args, asked)
		}
	}
}

func TestShowReadsAsAParagraph(t *testing.T) {
	modes, _ := run(t, "SetupService.GetSetup", nil, func(string, string) string {
		return `{"paragraph":[{"text":"My apps are updated "},{"ruleId":"updates"},{"text":"."}],"rules":[{"id":"updates","label":"every night","value":"nightly","choices":[{"value":"nightly","available":true},{"value":"ask","available":true}]}]}`
	})
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "My apps are updated every night.") || !strings.Contains(modes.Human, "Or: ask") {
		t.Errorf("it says %q, %v", modes.Human, modes.HumanErr)
	}
}

// Every app gets its turn, also after one that failed, and the clock is told.
func TestAppsAreUpdatedOneByOne(t *testing.T) {
	answer := func(method, body string) string {
		var asked struct {
			PlanID   string `json:"planId"`
			ChangeID string `json:"changeId"`
			Wishes   []struct {
				UpdateApp struct {
					AppID string `json:"appId"`
				} `json:"updateApp"`
			} `json:"wishes"`
		}
		if err := json.Unmarshal([]byte(body), &asked); err != nil {
			t.Error(err)
		}
		switch method {
		case "ListApps":
			return `{"revision":"r","total":3,"apps":[{"id":"bad","name":"Bad","update":"UPDATE_STATE_AVAILABLE"},{"id":"mine","update":"UPDATE_STATE_CHANGED_HERE"},{"id":"good","name":"Good","update":"UPDATE_STATE_AVAILABLE"}]}`
		case "PlanChange":
			if asked.Wishes[0].UpdateApp.AppID == "bad" {
				return `{"blockers":["It is damaged."]}`
			}
			return `{"planId":"p-` + asked.Wishes[0].UpdateApp.AppID + `","planDigest":"d","changes":[{"sentence":"x"}]}`
		case "ApplyChange":
			return `{"changeId":"c-` + asked.PlanID + `"}`
		default:
			return `{"finished":true,"steps":[{"state":"STEP_STATE_DONE","change":{"sentence":"Good is updated."}}]}`
		}
	}
	modes, asked := run(t, "LibraryService.ApplyChange", nil, answer)
	if modes.HumanErr == nil || !strings.Contains(modes.Human, "Good is updated.") || !strings.Contains(modes.Human, "It is damaged.") {
		t.Errorf("it says %q, %v", modes.Human, modes.HumanErr)
	}
	for _, call := range asked {
		if strings.Contains(call, "mine") {
			t.Errorf("an app that was changed here is touched: %s", call)
		}
	}
	// The clock runs this every night. What waits for a person is no failure.
	modes, asked = run(t, "LibraryService.ApplyChange", nil, func(method, _ string) string {
		if method == "ListApps" {
			return `{"revision":"r","total":1,"apps":[{"id":"full","name":"Full","update":"UPDATE_STATE_AVAILABLE"}]}`
		}
		return `{"blockers":["Full: there is no room for a copy."],"lifts":[{"appId":"full","kind":"LIFT_KIND_WITHOUT_COPY","sentence":"No copy."}]}`
	})
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "Full was left out. Full: there is no room for a copy.") || strings.Contains(strings.Join(asked, " "), "ApplyChange") || strings.Contains(strings.Join(asked, " "), "withoutCopy") {
		t.Errorf("it says %q, %v, after asking %v", modes.Human, modes.HumanErr, asked)
	}
	modes, _ = run(t, "LibraryService.ApplyChange", nil, func(string, string) string { return `{"revision":"r"}` })
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "Every app is up to date.") {
		t.Errorf("it says %q, %v", modes.Human, modes.HumanErr)
	}
}
