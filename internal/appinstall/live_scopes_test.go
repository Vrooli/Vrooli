package appinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/applist"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

func liveScopeDesktop(t *testing.T, scopes map[string]string) (root, pin string) {
	t.Helper()
	repo, bundle := t.TempDir(), t.TempDir()
	repocontracttest.WriteRepoContract(t, repo, "scenarios")
	key := releasetest.NewKey(t)
	anchor := filepath.Join(repo, "install", "vrooli-release.pub")
	if err := os.MkdirAll(filepath.Dir(anchor), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(anchor, key.PublicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(bundle, "catalog")
	pin, err := applist.StageDesktop(context.Background(), applist.DesktopStage{
		Root: repo, Out: root, OS: runtime.GOOS, Arch: runtime.GOARCH,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "desktop.v1.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var layout applist.DesktopLayout
	if err := json.Unmarshal(raw, &layout); err != nil {
		t.Fatal(err)
	}
	layout.LiveReadScopes = scopes
	raw, err = json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return root, hex.EncodeToString(sum[:])
}

func withDesktopPin(t *testing.T, pin string) {
	t.Helper()
	previous := applist.DesktopLayoutSHA256
	applist.DesktopLayoutSHA256 = pin
	t.Cleanup(func() { applist.DesktopLayoutSHA256 = previous })
}

func TestOpenDesktopScopesReadsPinnedLiveReadScope(t *testing.T) {
	root, pin := liveScopeDesktop(t, map[string]string{"demo": "demo:read"})
	withDesktopPin(t, pin)

	scopes, err := OpenDesktopScopes(root)
	if err != nil {
		t.Fatal(err)
	}
	if scope, ok := scopes.LiveReadScope("demo"); !ok || scope != "demo:read" {
		t.Fatalf("demo live read scope = %q, %v; want demo:read", scope, ok)
	}
	if scope, ok := scopes.LiveReadScope("other"); ok || scope != "" {
		t.Fatalf("unknown live read scope = %q, %v; want undeclared", scope, ok)
	}
}

func TestOpenDesktopScopesRejectsMissingOrMalformedPins(t *testing.T) {
	root, _ := liveScopeDesktop(t, map[string]string{"demo": "demo:read"})
	for name, pin := range map[string]string{
		"missing pin":    "",
		"malformed pin":  "not-a-fingerprint",
		"mismatched pin": strings.Repeat("0", 64),
	} {
		t.Run(name, func(t *testing.T) {
			withDesktopPin(t, pin)
			if _, err := OpenDesktopScopes(root); err == nil {
				t.Fatal("desktop scopes accepted a missing or malformed pin")
			}
		})
	}
}
