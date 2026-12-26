//go:build !rehearsal

package app

import (
	"go/build"
	"testing"

	appconfig "compute-manager/internal/config"
)

// Only the rehearsal's program may believe that a rental takes tasks.
func TestTheProgramPeopleGetHasNoneOfTheRehearsal(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	if courier(nil) != nil {
		t.Error("it sends System Monitor to a rental")
	}
	if err := startable(appconfig.Config{}); err != nil {
		t.Error(err)
	}
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range pkg.GoFiles {
		if file == "courier_rehearsal.go" {
			t.Error("the rehearsal's courier is built in")
		}
	}
}
