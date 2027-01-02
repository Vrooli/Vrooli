package account

import (
	"io"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func run(t *testing.T, command string, schema cliapp.ArgSchema, args []string, answers ...string) (cliapptest.PrimitiveModes, []string) {
	t.Helper()
	var asked []string
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, path.Base(r.URL.Path)+" "+string(body))
		if len(answers) == 0 {
			t.Errorf("%s was not expected", r.URL.Path)
			return
		}
		_, _ = io.WriteString(w, answers[0])
		if len(answers) > 1 {
			answers = answers[1:]
		}
	}))
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)[command], schema, args, core), asked
}

func TestSignInPrintsThePageAndFollowsToTheEnd(t *testing.T) {
	here := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "here", Bool: true}}}
	coded, asked := run(t, "AccountService.StartSignIn", here, nil, `{"attemptId":"a1","signInUrl":"https://vrooli.example/auth/device","code":"BCDF-GHJK"}`)
	if !strings.Contains(coded.Human, "BCDF-GHJK") || !strings.Contains(coded.Human, "any device") || strings.Contains(asked[0], "browserHere") {
		t.Errorf("code sign-in = %q after %v", coded.Human, asked)
	}
	modes, asked := run(t, "AccountService.StartSignIn", here, []string{"--here"}, `{"attemptId":"a1","signInUrl":"https://vrooli.example/sign-in"}`)
	if !strings.Contains(asked[0], `"browserHere":true`) {
		t.Errorf("asked %v", asked)
	}
	for _, want := range []string{"https://vrooli.example/sign-in", "sign-in-state a1 --wait", "on this computer"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("sign-in output misses %q: %s", want, modes.Human)
		}
	}
	followEvery = time.Millisecond
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "attempt"}}, Flags: []cliapp.Flag{{Name: "wait", Bool: true}}}
	modes, asked = run(t, "AccountService.GetSignIn", schema, []string{"a1", "--wait"}, `{"state":"SIGN_IN_STATE_WAITING"}`, `{"state":"SIGN_IN_STATE_DONE"}`)
	if !strings.Contains(modes.Human, "Signed in.") || len(asked) < 2 {
		t.Errorf("follow = %q after %d asks", modes.Human, len(asked))
	}
}

func TestSupportSaysWhoSupportsAndWhatCanBePaid(t *testing.T) {
	target := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}}}
	modes, asked := run(t, "SupportService.GetSupport", target, nil, `{"amounts":[{"label":"$5","payUrl":"https://vrooli.example/pay"}]}`)
	for _, want := range []string{"do not support Vrooli yet", "not signed in", "$5: https://vrooli.example/pay"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("support output misses %q: %s", want, modes.Human)
		}
	}
	if !strings.Contains(asked[0], `"local"`) {
		t.Errorf("asked %v", asked)
	}
	flags := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "seen", Bool: true}, {Name: "never-again", Bool: true}}}
	if modes, asked := run(t, "SupportService.SetInvitation", flags, nil); modes.HumanErr == nil || len(asked) != 0 {
		t.Errorf("an empty answer was sent: %v", asked)
	}
}
