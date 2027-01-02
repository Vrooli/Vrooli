package shops

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPickerPreservesScenarioIdentityAndExcludesPrivateFields(t *testing.T) {
	app, err := parseApp("web-console", []byte(`{"service":{"name":"web-console","displayName":"Aquila","env":{"token":"private"}},"branding":{"brand":"aquila"}}`))
	if err != nil || app.ID != "web-console" || app.Name != "Aquila" || app.Brand != "aquila" {
		t.Fatalf("%+v %v", app, err)
	}
	data, _ := json.Marshal(app)
	if strings.Contains(string(data), "private") {
		t.Fatal("manifest settings leaked into picker")
	}
	if _, err := parseApp("bad", []byte("{}")); err == nil {
		t.Fatal("empty manifest offered as an app")
	}
}
