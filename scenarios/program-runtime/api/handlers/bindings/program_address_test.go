package bindings

import (
	"testing"

	bindingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/bindings"
)

func TestProgramBindingAddressMatchesPublishedBrowserNamespaces(t *testing.T) {
	tests := []struct {
		id, group, command string
		want               ProgramAddress
	}{
		{
			id: "device-control/browser/sequence", group: "browser", command: "sequence",
			want: ProgramAddress{Namespace: "browser", Command: "run_task"},
		},
		{
			id: "device-control/browser/vision-navigation/start", group: "browser", command: "vision-navigation/start",
			want: ProgramAddress{Namespace: "device_control", Group: "browser", Command: "vision-navigation/start"},
		},
		{
			id: "device-control/browser/vision-navigation/status", group: "browser", command: "vision-navigation/status",
			want: ProgramAddress{Namespace: "device_control", Group: "browser", Command: "vision-navigation/status"},
		},
		{
			id: "device-control/browser/workflows/get", group: "browser", command: "workflows/get",
			want: ProgramAddress{Namespace: "device_control", Group: "browser", Command: "workflows/get"},
		},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			got := ProgramBindingAddress(&bindingsv1.Binding{
				Id: test.id, Scenario: "device-control", Group: test.group, Command: test.command,
			})
			if got != test.want {
				t.Fatalf("ProgramBindingAddress() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestProgramBindingNamesShareTheCallableProjection(t *testing.T) {
	tests := []struct {
		id, group, command string
		want               []string
	}{
		{"device-control/browser/sequence", "browser", "task/run-task", []string{"browser", "browser.run_task"}},
		{"device-control/browser/vision-navigation/start", "browser", "vision-navigation/start", []string{"device_control", "device_control.browser.vision_navigation.start"}},
		{"device-control/browser/vision-navigation/status", "browser", "vision-navigation/status", []string{"device_control", "device_control.browser.vision_navigation.status"}},
		{"device-control/browser/workflows/get", "browser", "workflows/get", []string{"device_control", "device_control.browser.workflows.get"}},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			binding := &bindingsv1.Binding{
				Id: test.id, Scenario: "device-control", Group: test.group, Command: test.command,
			}
			got := ProgramBindingNames(binding)
			if len(got) != len(test.want) {
				t.Fatalf("ProgramBindingNames() = %v, want %v", got, test.want)
			}
			for i := range test.want {
				if got[i] != test.want[i] {
					t.Fatalf("ProgramBindingNames() = %v, want %v", got, test.want)
				}
			}
		})
	}
}
