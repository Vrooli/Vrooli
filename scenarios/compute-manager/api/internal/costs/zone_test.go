package costs_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const zoneVariable = "COSTS_TEST_ZONE"

// TestMain gives the tests one time zone, whatever this computer's is. A month
// is counted in the installation's zone, which every goroutine that reads the
// clock reads too, so it is set once, before there are any.
func TestMain(m *testing.M) {
	zone := os.Getenv(zoneVariable)
	if zone == "" {
		zone = "UTC"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		panic(err)
	}
	time.Local = loc
	os.Exit(m.Run())
}

// inZone runs a check on an installation in that zone: here if it is this
// one's, otherwise in a process of its own.
func inZone(t *testing.T, zone string, check func(*testing.T)) {
	t.Run(strings.ReplaceAll(zone, "/", "_"), func(t *testing.T) {
		if time.Local.String() == zone {
			check(t)
			return
		}
		program, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		only := "^" + strings.ReplaceAll(t.Name(), "/", "$/^") + "$"
		cmd := exec.CommandContext(t.Context(), program, "-test.run="+only, "-test.v")
		cmd.Env = append(os.Environ(), zoneVariable+"="+zone)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
			t.Fatalf("%v\n%s", err, out)
		}
	})
}
