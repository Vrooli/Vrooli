package clock

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func TestSetupPrivilegeWorkerRunsOnlyFixedClockCommands(t *testing.T) {
	oldRun := hostreqkit.RunCommandFn
	t.Cleanup(func() { hostreqkit.RunCommandFn = oldRun })
	var got []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		if opts.Context == nil {
			t.Fatal("worker dropped setup context")
		}
		got = append(got, name+" "+strings.Join(args, " "))
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, method := range []hostreqkit.ClockSyncMethod{
		hostreqkit.ClockSyncHwclock,
		hostreqkit.ClockSyncNtpdate,
		hostreqkit.ClockSyncTimedatectl,
	} {
		if err := ApplyForSetupPrivilegeWorker(ctx, method); err != nil {
			t.Fatalf("ApplyForSetupPrivilegeWorker(%q): %v", method, err)
		}
	}
	want := []string{
		"hwclock -s",
		"ntpdate -s time.nist.gov",
		"timedatectl set-ntp true",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands = %v, want %v", got, want)
	}
	if err := ApplyForSetupPrivilegeWorker(ctx, hostreqkit.ClockSyncMethod("sh")); err == nil {
		t.Fatal("unsupported clock method unexpectedly succeeded")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unsupported method ran a command: %v", got)
	}
}
