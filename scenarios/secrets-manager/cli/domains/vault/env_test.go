package vault

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEnvSourceRedactionRequiresCompleteReceiptAndUnchangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	fixture := []byte("# keep\nFIRST=synthetic\nexport SECOND=other\n")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	var result envReceipt
	if err := json.Unmarshal([]byte(`{"committed":true,"items":[{"name":"FIRST","id":"id-a"},{"name":"SECOND","id":"id-b"}]}`), &result); err != nil {
		t.Fatal(err)
	}
	partial := result
	partial.Items = partial.Items[:1]
	if redactSource(path, fixture, partial) == nil {
		t.Fatal("accepted partial receipt")
	}
	if redactSource(path, append(fixture, '\n'), result) == nil {
		t.Fatal("ignored outside edit")
	}
	if err := redactSource(path, fixture, result); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "# keep\n# FIRST moved to vault item id-a\n# SECOND moved to vault item id-b\n" {
		t.Fatal("unexpected redaction")
	}
}
