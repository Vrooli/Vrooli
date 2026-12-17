package cliinstall

import (
	"path/filepath"
	"testing"

	platformgo "github.com/vrooli/platform-go"
)

func TestStopRecordedWindowsTaskUsesSharedNativeUninstaller(t *testing.T) {
	original := uninstallNativeService
	defer func() { uninstallNativeService = original }()
	var captured []platformgo.NativeServiceOptions
	uninstallNativeService = func(options platformgo.NativeServiceOptions) (platformgo.NativeServiceResult, error) {
		captured = append(captured, options)
		return platformgo.NativeServiceResult{}, nil
	}
	path := filepath.Join("tasks", "vrooli-bridge-agent.xml")
	if err := stopRecordedService(InstallEntry{ServiceManager: "windows-service", ServiceName: "vrooli-bridge-agent", Path: path}); err != nil {
		t.Fatalf("stopRecordedService: %v", err)
	}
	if err := stopRecordedService(InstallEntry{ServiceManager: "windows-task", Path: path}); err != nil {
		t.Fatalf("stopRecordedService derived name: %v", err)
	}
	if len(captured) != 2 {
		t.Fatalf("uninstall calls = %d", len(captured))
	}
	for _, call := range captured {
		if call.Name != "vrooli-bridge-agent" || call.Path != path {
			t.Fatalf("uninstall options = %+v", call)
		}
	}
}
