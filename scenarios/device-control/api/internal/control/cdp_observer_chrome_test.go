package control

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestObserveCDPAgainstLiveChrome proves the console/network observer against a
// real DevTools endpoint, not only a fixture: it launches headless Chrome on a
// page that logs and issues a (failing) request on an interval, then reads the
// page's console and requests over CDP. It is skipped when no Chrome is
// installed, so it never fails a machine without one.
func TestObserveCDPAgainstLiveChrome(t *testing.T) {
	chrome := ""
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			chrome = path
			break
		}
	}
	if chrome == "" {
		t.Skip("no Chrome/Chromium on PATH")
	}
	// Chrome's profile is not t.TempDir: Chrome keeps writing it while it shuts
	// down, which races the framework's strict RemoveAll. Own it and clean it
	// best-effort after the process is reaped.
	profile, err := os.MkdirTemp("", "dc-cdp-chrome-")
	require.NoError(t, err)
	t.Cleanup(func() {
		for i := 0; i < 20; i++ {
			if os.RemoveAll(profile) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	page := filepath.Join(profile, "page.html")
	require.NoError(t, os.WriteFile(page, []byte(`<html><body><script>
setInterval(function(){ console.log('live-marker'); fetch('http://127.0.0.1:9/nope').catch(function(){}); }, 300);
</script></body></html>`), 0o644))

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--no-sandbox", "--disable-gpu",
		"--remote-debugging-port=0", "--user-data-dir="+profile,
		"--no-first-run", "--no-default-browser-check", "file://"+page)
	require.NoError(t, cmd.Start())
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		time.Sleep(300 * time.Millisecond)
	}()

	endpoint := ""
	portFile := filepath.Join(profile, "DevToolsActivePort")
	for i := 0; i < 200 && endpoint == ""; i++ {
		if data, err := os.ReadFile(portFile); err == nil {
			if port := strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0]); port != "" {
				endpoint = "http://127.0.0.1:" + port
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NotEmpty(t, endpoint, "Chrome did not expose a remote-debugging port")

	wsURL := ""
	for i := 0; i < 100 && wsURL == ""; i++ {
		if resolved, err := resolveCDPWebSocketURL(ctx, endpoint); err == nil {
			wsURL = resolved
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	require.NotEmpty(t, wsURL, "Chrome exposed no page target")

	seen := map[string]bool{}
	obsCtx, obsCancel := context.WithCancel(ctx)
	defer obsCancel()
	err = observeCDP(obsCtx, wsURL, []string{"Runtime.enable", "Network.enable", "Log.enable"}, func(observation CDPObservation) error {
		seen[observation.Modality] = true
		if seen["console"] && seen["network"] {
			obsCancel()
			return errObservationStreamClosed
		}
		return nil
	})
	require.True(t, err == nil || errors.Is(err, errObservationStreamClosed), "observe: %v", err)
	require.True(t, seen["console"], "expected a live console event from Chrome")
	require.True(t, seen["network"], "expected a live network event from Chrome")
}
