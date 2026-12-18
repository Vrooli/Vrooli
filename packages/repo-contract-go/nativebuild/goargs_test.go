package nativebuild

import (
	"os"
	"strings"
	"testing"
)

func TestNativeBuildArgsPreserveLinkerFlags(t *testing.T) {
	src, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"-ldflags", "-s -w"}, {"-ldflags=-s -w"}} {
		original := strings.Join(args, " ")
		got, err := GoArgs(src, "out", ".", args)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(got, " ")
		if !strings.HasPrefix(joined, "build "+original) || strings.Count(joined, "-ldflags") != 1 ||
			!strings.HasSuffix(joined, " -trimpath -buildvcs=false -o out .") ||
			!strings.Contains(joined, "-X github.com/vrooli/vrooli/internal/buildinfo.RuntimeHomeSnapshotBase64=") ||
			strings.Join(args, " ") != original {
			t.Fatal("expected one layout flag without mutating the input build")
		}
	}
}

func TestDesktopReleaseSymbolsRespectComponentPolicy(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, dir string
		flags     []string
		stripped  bool
	}{
		{"default", root, nil, true},
		{"explicit debug", root, []string{"-ldflags", "-w=false"}, false},
		{"explicit release", root, []string{"-ldflags=-s -w"}, true},
		{"external source", t.TempDir(), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := GoArgs(tc.dir, "out", ".", tc.flags)
			if err != nil {
				t.Fatal(err)
			}
			n := strings.Count(strings.Join(cmd, " "), "-s -w")
			if n > 1 || (n == 1) != tc.stripped {
				t.Fatalf("unexpected symbol policy (%d strip flags)", n)
			}
		})
	}
}
