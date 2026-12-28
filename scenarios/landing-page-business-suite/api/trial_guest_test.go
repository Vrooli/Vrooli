//go:build trialguest

package main

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/delivery"
)

// Device Control boots this test in a disposable guest with only loopback.
// The site owns the decision to offer a repair after observing a stopped trial.
func TestPackagedGuest(t *testing.T) {
	if os.Getenv("TRIAL_ROOT") != "/opt/trial" {
		t.Fatal("requires trial guest")
	}
	db, err := sql.Open("postgres", "host=/opt/trial/tmp user=shopper dbname=postgres sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(delivery.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	payload := map[string]string{"1.0.0": "My app.AppImage", "1.1.0": "1.1.0.AppImage", "1.1.1": "1.1.1.AppImage"}
	exerciseDesktopTrial(t, ctx, db, payload, func(server, mode string) {
		if mode == "crash" {
			cmd := exec.CommandContext(ctx, "./My app.AppImage", "--appimage-extract-and-run")
			cmd.Env = append(os.Environ(), "TRIAL_URL="+server)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile("repair", nil, 0600); err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := os.Stat("error"); err == nil {
				t.Fatal("desktop failed, see trial.events")
			}
			if _, err := os.Stat(mode + ".done"); err == nil {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	})
}
