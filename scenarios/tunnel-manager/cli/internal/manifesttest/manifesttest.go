package manifesttest

import (
	"io"
	"os"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// RequireServiceCoverage asserts every RPC declared on serviceName has a
// manifest binding or an explicit omission.
func RequireServiceCoverage(t *testing.T, file protoreflect.FileDescriptor, serviceName string) {
	t.Helper()
	cliapp.RequireProtoServiceCoverage(t, manifestBytes(t), file, serviceName)
}

// Invocation uses the same argument schema as the command dispatcher.
func Invocation(t *testing.T, group, name string, args ...string) cliapp.OperationContext {
	t.Helper()
	manifest, err := cliapp.ParseManifest(manifestBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range manifest.FindGroup(group).Commands {
		if cmd.Name != name {
			continue
		}
		schema, err := cliapp.ManifestArgs(cmd)
		if err != nil {
			t.Fatal(err)
		}
		ctx, err := cliapptest.NewTestRunContextFromArgs(schema, args, nil, io.Discard, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	t.Fatalf("missing command %s %s", group, name)
	return nil
}

// Domain tests run two levels below the CLI manifest.
func manifestBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
