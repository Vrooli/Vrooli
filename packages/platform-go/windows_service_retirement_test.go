package platform

import (
	"errors"
	"slices"
	"testing"
)

func TestWindowsServiceRetirementChecksOwnershipBeforeEachEffect(t *testing.T) {
	for _, test := range []struct {
		name     string
		start    int32
		changeAt int
		want     []string
		ok       bool
	}{
		{"running", windowsTaskRunning, 0, []string{"disable", "stop", "remove"}, true},
		{"already stopped", windowsTaskDisabled, 0, []string{"remove"}, true},
		{"ready", windowsTaskReady, 0, []string{"disable", "remove"}, true},
		{"queued", windowsTaskQueued, 0, []string{"disable", "stop", "remove"}, true},
		{"unknown", windowsTaskUnknown, 0, nil, false},
		{"foreign", windowsTaskRunning, 1, nil, false},
		{"replaced before stop", windowsTaskRunning, 2, []string{"disable"}, false},
		{"replaced before delete", windowsTaskRunning, 4, []string{"disable", "stop"}, false},
		{"unexpected successor", windowsTaskRunning, 5, []string{"disable", "stop", "remove"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			missing := errors.New("no task")
			task := WindowsTaskSnapshot{Name: "owned", Enabled: test.start != windowsTaskDisabled, State: test.start}
			var calls []string
			queries := 0
			r := windowsServiceRetirement{
				query: func() (WindowsTaskSnapshot, error) {
					queries++
					if queries == test.changeAt {
						return task, ErrOperationIdentity
					}
					if task.Name == "" {
						return task, missing
					}
					return task, nil
				},
				disable: func() error {
					calls = append(calls, "disable")
					task.Enabled = false
					return nil
				},
				stop: func() error {
					calls = append(calls, "stop")
					task.State = windowsTaskDisabled
					return nil
				},
				remove: func(name string) error {
					if name != "owned" || task.Enabled {
						t.Fatalf("unexpected removal: %q, enabled %t", name, task.Enabled)
					}
					calls = append(calls, "remove")
					task.Name = ""
					return nil
				},
				missing: func(err error) bool { return errors.Is(err, missing) },
			}
			err := r.retire(t.Context())
			if (err == nil) != test.ok || !slices.Equal(test.want, calls) {
				t.Fatalf("calls %v, error %v", calls, err)
			}
			if test.ok {
				if err := r.retire(t.Context()); err != nil || !slices.Equal(test.want, calls) {
					t.Fatal("retry repeated effects", calls, err)
				}
			}
		})
	}
}
