package handlers_test

import (
	"net/http"
	"reflect"
	"testing"

	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/testutil/mocks/procmocks"
)

func TestHostVrooliScenarioRejectsUnsupportedIsolationFields(t *testing.T) {
	for name, field := range map[string]string{
		"instance variant":  `"variant":"se2fresh"`,
		"runtime home":      `"runtime_home":"/tmp/runtime"`,
		"sandbox identity":  `"sandbox_id":"sandbox-123"`,
		"disposable output": `"output_root":"/tmp/output"`,
	} {
		t.Run(name, func(t *testing.T) {
			starter := procmocks.NewFakeStarter()
			live := newLive(t, nil, withStarter(starter))
			body := `{"action":"start","name":"vrooli-onboarding",` + field + `}`
			resp, response := live.DoJSON(t, http.MethodPost, "/api/v1/host/vrooli/scenario", body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s, want bad request", resp.StatusCode, response)
			}
			if len(starter.Calls) != 0 {
				t.Fatalf("unsupported isolation request started host process: %+v", starter.Calls)
			}
		})
	}
}

func TestHostVrooliScenarioRejectsMultipleJSONObjectsBeforeStart(t *testing.T) {
	starter := procmocks.NewFakeStarter()
	live := newLive(t, nil, withStarter(starter))
	body := `{"action":"start","name":"prompt-manager"}{}`
	resp, response := live.DoJSON(t, http.MethodPost, "/api/v1/host/vrooli/scenario", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want bad request", resp.StatusCode, response)
	}
	if len(starter.Calls) != 0 {
		t.Fatalf("malformed request started host process: %+v", starter.Calls)
	}
}

func TestHostVrooliScenarioRefusesMutableCustomSourceLaunch(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		t.Run(action, func(t *testing.T) {
			starter := procmocks.NewFakeStarter()
			live := newLive(t, nil, withStarter(starter))
			body := `{"action":"` + action + `","name":"vrooli-onboarding","custom_path":"/tmp/sandbox/merged/vrooli-onboarding"}`
			resp, response := live.DoJSON(t, http.MethodPost, "/api/v1/host/vrooli/scenario", body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s, want bad request", resp.StatusCode, response)
			}
			if len(starter.Calls) != 0 {
				t.Fatalf("mutable sandbox source reached host process: %+v", starter.Calls)
			}
		})
	}
}

func TestHostVrooliScenarioAllowsExactCustomSourceForStop(t *testing.T) {
	starter := procmocks.NewFakeStarter()
	starter.SetDefault(procmocks.CommandBehavior{Exit: process.ProcessExit{ExitCode: 0}})
	live := newLive(t, nil, withStarter(starter))
	resp, response := live.DoJSON(t, http.MethodPost, "/api/v1/host/vrooli/scenario", `{"action":"stop","name":"vrooli-onboarding","custom_path":"/tmp/sandbox/merged/vrooli-onboarding"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s, want successful cleanup", resp.StatusCode, response)
	}
	calls := starter.MatchedCalls("vrooli scenario stop ")
	if len(calls) != 1 {
		t.Fatalf("stop calls=%d, want one", len(calls))
	}
	if !reflect.DeepEqual(calls[0].Args, []string{"scenario", "stop", "vrooli-onboarding", "--path", "/tmp/sandbox/merged/vrooli-onboarding"}) {
		t.Fatalf("argv=%q, want exact source-scoped stop", calls[0].Args)
	}
}

func TestHostVrooliScenarioKeepsAllowlistedHostStart(t *testing.T) {
	starter := procmocks.NewFakeStarter()
	starter.SetDefault(procmocks.CommandBehavior{Exit: process.ProcessExit{ExitCode: 0}})
	live := newLive(t, nil, withStarter(starter))
	resp, response := live.DoJSON(t, http.MethodPost, "/api/v1/host/vrooli/scenario", `{"action":"start","name":"prompt-manager"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s, want success", resp.StatusCode, response)
	}
	calls := starter.MatchedCalls("vrooli scenario start ")
	if len(calls) != 1 {
		t.Fatalf("host scenario start calls=%d, want exactly one", len(calls))
	}
	if !reflect.DeepEqual(calls[0].Args, []string{"scenario", "start", "prompt-manager"}) {
		t.Fatalf("argv=%q, want allowlisted host start", calls[0].Args)
	}
}
