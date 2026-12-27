package operator

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	clitest "github.com/vrooli/cli-core/cliapptest"
	operatorstatev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate"
)

func TestGenericOperatorPatchRejectsPostureFieldsBeforeAnyRequest(t *testing.T) {
	for _, field := range []string{"trust_posture", "update_control", "session_mode"} {
		t.Run(field, func(t *testing.T) {
			if _, err := applyOperatorPatch(nil, new(operatorstatev1.OperatorState), map[string]json.RawMessage{field: json.RawMessage(`"guard"`)}); err == nil {
				t.Fatalf("generic patch accepted owner-managed %s", field)
			}
		})
	}
}

func TestAPatchNamesOnlyWhatIsInTheFile(t *testing.T) {
	var asked struct {
		State      map[string]any
		UpdateMask string
	}
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{"state":{"apps":{"demo":{"mode":"always_on"}}}}`))
	}))
	file := filepath.Join(t.TempDir(), "patch.json")
	if err := os.WriteFile(file, []byte(`{"apps":{"demo":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "body-file"}}}
	modes := clitest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)["operator.patch"], schema, []string{"--body-file", file}, core)
	if modes.HumanErr != nil || modes.JSONErr != nil || !strings.Contains(modes.JSON, "always_on") {
		t.Fatalf("%v, %v, %s", modes.HumanErr, modes.JSONErr, modes.JSON)
	}
	if asked.UpdateMask != "apps" || len(asked.State) != 1 {
		t.Errorf("asked = %+v", asked)
	}
}

func TestOnlyObserveOrGuardCanBeChosen(t *testing.T) {
	if err := writeUpdateControl(nil, "own", false); err == nil {
		t.Fatal("the reserved mode was taken")
	}
}

func TestUpdateControlUsesFieldPermissionReadAndWrite(t *testing.T) {
	var paths []string
	core := clitest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
		}
		switch r.URL.Path {
		case "/vrooli.vrooli_onboarding.v1.permissions.PermissionRegistryService/ReadPermission":
			if request["permissionId"] != "onboarding/install-posture/update-control" || request["owner"] != "vrooli-onboarding" {
				t.Errorf("typed read request=%v", request)
			}
			_, _ = w.Write([]byte(`{"revision":"update-control-r4"}`))
		case "/vrooli.vrooli_onboarding.v1.permissions.PermissionRegistryService/WritePermission":
			if request["permissionId"] != "onboarding/install-posture/update-control" || request["expectedRevision"] != "update-control-r4" {
				t.Errorf("typed write binding=%v", request)
			}
			encoded, _ := request["valueJson"].(string)
			value, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil || string(value) != `{"value":"guard"}` {
				t.Errorf("typed update-control payload=%q err=%v", value, err)
			}
			_, _ = w.Write([]byte(`{"receipt":{"id":"receipt-1","resultRevision":"update-control-r5"}}`))
		default:
			t.Errorf("unexpected request path %s", r.URL.Path)
		}
	}))
	if err := writeUpdateControl(core, "guard", true); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0] != "/vrooli.vrooli_onboarding.v1.permissions.PermissionRegistryService/ReadPermission" || paths[1] != "/vrooli.vrooli_onboarding.v1.permissions.PermissionRegistryService/WritePermission" {
		t.Fatalf("update-control permission calls=%v", paths)
	}
}
