package releaseinstall

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/config"
)

func TestFullSetupValidateAncestorsAccountHomeBoundary(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "bin")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "tool")
	if err := os.WriteFile(path, []byte("material\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("system-home-accepted-children-stay-private", func(t *testing.T) {
		var homeCalls, ownerCalls []string
		err := validateTransitionAncestors(home, []string{root}, path,
			func(candidate string, _ os.FileInfo, got string) error {
				homeCalls = append(homeCalls, candidate)
				if candidate != home || got != principal {
					t.Fatalf("account home check = %q %q", candidate, got)
				}
				return nil
			},
			func(candidate string, _ os.FileInfo) (string, error) {
				ownerCalls = append(ownerCalls, candidate)
				if candidate == home {
					return "sid:S-1-5-18", nil
				}
				return principal, nil
			})
		if err != nil {
			t.Fatal(err)
		}
		if len(homeCalls) != 1 || homeCalls[0] != home {
			t.Fatalf("account home checks = %v", homeCalls)
		}
		if len(ownerCalls) != 1 || ownerCalls[0] != root {
			t.Fatalf("descendant owner checks = %v", ownerCalls)
		}
	})

	t.Run("system-owned-descendant-refused", func(t *testing.T) {
		var homeCalls []string
		err := validateTransitionAncestors(home, []string{root}, path,
			func(candidate string, _ os.FileInfo, _ string) error {
				homeCalls = append(homeCalls, candidate)
				return nil
			},
			func(candidate string, _ os.FileInfo) (string, error) {
				if candidate == root {
					return "sid:S-1-5-18", nil
				}
				return principal, nil
			})
		if err == nil || !strings.Contains(err.Error(), "owned by sid:S-1-5-18") {
			t.Fatalf("descendant ownership error = %v", err)
		}
		if len(homeCalls) != 1 || homeCalls[0] != home {
			t.Fatalf("account home checks = %v", homeCalls)
		}
	})

	t.Run("rejected-account-home-refused", func(t *testing.T) {
		rejected := errors.New("profile owner changed")
		err := validateTransitionAncestors(home, []string{root}, path,
			func(candidate string, _ os.FileInfo, _ string) error {
				if candidate != home {
					t.Fatalf("account home check = %q", candidate)
				}
				return rejected
			},
			func(string, os.FileInfo) (string, error) {
				t.Fatal("descendant ownership must not be reached")
				return "", nil
			})
		if !errors.Is(err, rejected) {
			t.Fatalf("account home refusal = %v", err)
		}
	})
}
