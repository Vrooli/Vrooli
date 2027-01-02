//go:build !windows

package main

import (
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	creackpty "github.com/creack/pty/v2"
)

// Run the same archive and watcher assertions against the actual terminal UI.
// A scripted "run" accepts flags that the interactive CLI can reject.
func TestNativeOpenCodeInteractiveRecovery(t *testing.T) {
	requireLocalPTY(t)
	nativeOpenCodeRecovery(t, func(t *testing.T, cmd *exec.Cmd, prompt string) {
		cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor")
		term, err := creackpty.StartWithSize(cmd, &creackpty.Winsize{Rows: 36, Cols: 110})
		if err != nil {
			t.Fatal(err)
		}
		defer term.Close()
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		output := make(chan string)
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			defer close(output)
			buf := make([]byte, 8192)
			for {
				n, err := term.Read(buf)
				if n > 0 {
					select {
					case output <- string(buf[:n]):
					case <-stop:
						return
					}
				}
				if err != nil {
					return
				}
			}
		}()
		waitFor := func(marker string) {
			t.Helper()
			timeout := time.NewTimer(15 * time.Second)
			defer timeout.Stop()
			var tail string
			for {
				select {
				case chunk, ok := <-output:
					if !ok {
						t.Fatalf("terminal exited before displaying %q, last frame %q", marker, tail)
					}
					tail += chunk
					if strings.Contains(tail, marker) {
						return
					}
					if len(tail) > 4096 {
						tail = tail[len(tail)-4096:]
					}
				case <-timeout.C:
					t.Fatalf("terminal did not display %q, last frame %q", marker, tail)
				}
			}
		}
		// The CLI can spend several seconds initializing its database on first launch.
		waitFor("Local")
		if _, err := io.WriteString(term, prompt); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
		if _, err := io.WriteString(term, "\r"); err != nil {
			t.Fatal(err)
		}
		if prompt == "hello-fixture-957" {
			waitFor("answer-fixture-274")
		} else if prompt == "third-fixture-381" {
			waitFor("third-answer-829")
		} else {
			waitFor("continued-fixture-527")
		}
		// The title request can echo the fixture answer before the assistant
		// message is committed. Keep draining frames during the final writes.
		settle := time.NewTimer(3 * time.Second)
		defer settle.Stop()
		for {
			select {
			case _, ok := <-output:
				if !ok {
					t.Fatal("unexpected terminal exit")
				}
			case <-settle.C:
				return
			}
		}
	})
}
