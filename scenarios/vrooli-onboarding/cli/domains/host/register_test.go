package host

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
)

func TestOneSettingIsWrittenThroughItsPermission(t *testing.T) {
	var written string
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			PermissionID, Owner, ExpectedRevision, IdempotencyKey, ValueJSON string
		}
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil || asked.PermissionID != "onboarding/host-safeguard/firewall" {
			t.Errorf("asked %+v, %v", asked, err)
		}
		if strings.HasSuffix(r.URL.Path, "/ReadPermission") {
			_ = json.NewEncoder(w).Encode(map[string]any{"permissionId": asked.PermissionID, "owner": asked.Owner, "revision": "r1"})
			return
		}
		value, _ := base64.StdEncoding.DecodeString(asked.ValueJSON)
		written = string(value)
		_ = json.NewEncoder(w).Encode(map[string]any{"receipt": map[string]any{
			"permissionId": asked.PermissionID, "owner": asked.Owner, "actorId": "person", "expectedRevision": asked.ExpectedRevision,
			"resultRevision": "r2", "idempotencyKey": asked.IdempotencyKey, "outcome": "committed",
		}})
	}))
	if err := setConfigValue(core, "firewall", "mode", `"strict"`); err != nil {
		t.Fatal(err)
	}
	if written != `{"config_key":"mode","value":"strict"}` {
		t.Errorf("written = %s", written)
	}
}

func TestAnUnfinishedSettingAsksNobody(t *testing.T) {
	for _, value := range []string{"", "not json"} {
		if err := setConfigValue(nil, "firewall", "mode", value); err == nil {
			t.Errorf("%q was taken", value)
		}
	}
}
