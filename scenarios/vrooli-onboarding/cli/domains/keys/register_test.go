package keys

import (
	"io"
	"net/http"
	"path"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"vrooli-onboarding/cli/internal/testlibrary"
)

func run(t *testing.T, command string, args []string, answer string) (cliapptest.PrimitiveModes, string) {
	t.Helper()
	var asked string
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = path.Base(r.URL.Path) + " " + strings.ReplaceAll(string(body), " ", "")
		_, _ = io.WriteString(w, testlibrary.Answer(body, answer))
	}))
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "key"}}}
	if command == "KeysService.CheckKey" {
		schema.Flags = schema.Flags[:1]
		schema.Positionals = []cliapp.Positional{{Name: "key", Required: true}}
	}
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)[command], schema, args, core), asked
}

func TestTheListSaysWhatEachKeyIsFor(t *testing.T) {
	modes, asked := run(t, "KeysService.ListKeys", []string{"--target", "attic"}, `{"computer":{"name":"Attic","target":"attic","id":"attic"},"ownCount":7,"trouble":"Unlock it.","keys":[
		{"logicalId":"vrooli/voices","field":"api-key","name":"Voices key","state":"KEY_STATE_MISSING","wantedBy":[{"name":"Reader","required":true},{"name":"Garden"}]},
		{"logicalId":"vrooli/maps","field":"value","name":"Maps","state":"KEY_STATE_NOT_KNOWN"}]}`)
	if modes.HumanErr != nil {
		t.Fatal(modes.HumanErr)
	}
	for _, want := range []string{"2 keys on Attic", "7 more", "Unlock it.", "Voices key (vrooli/voices:api-key): missing, needed by Reader, used by Garden", "Maps (vrooli/maps:value): not known"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("the list does not say %q:\n%s", want, modes.Human)
		}
	}
	if asked != `ListKeys {"target":"attic"}` {
		t.Errorf("asked %s", asked)
	}
}

func TestTryingAKeySaysWhetherItWorks(t *testing.T) {
	for state, want := range map[string]string{"KEY_STATE_STORED": "Voices key works.", "KEY_STATE_REFUSED": "Make a new one at https://voices.test"} {
		modes, asked := run(t, "KeysService.CheckKey", []string{"vrooli/voices:api-key"}, `{"key":{"name":"Voices key","obtainUrl":"https://voices.test","state":"`+state+`"}}`)
		if modes.HumanErr != nil || !strings.Contains(modes.Human, want) {
			t.Errorf("%s = %v\n%s", state, modes.HumanErr, modes.Human)
		}
		if asked != `CheckKey {"target":"local","logicalId":"vrooli/voices","field":"api-key"}` {
			t.Errorf("asked %s", asked)
		}
	}
}

func TestOneKeyCanBeAskedFor(t *testing.T) {
	for key, want := range map[string]string{"vrooli/voices:api-key": `"field":"api-key"`, "vrooli/voices": `"field":"value"`} {
		_, asked := run(t, "KeysService.ListKeys", []string{"--key", key}, `{"keys":[]}`)
		if !strings.Contains(asked, `"logicalId":"vrooli/voices"`) || !strings.Contains(asked, want) {
			t.Errorf("%s asked %s", key, asked)
		}
	}
}
