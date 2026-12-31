package retention

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSparseAndShared(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "sparse")
	if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, 1<<30); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(root, "shared")
	if err := os.WriteFile(shared, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(shared, shared+"2"); err != nil {
		t.Fatal(err)
	}
	allocation := newAllocation()
	b, ok, err := sizeExcluding(context.Background(), root, nil, allocation)
	info, _ := os.Stat(p)
	if err != nil || !ok || b != 1<<30+2 || *allocation != int64(info.Sys().(*syscall.Stat_t).Blocks)*512 {
		t.Fatalf("logical=%d single=%d err=%v", b, *allocation, err)
	}
}
