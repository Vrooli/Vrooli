package browserbridge

import (
	"context"
	"errors"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func desktopOpener(path string) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path)
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path)
	default:
		return exec.Command("xdg-open", path)
	}
}

// Pass a private, short-lived file to the OS. A URL argument would put a
// working credential in the process list, including the browser's arguments.
func (s *Session) launch(ctx context.Context, opener func(string) *exec.Cmd) error {
	dir, err := os.MkdirTemp("", "vrooli-open-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "index.html")
	body := `<!doctype html><meta charset="utf-8"><meta name="referrer" content="no-referrer"><meta http-equiv="refresh" content="0;url=` + html.EscapeString(s.URL()) + `"><title>Opening Vrooli</title>`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		return err
	}

	// A desktop opener may remain running for the lifetime of the browser.
	// Reap the helper without tying the browser's lifetime to this terminal.
	cmd := opener(path)
	if err := cmd.Start(); err != nil {
		return err
	}
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	for {
		select {
		case err := <-exit:
			if err != nil {
				return err
			}
		case <-s.opened:
			return nil
		case <-s.done:
			return errors.New("private link expired before it was opened")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
