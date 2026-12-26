package host

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Run in an interactive Windows session with DEVICE_CONTROL_TEST_UIA=1.
// The only window targeted is the fixture process created by this test.
func TestWindowsUIALiveEditor(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-NAT-03]
	if os.Getenv("DEVICE_CONTROL_TEST_UIA") != "1" {
		t.Skip("requires an interactive Windows session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	editor := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", `
 Add-Type -AssemblyName System.Windows.Forms
 $form=[System.Windows.Forms.Form]::new()
 $form.Text='Device Control UIA fixture'
 $box=[System.Windows.Forms.TextBox]::new()
 $box.AccessibleName='Fixture editor'
 $box.Text='before'
 $form.Controls.Add($box)
 $secret=[System.Windows.Forms.TextBox]::new()
 $secret.AccessibleName='Private fixture'
 $secret.UseSystemPasswordChar=$true
 $secret.Text='sentinel password'
 $secret.Top=40
 $form.Controls.Add($secret)
 [System.Windows.Forms.Application]::Run($form)`)
	require.NoError(t, editor.Start())
	defer func() { cancel(); _ = editor.Wait() }()
	pid := uint32(editor.Process.Pid)
	run := func(cmd []string) ([]byte, error) { return exec.CommandContext(ctx, cmd[0], cmd[1:]...).Output() }
	var window string
	require.Eventually(t, func() bool {
		out, err := run(windowsApplicationForProcessCommand(pid))
		if err != nil {
			return false
		}
		apps, err := decodeWindowsApplications(out)
		if err != nil || len(apps) != 1 || apps[0].ProcessID != pid || apps[0].Name != "Device Control UIA fixture" {
			return false
		}
		window = apps[0].RuntimeID
		return validRuntimeID(window)
	}, 15*time.Second, 250*time.Millisecond)
	out, err := run(windowsSemanticCommand(window, pid))
	require.NoError(t, err)
	require.NotContains(t, string(out), "sentinel password")
	require.NotContains(t, string(out), "Private fixture")
	records, err := decodeWindowsElements(out)
	require.NoError(t, err)
	var e windowsElement
	for _, record := range records {
		if record.Editable && record.Value == "before" {
			require.Empty(t, e.runtimeID)
			e = windowsElement{runtimeID: record.RuntimeID, windowRuntimeID: window}
		}
	}
	require.True(t, validRuntimeID(e.runtimeID))
	err = runInput(ctx, windowsSetTextCommand(e, pid+1), "wrong process")
	require.Error(t, err)
	out, err = run(windowsReadTextCommand(e, pid))
	require.NoError(t, err)
	require.JSONEq(t, `"before"`, string(out))
	err = runInput(ctx, windowsSetTextCommand(e, pid), "quoted ’ +%^{TAB} 東京")
	require.NoError(t, err)
	out, err = run(windowsReadTextCommand(e, pid))
	require.NoError(t, err)
	require.JSONEq(t, `"quoted ’ +%^{TAB} 東京"`, string(out))
}
