package cliapptest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

const handlersManifest = `{
  "name": "demo",
  "groups": [{
    "name": "notes",
    "commands": [
      {"name": "list", "binding": {"kind": "connect-rpc", "service": "NotesService", "method": "ListNotes"}, "governance": {"effect": "read"}},
      {"name": "get", "binding": {"kind": "connect-rpc", "service": "NotesService", "method": "GetNote"}, "governance": {"effect": "read"}}
    ]
  }]
}`

// failureTB is a testing.TB whose Fatalf records the message and stops the
// calling goroutine's check by panicking, so a test can assert a helper fails.
type failureTB struct {
	testing.TB
	message string
}

func (f *failureTB) Helper() {}
func (f *failureTB) Fatalf(format string, args ...any) {
	f.message = fmt.Sprintf(format, args...)
	panic(f)
}

func requireFails(t *testing.T, check func(testing.TB)) string {
	t.Helper()
	fake := &failureTB{TB: t}
	func() {
		defer func() {
			if r := recover(); r != nil && r != fake {
				panic(r)
			}
		}()
		check(fake)
	}()
	return fake.message
}

func groupWith(t *testing.T, handlers ...string) cliapp.SubcommandGroup {
	t.Helper()
	bindings := map[string]func(cliapp.RunContext) error{}
	for _, key := range handlers {
		bindings[key] = func(cliapp.RunContext) error { return nil }
	}
	group, err := cliapp.LoadFromManifest([]byte(handlersManifest), "notes", bindings)
	if err != nil {
		t.Fatalf("assemble group: %v", err)
	}
	return group
}

func TestRequireAllHandlersAcceptsAConsistentTree(t *testing.T) {
	RequireAllHandlers(t, []cliapp.SubcommandGroup{groupWith(t, "NotesService.ListNotes", "NotesService.GetNote")})
}

func TestRequireAllHandlersFailsForUnavailableCommandsAndOrphans(t *testing.T) {
	group := groupWith(t, "NotesService.ListNotes", "NotesService.Phantom")
	message := requireFails(t, func(tb testing.TB) { RequireAllHandlers(tb, []cliapp.SubcommandGroup{group}) })
	for _, want := range []string{`command "notes get" is declared in the manifest but no handler is registered for NotesService.GetNote`, `no manifest command binds`, "NotesService.Phantom"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message %q does not mention %q", message, want)
		}
	}
}

// The evidence test is where scenarios get this strictness, so regenerating
// evidence must not paper over a missing handler either.
func TestRequirePrimitiveEvidenceRefusesAnInconsistentTreeEvenWhenUpdating(t *testing.T) {
	group := groupWith(t, "NotesService.ListNotes")
	path := t.TempDir() + "/evidence.json"
	message := requireFails(t, func(tb testing.TB) {
		RequirePrimitiveEvidence(tb, path, cliapp.EvidenceExportInput{Scenario: "demo", ManifestRaw: []byte(handlersManifest), Groups: []cliapp.SubcommandGroup{group}}, true)
	})
	if !strings.Contains(message, "GetNote") {
		t.Fatalf("message %q should name the missing handler", message)
	}
}
