//go:build rehearsal && linux

package rehearsal

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
)

// tree is every file and folder below dir, with what it holds and whether it
// may be run. A folder that isn't there holds nothing.
func tree(t testing.TB, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return out
	}
	check(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		name, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			out[name] = "folder"
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		out[name] = fmt.Sprintf("%d bytes, %x, run: %v", len(raw), sha256.Sum256(raw), err == nil && info.Mode()&0o100 != 0)
		return err
	}))
	return out
}

// same names each file that differs.
func (t *town) same(what string, want, got map[string]string) {
	t.Helper()
	if maps.Equal(want, got) {
		return
	}
	for name, holds := range want {
		if got[name] != holds {
			t.Errorf("%s: %q should be %s, and is %q", what, name, holds, got[name])
		}
	}
	for name := range got {
		if want[name] == "" {
			t.Errorf("%s: %q should not be there", what, name)
		}
	}
}

// awkward fills a folder with what real folders hold.
func awkward(t testing.TB, dir string) {
	t.Helper()
	noise := make([]byte, 3<<20)
	chance := rand.New(rand.NewPCG(7, 0))
	for i := range noise {
		noise[i] = byte(chance.Uint32())
	}
	check(t, os.MkdirAll(filepath.Join(dir, "deep/er/still"), 0o700))
	for name, holds := range map[string][]byte{
		"input.txt": []byte("one\ntwo\n"), "empty": nil, "noise.bin": noise, ".hidden": []byte("kept\n"),
		"deep/er/still/a name with spaces, ü and 日本.txt": []byte("found\n"), "gone soon": []byte("x"),
	} {
		check(t, os.WriteFile(filepath.Join(dir, name), holds, 0o600))
	}
	check(t, os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\ntr a-z A-Z < input.txt > result.txt\n"), 0o700))
}

// A task takes its folder to a rented computer, and what it made there is home
// before that computer ends.
func TestFilesThereAndBack(real *testing.T) {
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	sent, home, copied := filepath.Join(p.dir, "project"), filepath.Join(p.dir, "results"), filepath.Join(p.dir, "expected")
	awkward(p, sent)
	awkward(p, copied)
	before := tree(p, sent)
	const work = `./run.sh && mkdir made && cp result.txt "made/a copy.txt" && rm "gone soon" && echo more >> input.txt`
	here := exec.Command("/bin/sh", "-c", work)
	here.Dir = copied
	if out, err := here.CombinedOutput(); err != nil {
		p.Fatalf("the same work here: %v %s", err, out)
	}

	spec := command("Website tests", &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte, Expected: durationpb.New(10 * time.Minute), Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, "/bin/sh", "-c", work)
	spec.When = &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}
	spec.Files = &tasksv1.Files{SendPath: sent, ReturnPath: home}
	task, _ := p.rentFor(spec)
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_DONE, 2*time.Minute)
	p.receipt(task.GetComputerId(), 3*time.Minute)
	files := p.task(task.GetId()).GetSpec().GetFiles()
	if files.GetState() != "home" {
		p.Errorf("the computer is gone, and the files are %v", files)
	}
	p.same("what came home", tree(p, copied), tree(p, home))
	p.same("the folder that was sent", before, tree(p, sent))
	p.agree()
}
