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
			id: "browser-automation-studio/task/run-task", group: "task", command: "run-task",
			want: ProgramAddress{Namespace: "browser", Command: "run_task"},
		},
		{
			id: "browser-automation-studio/vision-navigation/start", group: "vision-navigation", command: "start",
			want: ProgramAddress{Namespace: "browser_automation_studio", Group: "vision-navigation", Command: "start"},
		},
		{
			id: "browser-automation-studio/vision-navigation/status", group: "vision-navigation", command: "status",
			want: ProgramAddress{Namespace: "browser_automation_studio", Group: "vision-navigation", Command: "status"},
		},
		{
			id: "browser-automation-studio/workflows/get", group: "workflows", command: "get",
			want: ProgramAddress{Namespace: "browser_automation_studio", Group: "workflows", Command: "get"},
		},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			got := ProgramBindingAddress(&bindingsv1.Binding{
				Id: test.id, Scenario: "browser-automation-studio", Group: test.group, Command: test.command,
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
		{"browser-automation-studio/task/run-task", "task", "run-task", []string{"browser", "browser.run_task"}},
		{"browser-automation-studio/vision-navigation/start", "vision-navigation", "start", []string{"browser_automation_studio", "browser_automation_studio.vision_navigation.start"}},
		{"browser-automation-studio/vision-navigation/status", "vision-navigation", "status", []string{"browser_automation_studio", "browser_automation_studio.vision_navigation.status"}},
		{"browser-automation-studio/workflows/get", "workflows", "get", []string{"browser_automation_studio", "browser_automation_studio.workflows.get"}},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			binding := &bindingsv1.Binding{
				Id: test.id, Scenario: "browser-automation-studio", Group: test.group, Command: test.command,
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
