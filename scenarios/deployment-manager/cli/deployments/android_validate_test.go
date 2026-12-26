package deployments

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestAndroidValidateHelpListsRequiredFlags(t *testing.T) {
	previous := os.Stderr
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = write
	callErr := (&Commands{}).AndroidValidate([]string{"--help"})
	_ = write.Close()
	os.Stderr = previous

	var output bytes.Buffer
	if _, err := output.ReadFrom(read); err != nil {
		t.Fatal(err)
	}
	_ = read.Close()
	if callErr == nil {
		t.Fatal("expected help parsing to stop the command")
	}
	for _, name := range []string{"profile", "commit", "artifact-ref", "target", "timeout", "format"} {
		if !strings.Contains(output.String(), name) {
			t.Errorf("help output does not list %s: %s", name, output.String())
		}
	}
}

func TestAndroidOutcomeRequiresCurrentConfirmedReceipt(t *testing.T) {
	const base = `{"run_id":"run","profile_id":"profile","git_commit_hash":"commit","artifact_ref":"apk","artifact_digest":"digest","target_id":"phone","matrix_id":"matrix","scenario":"app","state":"completed","gate_passed":true,"receipt_confirmed":true,"release_report":{"reported_at":"0001-01-01T00:00:00Z"}}`
	id := androidIdentity{"run", "profile", "commit", "apk", "digest", "phone", "matrix", "app"}
	for _, test := range []struct {
		name, from, to string
		done, failed   bool
	}{
		{"confirmed", "0001-01-01", "2026-12-26", true, false},
		{"pending", `"receipt_confirmed":true`, `"receipt_confirmed":false`, false, false},
		{"unknown", `"receipt_confirmed":true,`, "", false, true},
		{"failed gate", `"gate_passed":true`, `"gate_passed":false`, true, true},
		{"cancelled", "completed", "cancelled", true, true},
		{"wrong device", "phone", "other", false, true},
		{"wrong build", `:"digest"`, `:"other"`, false, true},
		{"wrong commit", `:"commit"`, `:"other"`, false, true},
		{"wrong profile", `:"profile"`, `:"other"`, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			done, err := id.outcome([]byte(strings.Replace(base, test.from, test.to, 1)))
			if done != test.done || (err != nil) != test.failed {
				t.Fatalf("done %v err %v", done, err)
			}
		})
	}
}
