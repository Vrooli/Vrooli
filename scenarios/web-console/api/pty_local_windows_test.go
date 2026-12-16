//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"web-console/internal/pty"
)

func TestConPTYChildReadsSessionEnvironment(t *testing.T) {
	requireLocalPTY(t)
	t.Setenv("wc_probe_value", "parent")
	t.Setenv("api_port", "12345")
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	terminal, err := defaultPTYFactory(pty.LaunchSpec{
		Shell: shell, WorkingDir: t.TempDir(), Cols: 120, Rows: 25,
		Env: map[string]string{"WC_PROBE_VALUE": "pane-ready-48391"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	defer terminal.Kill()
	result := make(chan error, 1)
	go func() {
		var output bytes.Buffer
		buf := make([]byte, 4096)
		for {
			n, err := terminal.Read(buf)
			output.Write(buf[:n])
			if bytes.Contains(output.Bytes(), []byte("pane-ready-48391")) {
				result <- nil
				return
			}
			if err != nil {
				result <- err
				return
			}
			if output.Len() > 8192 {
				output.Next(output.Len() - 4096)
			}
		}
	}()
	// Only a running child with an isolated environment can print the marker.
	if err := terminal.WriteInput([]byte("if not defined API_PORT echo %WC_PROBE_VALUE%\r"), pty.KindKeystroke); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ConPTY child never reported its pane environment")
	}
}
