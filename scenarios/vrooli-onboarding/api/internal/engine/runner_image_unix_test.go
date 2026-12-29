//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateRunnerRejectsRedirectedAccountBeforeCreation(t *testing.T) {
	store := runnerTestAccount(t)
	external := t.TempDir()
	if err := os.Symlink(external, store); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closePreparedRunner)
	if err := PrepareRunner(); err == nil {
		t.Fatal("accepted a redirected profile")
	}
	if entries, err := os.ReadDir(external); err != nil || len(entries) != 0 {
		t.Fatalf("wrote into an unrelated account: %v, %v", entries, err)
	}
}

func TestPrivateRunnerRejectsUnsafeFiles(t *testing.T) {
	for _, name := range []string{"image", ".runner.partial", ".runner.lock", "run.log"} {
		for _, link := range []string{"symlink", "hardlink"} {
			t.Run(name+"/"+link, func(t *testing.T) {
				runnerTestAccount(t)
				image := fixtureImage(t, "release")
				external := filepath.Join(t.TempDir(), "unrelated")
				if err := os.WriteFile(external, []byte("untouched"), 0o700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(image.dir, name)
				switch name {
				case "image":
					path = filepath.Join(image.dir, runnerFileName(image.digest))
				case "run.log":
					var err error
					path, err = runnerJournalFile("run", ".log")
					if err != nil {
						t.Fatal(err)
					}
				}
				makeLink := os.Symlink
				if link == "hardlink" {
					makeLink = os.Link
				}
				if err := makeLink(external, path); err != nil {
					t.Fatal(err)
				}
				if name == "run.log" {
					if f, err := applyRunnerLog("run"); err == nil {
						_ = f.Close()
						t.Fatal("allowed runner output to an unrelated file")
					}
				} else {
					refuseImage(t, image)
				}
				if _, err := os.Lstat(path); err != nil {
					t.Fatalf("removed an untrusted path: %v", err)
				}
				if data, err := os.ReadFile(external); err != nil || string(data) != "untouched" {
					t.Fatalf("changed unrelated file: %q, %v", data, err)
				}
			})
		}
	}
}

func TestPrivateRunnerRefusesBroaderAccess(t *testing.T) {
	runnerTestAccount(t)
	image := fixtureImage(t, "release")
	info := admitImage(t, image, "release")
	path := filepath.Join(image.dir, info.Name())
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	refuseImage(t, image)
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(image.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	refuseImage(t, image)
}
