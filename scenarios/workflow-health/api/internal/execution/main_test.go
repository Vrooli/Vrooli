package execution

import (
	"os"
	"testing"

	"workflow-health/internal/execution/seeds"
)

func TestMain(m *testing.M) {
	if handled, code := seeds.RunWorker(os.Args[1:], os.Stderr); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}
