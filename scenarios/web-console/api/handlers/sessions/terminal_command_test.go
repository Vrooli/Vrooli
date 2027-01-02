package sessions

import "testing"

func TestOpenCodeExecutableToken(t *testing.T) {
	for shell, want := range map[string]string{
		"/bin/bash":                   `"$WC_OPENCODE_BINARY"`,
		"pwsh":                        `& "$env:WC_OPENCODE_BINARY"`,
		`C:\Windows\PowerShell.exe`:   `& "$env:WC_OPENCODE_BINARY"`,
		`C:\Windows\System32\CMD.EXE`: `"%WC_OPENCODE_BINARY%"`,
	} {
		if got := openCodeExecutableToken(shell); got != want {
			t.Errorf("%s: got %q, want %q", shell, got, want)
		}
	}
}
