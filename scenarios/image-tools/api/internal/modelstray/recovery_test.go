package modelstray

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"image-tools/internal/bootscratch"
)

type recoveryFixture struct {
	parents  []string
	attempts []string
}

func (f *recoveryFixture) AdoptionRecoveryParents(context.Context) ([]string, error) {
	return f.parents, nil
}
func (f *recoveryFixture) RecoverAdoptionDiskJob(_ context.Context, attempt, _ string, cleanup, finish func() error) error {
	f.attempts = append(f.attempts, attempt)
	if err := cleanup(); err != nil {
		return err
	}
	return finish()
}

func TestStartupAdoptionRecoveryUsesReceiptPathsAndBootOwnership(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	parent := filepath.Join(root, "cache")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	current := bootscratch.Identity{Machine: "11111111-1111-1111-1111-111111111111", Boot: "22222222-2222-2222-2222-222222222222"}
	old := bootscratch.Identity{Machine: current.Machine, Boot: "33333333-3333-3333-3333-333333333333"}
	makeStage := func(base, attempt string, owner bootscratch.Identity) string {
		t.Helper()
		p := filepath.Join(base, ".stray-adopt-"+attempt+"-x")
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		if err := bootscratch.Mark(p, ".stray-adopt-owner.json", owner); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "payload"), []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	id := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	stale := makeStage(parent, id, old)
	active := makeStage(parent, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", current)
	foreign := makeStage(outside, "cccccccc-cccc-cccc-cccc-cccccccccccc", old)
	alias := filepath.Join(root, "outside-link")
	if err := os.Symlink(outside, alias); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	f := &recoveryFixture{parents: []string{parent, parent, outside, alias, "relative"}}
	s := &Scanner{cfg: Config{Root: root}}
	if err := s.recoverPreviousBootAdoptions(context.Background(), current, f, f); err != nil {
		t.Fatal(err)
	}
	if len(f.attempts) != 1 || f.attempts[0] != id {
		t.Fatalf("attempts=%v", f.attempts)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale not removed: %v", err)
	}
	for _, p := range []string{active, foreign} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("protected path %s: %v", p, err)
		}
	}
}
