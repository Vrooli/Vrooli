//go:build rehearsal && linux

package app

import (
	"testing"

	appconfig "compute-manager/internal/config"
)

func TestTheRehearsalsProgramNeverMeetsARealProvider(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	for _, cfg := range []appconfig.Config{{}, {PretendProviders: map[string]string{}}} {
		if _, err := Open(t.Context(), cfg); err == nil {
			t.Fatal("it started without pretend providers")
		}
	}
	if err := startable(appconfig.Config{PretendProviders: map[string]string{"hetzner": "http://127.0.0.1:9"}}); err != nil {
		t.Error(err)
	}
	if can, _ := courier(nil).Suits(t.Context(), "linux", "arm64"); !can {
		t.Error("it takes no tasks")
	}
}
