package credentialauthority

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const makerStore = "VROOLI_TEST_GENERATED_CREDENTIAL_STORE"

// Two processes that start at once (two starts of a database, a supervisor and
// a command, an API restarted while the old one lives) must end with one value.
func TestResolveOrMintMakesOneValueAcrossProcesses(t *testing.T) {
	if path := os.Getenv(makerStore); path != "" {
		authority, err := OpenEncryptedFile(path, "private-test-passphrase")
		if err != nil {
			t.Fatal(err)
		}
		value, err := authority.ResolveOrMint(testIdentity, "secret", nil, func() (string, error) {
			// Long enough for every other process to have asked meanwhile.
			time.Sleep(500 * time.Millisecond)
			return RandomBase64(32)
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("made:%x\n", sha256.Sum256([]byte(value)))
		return
	}
	home := t.TempDir()
	path := filepath.Join(home, "credentials.enc")
	seed, err := OpenEncryptedFile(path, "private-test-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Put(testIdentity, "other", "seeds the store file"); err != nil {
		t.Fatal(err)
	}
	outputs := make([]*strings.Builder, 4)
	commands := make([]*exec.Cmd, len(outputs))
	for index := range commands {
		outputs[index] = &strings.Builder{}
		commands[index] = exec.Command(os.Args[0], "-test.run=^TestResolveOrMintMakesOneValueAcrossProcesses$")
		commands[index].Env = append(os.Environ(), makerStore+"="+path, "HOME="+home, "VROOLI_HOME="+filepath.Join(home, ".vrooli"))
		commands[index].Stdout, commands[index].Stderr = outputs[index], outputs[index]
		if err := commands[index].Start(); err != nil {
			t.Fatal(err)
		}
	}
	answers := map[string]int{}
	for index, command := range commands {
		if err := command.Wait(); err != nil {
			t.Fatalf("process %d: %v\n%s", index, err, outputs[index])
		}
		_, after, found := strings.Cut(outputs[index].String(), "made:")
		if !found {
			t.Fatalf("process %d answered nothing:\n%s", index, outputs[index])
		}
		answers[strings.Fields(after)[0]]++
	}
	if len(answers) != 1 {
		t.Fatalf("%d processes got %d different values", len(commands), len(answers))
	}
}
