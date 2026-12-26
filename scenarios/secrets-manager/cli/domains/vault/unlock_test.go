package vault

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestUnlockReadsProofOnlyFromStdin(t *testing.T) {
	const phrase = "  fixture proof with spaces  "
	server := cliapptest.NewHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input map[string]string
		if r.Method != "POST" || r.URL.RequestURI() != "/api/v1/vaults/personal/unlock" || json.NewDecoder(r.Body).Decode(&input) != nil || input["passphrase"] != phrase {
			t.Error("unlock must preserve the passphrase in the request body only")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "unlocked"})
	}))
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := writer.WriteString(phrase + "\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = reader
	defer func() { os.Stdin = old }()
	if err := runState(core, []string{"--passphrase-stdin", "--json"}, "unlock"); err != nil {
		t.Fatal(err)
	}
	if _, err := parseVaultArgs("vault lock", []string{"--passphrase-stdin"}); err == nil {
		t.Fatal("lock accepted a passphrase")
	}
}
