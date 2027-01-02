package apppackage

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
)

func TestParseWindowsSandboxFeatureQuery(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		output string
		want   hostreq.WindowsSandboxFeatureState
	}{
		{name: "enabled", output: "Feature Name : Containers-DisposableClientVM\r\nState : Enabled\r\n", want: hostreq.WindowsSandboxFeatureEnabled},
		{name: "disabled", output: "State : Disabled\r\n", want: hostreq.WindowsSandboxFeatureDisabled},
		{name: "enable pending", output: "State : Enable Pending\r\n", want: hostreq.WindowsSandboxFeatureEnablePending},
		{name: "disable pending", output: "State : Disable Pending\r\n", want: hostreq.WindowsSandboxFeatureDisablePending},
		{name: "payload removed", output: "State : Disabled With Payload Removed\r\n", want: hostreq.WindowsSandboxFeaturePayloadRemoved},
		{name: "utf16 ascii tokens", output: "S\x00t\x00a\x00t\x00e\x00 \x00:\x00 \x00E\x00n\x00a\x00b\x00l\x00e\x00d\x00\r\x00\n\x00", want: hostreq.WindowsSandboxFeatureEnabled},
		{name: "unrecognized state", output: "State : Something New\r\n", want: hostreq.WindowsSandboxFeatureUnknown},
		{name: "localized or missing label", output: "Etat : Activer\r\n", want: hostreq.WindowsSandboxFeatureUnknown},
		{name: "non zero exit", code: 1, output: "State : Disabled\r\n", want: hostreq.WindowsSandboxFeatureUnknown},
		{name: "elevation required", code: 740, output: "", want: hostreq.WindowsSandboxFeatureUnknown},
		{name: "empty", output: "", want: hostreq.WindowsSandboxFeatureUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := parseWindowsSandboxFeatureQuery(tc.code, tc.output)
			if got != tc.want {
				t.Fatalf("state = %q, want %q (reason %q)", got, tc.want, reason)
			}
			if got == hostreq.WindowsSandboxFeatureUnknown && strings.TrimSpace(reason) == "" {
				t.Fatal("unknown state must carry a reason")
			}
		})
	}
}

func TestWindowsReleaseWorkerPreflightIsNonMutatingAndRerunnable(t *testing.T) {
	first, err := WindowsReleaseWorkerPreflight(context.Background(), `C:\Windows\System32\wsb.exe`)
	if err != nil {
		t.Fatal(err)
	}
	second, err := WindowsReleaseWorkerPreflight(context.Background(), `C:\Windows\System32\wsb.exe`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("preflight changed between runs:\n%+v\n%+v", first, second)
	}
	if first.Mutates || !first.DeveloperOnly || len(first.Actions) == 0 || first.Actions[0].Executed {
		t.Fatalf("plan flags/actions = %+v", first)
	}
	if first.SchemaVersion != hostreq.WindowsReleaseWorkerPrerequisiteSchema {
		t.Fatalf("schema = %q", first.SchemaVersion)
	}
	if !strings.Contains(first.Verification.Command, "worker-preflight") {
		t.Fatalf("verification = %+v", first.Verification)
	}
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"installed"`, `"available"`, `"pending_reboot"`, `"sandbox_cli"`, `"firmware_facts"`, `"typed_windows_setup_broker"`} {
		if !strings.Contains(string(raw), key) {
			t.Fatalf("JSON missing %s: %s", key, raw)
		}
	}
}

func TestWindowsReleaseWorkerPreflightHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := WindowsReleaseWorkerPreflight(ctx, ""); err == nil {
		t.Fatal("cancelled preflight returned no error")
	}
}
