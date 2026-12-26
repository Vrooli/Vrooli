package dnsresolution

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func TestSetupPrivilegeWorkerOwnsFixedDNSWritesAndRefresh(t *testing.T) {
	oldLookPath, oldRun, oldTemp, oldElevation := hostreqkit.LookPathFn, hostreqkit.RunCommandFn, hostreqkit.WriteTempFileFn, hostreqkit.ElevationFactsFn
	t.Cleanup(func() {
		hostreqkit.LookPathFn, hostreqkit.RunCommandFn = oldLookPath, oldRun
		hostreqkit.WriteTempFileFn, hostreqkit.ElevationFactsFn = oldTemp, oldElevation
	})
	hostreqkit.ElevationFactsFn = func() hostreqkit.ElevationFacts { return hostreqkit.ElevationFacts{Platform: "linux", Elevated: true} }
	hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	var content string
	hostreqkit.WriteTempFileFn = func(value string) (string, error) {
		content = value
		return "/tmp/dns-resolution-test.conf", nil
	}
	var commands []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		if opts.Context == nil {
			t.Fatal("worker dropped setup context")
		}
		commands = append(commands, name+" "+strings.Join(args, " "))
		if name == "systemctl" {
			return errors.New("restart refused")
		}
		if name == "resolvectl" {
			return errors.New("flush failed")
		}
		return nil
	}
	warning, err := ApplyForSetupPrivilegeWorker(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if content != resolvedContent {
		t.Fatalf("root worker content = %q, want fixed DNS policy %q", content, resolvedContent)
	}
	want := []string{
		"mkdir -p " + resolvedConfigDir,
		"install -m 644 /tmp/dns-resolution-test.conf " + resolvedConfigPath,
		"systemctl restart systemd-resolved",
		"resolvectl flush-caches",
	}
	if !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands = %v, want %v", commands, want)
	}
	wantWarning := "config installed but systemd-resolved restart failed: restart refused"
	if warning != wantWarning {
		t.Fatalf("warning = %q, want %q", warning, wantWarning)
	}
}
