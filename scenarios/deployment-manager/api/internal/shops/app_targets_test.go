package shops

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDirectoryShowsDeclaredDestinationsOnly(t *testing.T) {
	app, err := parseApp("demo", []byte(`{"service":{"name":"demo"},"deployment":{"listeners":[{"host":"private"}]},"plugin":{"file":"private"}}`))
	if err != nil || !app.Cloud || !app.Plugin {
		t.Fatalf("declared routes missing: %+v (%v)", app, err)
	}
	if raw, _ := json.Marshal(app); strings.Contains(string(raw), "private") {
		t.Fatal("directory contains private configuration")
	}
	app, err = parseApp("demo", []byte(`{"service":{"name":"demo"},"deployment":{"listeners":[]},"plugin":{}}`))
	if err != nil || app.Cloud || app.Plugin {
		t.Fatalf("empty declarations promoted: %+v (%v)", app, err)
	}
}
