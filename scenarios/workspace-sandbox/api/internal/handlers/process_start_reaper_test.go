package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/testutil/mocks/procmocks"
)

func TestStartProcessTransfersWaitOwnershipToTracker(t *testing.T) {
	id := uuid.New()
	tracker := process.NewTracker(schedule.System())
	starter := procmocks.NewFakeStarter()
	starter.SetDefault(procmocks.CommandBehavior{WaitDelay: 10 * time.Millisecond, Exit: process.ProcessExit{ExitCode: 23}})
	live := newLive(t, protectedService(newProtectedSandboxFixture(id, nil)), withStarter(starter), withProcessTracker(tracker), withDefaultProfileSnapshot())

	resp, body := live.DoJSON(t, http.MethodPost, sandboxesPath(id, "/processes"), `{"command":"fixture"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start status=%d body=%s, want created", resp.StatusCode, body)
	}
	var started struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(body, &started); err != nil || started.PID == 0 {
		t.Fatalf("decode start response %+v, err=%v body=%s", started, err, body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	exit, err := tracker.WaitForExit(ctx, id, started.PID)
	if err != nil || exit == nil || exit.ExitCode != 23 {
		t.Fatalf("tracker exit=%+v err=%v", exit, err)
	}
	if got := tracker.GetProcesses(id); len(got) != 1 || got[0].Status() != "exited" {
		t.Fatalf("tracked terminal state = %+v, want one exited process", got)
	}
}
