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

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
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

// This computer goes off before a rental's time. Its files go to the computer
// that keeps watch, the watcher ends it, and they come home when this computer
// is back (PLAN "When your computer is off", step 2). The copy leaves ten
// minutes before the end, so the story waits about a quarter of an hour.
func TestFilesWaitOnTheWatcherWhileThisComputerIsOff(real *testing.T) { // [REQ:COMPUTEM-P0-006]
	p := ready(real)
	p.startMonitor()
	p.startKeeper()
	p.install.works.Store(true)
	p.watched()
	id := p.rented(small, "Graphics box", 13*time.Minute)
	first := p.joined(id)
	awkward(p, p.files(first))
	want := tree(p, p.files(first))
	var leaves, ends time.Time
	p.until("the copy to be ordered, with the watcher to take it", 2*time.Minute, func() bool {
		c := p.computer(id)
		plan, end := c.GetRental().GetFiles(), c.GetRental().GetEndsAt()
		if plan.GetWhileOff().GetWhere() != "watcher" || !plan.GetMeasuredAt().IsValid() || !plan.GetStartsAt().IsValid() {
			return false
		}
		leaves, ends = plan.GetStartsAt().AsTime(), end.AsTime()
		return true
	})
	p.listed()
	// Off from just before the files leave.
	time.Sleep(time.Until(leaves.Add(-15 * time.Second)))
	p.manager.kill()
	keptBridge.program.kill()

	waiting := func() bool {
		found := false
		_ = filepath.WalkDir(p.home("attic"), func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Name() == "noise.bin" {
				found = true
			}
			return nil
		})
		return found
	}
	p.until("the files to wait on Attic", time.Until(leaves)+3*time.Minute, waiting)
	p.until("the watcher to end it", time.Until(ends)+3*time.Minute, func() bool { return len(p.cloud(hetzner).Machines) == 0 })
	p.install.deleted()

	p.restartBridge()
	p.startManager()
	// It isn't really gone while its files are still on the way home.
	r := p.receipt(id, 8*time.Minute)
	p.until("the files to be home and kept", 6*time.Minute, func() bool {
		r = p.receipt(id, time.Minute)
		return r.GetFiles().GetState() == "copied" && r.GetCanBringBack()
	})
	if r.GetEndedBy() != "watcher" {
		p.Errorf("ended by %q", r.GetEndedBy())
	}
	p.agree()

	back := p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}}}).GetComputerId()
	second := p.joined(back)
	p.until("its files to be back", 3*time.Minute, func() bool { return len(tree(p, p.files(second))) >= len(want) })
	p.until("the copy to be done", time.Minute, func() bool { return p.computer(back).GetState() == computersv1.ComputerState_COMPUTER_STATE_ON })
	p.same("what came back", want, tree(p, p.files(second)))
	p.do(endNow(back))
	p.receipt(back, time.Minute)
	p.agree()
}
