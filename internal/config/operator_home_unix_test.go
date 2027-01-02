//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOperatorHomePrincipalPreservesActualOwnerAndGuards(t *testing.T) {
	dir := t.TempDir()
	info, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := PrivatePathOwner(dir, info)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OperatorHomePrincipal(dir, info)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("principal = %q, want native owner %q", got, want)
	}
	if _, err := OperatorHomePrincipal(dir, nil); err == nil {
		t.Fatal("nil home identity accepted")
	}

	link := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	linkInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OperatorHomePrincipal(link, linkInfo); err == nil {
		t.Fatal("aliased home accepted")
	}

	other := filepath.Join(dir, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OperatorHomePrincipal(other, info); err == nil {
		t.Fatal("replaced home identity accepted")
	}
}
