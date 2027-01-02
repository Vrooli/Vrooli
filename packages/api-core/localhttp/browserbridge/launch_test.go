package browserbridge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBrowserLaunchDisclosesOnlyPrivatePath(t *testing.T) {
	for _, action := range []string{"accepted", "expired", "canceled", "opener_missing"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			opened := make(chan struct{})
			session := Session{url: "http://private.localhost:1234/_vrooli/open#secret", done: make(chan struct{}), opened: opened}
			var file string
			err := session.launch(ctx, func(path string) *exec.Cmd {
				file = path
				data, err := os.ReadFile(path)
				if err != nil || !strings.Contains(string(data), session.url) {
					t.Fatalf("handoff link not readable: %v", err)
				}
				for _, item := range []string{filepath.Dir(path), path} {
					stat, err := os.Stat(item)
					if err != nil || (runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0) {
						t.Fatal("handoff should be private")
					}
				}
				cmd := desktopOpener(path)
				if strings.Contains(strings.Join(cmd.Args, " "), "secret") || cmd.Args[len(cmd.Args)-1] != path {
					t.Fatal("opener arguments should only contain the path to the link")
				}
				switch action {
				case "accepted":
					close(opened)
				case "expired":
					close(session.done)
				case "canceled":
					cancel()
				default:
					return exec.Command(filepath.Join(filepath.Dir(path), "unknown"))
				}
				return exec.Command(os.Args[0], "-test.run=^$")
			})
			if (err == nil) != (action == "accepted") {
				t.Fatalf("unexpected launch result: %v", err)
			}
			if file == "" {
				t.Fatal("no launch attempt")
			}
			if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
				t.Fatal("launch directory survived handoff")
			}
		})
	}
}
