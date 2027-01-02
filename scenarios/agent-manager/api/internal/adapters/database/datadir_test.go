package database

import (
	"testing"
)

// A data directory that cannot be resolved must be an error. Answering "." made
// whoever keeps a secret there write it into the folder the program ran from,
// which for a test is the source tree.
func TestAnUnresolvableDataDirIsAnError(t *testing.T) {
	for _, name := range []string{"HOME", "USERPROFILE", "SCENARIO_DATA_DIR", "VROOLI_STORAGE_ROOT", "VROOLI_HOME", "VROOLI_APP_ROOT"} {
		t.Setenv(name, "")
	}
	dir, err := DataDir()
	if err == nil {
		t.Fatalf("DataDir() = %q with no home at all; want an error", dir)
	}
}
