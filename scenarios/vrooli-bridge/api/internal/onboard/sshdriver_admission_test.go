package onboard

import (
	"context"
	"strings"
	"testing"

	"vrooli-bridge/internal/onboard/ssh"
)

func TestAdmissionProbeUsesCandidateRouteSourceNotSSHConnection(t *testing.T) {
	command, err := admissionProbeCommand("http://192.168.1.173:18767", "VBADMISSION=")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, "ip route get") || !strings.Contains(command, "route -n get") || !strings.Contains(command, "ipconfig getifaddr") || !strings.Contains(command, "host='192.168.1.173'") {
		t.Fatalf("probe does not derive route source: %s", command)
	}
	if strings.Contains(command, "SSH_CONNECTION") {
		t.Fatalf("probe used SSH_CONNECTION: %s", command)
	}
}

func TestWindowsAdmissionProbeUsesRouteSourceAndCurlExitClassification(t *testing.T) {
	command, err := windowsAdmissionProbeCommand("http://192.168.1.173:18767", "VBADMISSION=")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"powershell.exe -NoProfile -NonInteractive",
		"System.Net.Sockets.AddressFamily]::InterNetwork",
		"LocalEndPoint.Address.IPAddressToString",
		"curl.exe",
		"http://192.168.1.173:18767/health",
		"VBADMISSION=",
		"$cat='dns'",
		"$cat='tcp'",
		"$cat='timeout'",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("windows admission probe missing %q:\n%s", want, command)
		}
	}
	if strings.Contains(command, "SSH_CONNECTION") {
		t.Fatalf("windows probe used SSH_CONNECTION: %s", command)
	}
	if _, err := windowsAdmissionProbeCommand("not a url", "VBADMISSION="); err == nil {
		t.Fatal("windows admission probe accepted invalid endpoint")
	}
}

func TestProbeEndpointFallsBackToWindowsProbeOnlyWhenPOSIXHasNoEvidence(t *testing.T) {
	var commands []string
	driver := &sshDriver{stream: func(_ context.Context, _ ssh.ConnectionConfig, command string, opts ssh.StreamOptions) (ssh.Result, error) {
		commands = append(commands, command)
		if len(commands) == 1 {
			return ssh.Result{ExitCode: 1}, nil
		}
		if opts.OnStdoutLine != nil {
			opts.OnStdoutLine("VBADMISSION=passed|192.168.1.50|curl-exit-0")
		}
		return ssh.Result{ExitCode: 0}, nil
	}}
	result, err := driver.ProbeEndpoint(context.Background(), Conn{}, "http://192.168.1.173:18767")
	if err != nil {
		t.Fatalf("ProbeEndpoint: %v", err)
	}
	if len(commands) != 2 || !strings.Contains(commands[1], "curl.exe") {
		t.Fatalf("commands = %#v", commands)
	}
	if result.Category != AdmissionPassed || result.SourceIP != "192.168.1.50" {
		t.Fatalf("result = %+v", result)
	}
}
