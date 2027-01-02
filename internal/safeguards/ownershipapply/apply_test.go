package ownershipapply

import (
	"errors"
	"reflect"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func TestApplyRechecksAndOwnsCommonTransitions(t *testing.T) {
	policy := Policy{Mode: "-h", Description: "test files", FormatPaths: func(paths []string) string { return paths[0] }}
	tests := []struct {
		name        string
		paths       []string
		dryRun      bool
		uid         int
		runErr      error
		wantState   hostreqkit.ExecutionState
		wantApplied bool
		wantCalls   int
		wantIDs     int
	}{
		{name: "dry run", paths: []string{"path"}, dryRun: true, uid: 1000, wantState: hostreqkit.ExecutionWouldApply},
		{name: "concurrent repair", uid: 0, wantState: hostreqkit.ExecutionAlreadyPresent, wantApplied: true},
		{name: "unknown operator", paths: []string{"path"}, uid: 0, wantState: hostreqkit.ExecutionFailed, wantIDs: 1},
		{name: "command failure", paths: []string{"path"}, uid: 1000, runErr: errors.New("failed"), wantState: hostreqkit.ExecutionFailed, wantCalls: 1, wantIDs: 1},
		{name: "repair", paths: []string{"path"}, uid: 1000, wantState: hostreqkit.ExecutionApplied, wantApplied: true, wantCalls: 1, wantIDs: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			scans, idCalls := 0, 0
			var gotCommand []string
			status, err := Apply(hostreqkit.ItemStatus{SupportClass: hostreqkit.SupportSupported}, hostreqkit.EnsureOptions{DryRun: tc.dryRun}, func() ([]string, error) {
				scans++
				return tc.paths, nil
			}, func() (int, int) { idCalls++; return tc.uid, 1001 }, func(_ string, name string, args []string, _ hostreqkit.EnsureOptions) error {
				gotCommand = append([]string{name}, args...)
				return tc.runErr
			}, policy)
			if err != nil || status.ExecutionState != tc.wantState || status.Applied != tc.wantApplied {
				t.Fatalf("Apply() = %+v, %v", status, err)
			}
			if scans != 1 || idCalls != tc.wantIDs || len(gotCommand) > 0 && tc.wantCalls != 1 {
				t.Fatalf("scans=%d ids=%d command=%v", scans, idCalls, gotCommand)
			}
			if tc.wantCalls == 0 && len(gotCommand) != 0 {
				t.Fatalf("unexpected command %v", gotCommand)
			}
			if tc.wantCalls == 1 && !reflect.DeepEqual(gotCommand, []string{"chown", "-h", "1000:1001", "path"}) {
				t.Fatalf("command = %v", gotCommand)
			}
		})
	}
}
