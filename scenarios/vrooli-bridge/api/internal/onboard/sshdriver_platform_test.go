package onboard

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"vrooli-bridge/internal/onboard/ssh"
)

func TestPlatformProbeCommandSupportsWindowsOpenSSH(t *testing.T) {
	posix := platformProbeCommand()
	require.Contains(t, posix, "uname -s")
	require.NotContains(t, posix, "powershell.exe")

	windows := windowsPlatformProbeCommand()
	require.Contains(t, windows, "powershell.exe -NoProfile -NonInteractive")
	require.Contains(t, windows, "RuntimeInformation")
	require.Contains(t, windows, "VBPLATFORM=windows/")
	require.NotContains(t, strings.ToLower(windows), "processor_architecture")
}

func TestRemoteScriptPathUsesWindowsHomeRelativePowerShellPath(t *testing.T) {
	path, err := remoteScriptPath("windows")
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(path, ".ps1"))
	require.NotContains(t, path, "/")
	require.NotContains(t, path, "\\")
}

func TestWindowsShipCommandsExtractInPlace(t *testing.T) {
	extract := buildTreeExtractCommand(`C:\Users\node\Vrooli`, "windows")
	require.Contains(t, extract, "powershell.exe -NoProfile -NonInteractive")
	require.Contains(t, extract, "tar.exe -xzUf - -C $dest")
	require.NotContains(t, extract, "chmod")
	// The checkout is never moved aside: node-owned ignored data lives in it.
	require.NotContains(t, extract, "Move-Item -Force -LiteralPath $dest")
	probe := buildTreeProbeCommand(`C:\Users\node\Vrooli`, "windows")
	require.Contains(t, probe, syncDestMarker)
	require.Contains(t, buildTreeInventoryCommand("", "windows"), "SHA256")
	for _, command := range []string{buildTreeInventoryCommand("", "windows"), buildTreeListCommand("", "windows", listCommitted)} {
		require.Equal(t, 2, strings.Count(command, `"`), "a double quote inside would end the command")
	}
	require.NotContains(t, buildTreeDeleteCommand("", "windows"), `"`+"'")
}

func TestWindowsArtifactPathsAndValidationUseAbsolutePaths(t *testing.T) {
	dir := `C:\Users\node\AppData\Local\Vrooli\Bridge\bootstrap\artifacts-test`
	path := remoteArtifactPath(dir, "vrooli.exe", "windows")
	require.Equal(t, dir+`\vrooli.exe`, path)
	require.True(t, validRemotePath(path, "windows"))
	command := windowsArtifactFinaliseCommand(RemoteArtifacts{
		Vrooli:    path,
		BridgeCLI: remoteArtifactPath(dir, "bridge.exe", "windows"),
		Agent:     remoteArtifactPath(dir, "agent.exe", "windows"),
	})
	require.Contains(t, command, "Test-Path")
}

func TestBootstrapRemoteCommandUsesPOSIXShellAndKeepsSecretOnStdin(t *testing.T) {
	command := bootstrapRemoteCommand(NodePlatform{OS: "linux"}, "/tmp/bootstrap.sh", []string{
		"--control-plane-url", "http://cp:18767", "--node-name", "node 'one'",
	})
	require.Contains(t, command, "IFS= read -r __vb_code")
	require.Contains(t, command, `export BRIDGE_PAIRING_CODE="$__vb_code"`)
	require.Contains(t, command, "exec sh '/tmp/bootstrap.sh'")
	require.NotContains(t, command, "bash")
	require.Contains(t, command, `'--node-name' 'node '"'"'one'"'"''`)

	windows := bootstrapRemoteCommand(NodePlatform{OS: "windows"}, "bootstrap.ps1", []string{"--control-plane-url", "http://cp:18767"})
	require.Contains(t, windows, `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "bootstrap.ps1"`)
	require.Contains(t, windows, `"--control-plane-url" "http://cp:18767"`)
}

func TestWindowsNodeCLICommandUsesPowerShellAndQuotesArguments(t *testing.T) {
	command := windowsNodeCLICommand([]string{"credentials", "store", "status", "--format", "json"})
	require.Contains(t, command, "powershell.exe -NoProfile -NonInteractive")
	require.Contains(t, command, "Join-Path $env:USERPROFILE '.vrooli\\bin\\vrooli.exe'")
	require.Contains(t, command, "'credentials' 'store' 'status' '--format' 'json'")
	require.Contains(t, command, "exit $LASTEXITCODE")

	quoted := windowsNodeCLICommand([]string{"arg'with'quotes"})
	require.Contains(t, quoted, "'arg''with''quotes'")
	doubleQuoted := windowsNodeCLICommand([]string{`arg "quoted"`})
	require.Contains(t, doubleQuoted, `'arg \"quoted\"'`)
}

func TestWindowsPowerShellArgsUseCreateProcessQuoting(t *testing.T) {
	args := windowsPowerShellArgs([]string{`C:\Users\me\Vrooli\`, `say "hi"`})
	require.Contains(t, args, `"C:\Users\me\Vrooli\\"`)
	require.Contains(t, args, `"say \"hi\""`)
}

func TestRunNodeCLIWindowsUsesPowerShellAndCarriesSecretsOnStdin(t *testing.T) {
	var gotCommand string
	var gotStdin []byte
	driver := &sshDriver{stream: func(_ context.Context, _ ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
		gotCommand = command
		gotStdin = append([]byte(nil), opts.Stdin...)
		opts.OnStdoutLine(`{"initialized":true}`)
		return ssh.Result{ExitCode: 3, Stderr: "fixture stderr"}, nil
	}}
	stdin := []byte("passphrase-through-stdin\n")
	result, err := driver.RunNodeCLI(context.Background(), Conn{Host: "win-node", Port: 22, User: "owner"},
		NodePlatform{OS: "windows", Arch: "amd64"},
		[]string{"credentials", "store", "status", "--format", "json"}, stdin)
	require.NoError(t, err)
	require.Equal(t, 3, result.ExitCode)
	require.Equal(t, `{"initialized":true}`+"\n", result.Stdout)
	require.Equal(t, "fixture stderr", result.Stderr)
	require.Contains(t, gotCommand, "powershell.exe -NoProfile -NonInteractive")
	require.Contains(t, gotCommand, "'credentials' 'store' 'status' '--format' 'json'")
	require.NotContains(t, gotCommand, "passphrase-through-stdin")
	require.Equal(t, "passphrase-through-stdin\n", string(gotStdin))
	for _, b := range stdin {
		require.Zero(t, b, "the caller's stdin slice is zeroed after the command")
	}
}
