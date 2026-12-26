//go:build rehearsal && linux

package rehearsal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// tooLong is how much of five minutes our programs may wait for memory, in
	// percent, before the next story waits.
	tooLong = 40
	// tooFull is how much of our own limit may be in use, in percent.
	tooFull = 75
	// spare is what the whole computer keeps for everybody else.
	spare = 8 << 30
)

// memory is where the kernel says how our own group of programs does. What
// another group does to itself also shows in this computer's total, and is no
// reason to wait. A file that isn't there says nothing.
type memory struct{ group, computer string }

func ownMemory() memory {
	raw, _ := os.ReadFile("/proc/self/cgroup")
	for line := range strings.Lines(string(raw)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return memory{filepath.Join("/sys/fs/cgroup", path), "/proc/meminfo"}
		}
	}
	return memory{"/nowhere", "/proc/meminfo"}
}

// number reads the first number after a word in a file, or the file's own.
func number(file, after string) (float64, bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return 0, false
	}
	_, rest, found := strings.Cut("\n"+string(raw), after)
	fields := strings.Fields(rest)
	if !found || len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	return value, err == nil
}

// used is what our programs hold. Files the kernel only keeps at hand don't
// count, it gives them up when it needs the room.
func (m memory) used() float64 {
	all, _ := number(filepath.Join(m.group, "memory.current"), "")
	files, _ := number(filepath.Join(m.group, "memory.stat"), "\nfile ")
	return max(all-files, 0)
}

// short says why the next story should wait, or nothing.
func (m memory) short() string {
	if waited, ok := number(filepath.Join(m.group, "memory.pressure"), "avg300="); ok && waited > tooLong {
		return fmt.Sprintf("our programs waited %.0f%% of five minutes for it", waited)
	}
	if high, ok := number(filepath.Join(m.group, "memory.high"), ""); ok && m.used() > high*tooFull/100 {
		return fmt.Sprintf("our programs use %.1f of %.1f GB", m.used()/(1<<30), high/(1<<30))
	}
	if left, ok := number(m.computer, "MemAvailable:"); ok && left*1024 < spare {
		return fmt.Sprintf("this computer has %.1f GB left", left/(1<<20))
	}
	return ""
}

// watchMemory keeps a file while memory is short, because the box can't see
// that itself. A story that began goes on. What it gives back says the most
// that was in use, everything else in our group included.
func watchMemory(ctx context.Context, m memory, file string) func() string {
	var mu sync.Mutex
	before, most := m.used(), 0.0
	look := func() {
		mu.Lock()
		most = max(most, m.used())
		mu.Unlock()
		if why := m.short(); why != "" {
			_ = os.WriteFile(file, []byte(why), 0o600)
		} else {
			_ = os.Remove(file)
		}
	}
	look()
	go func() {
		for ; ctx.Err() == nil; time.Sleep(time.Second) {
			look()
		}
	}()
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return fmt.Sprintf("our programs used %.1f GB of memory at most, and %.1f GB before", most/(1<<30), before/(1<<30))
	}
}

func TestOnlyOurOwnMemoryHoldsAStory(t *testing.T) {
	const gb = 1 << 30
	calm := map[string]string{"memory.pressure": "some avg10=90.00 avg60=80.00 avg300=5.00 total=1\n", "memory.high": "8589934592\n", "memory.current": strconv.Itoa(7 * gb), "memory.stat": fmt.Sprintf("anon %d\nfile %d\n", 2*gb, 5*gb), "meminfo": "MemTotal: 64000000 kB\nMemAvailable:   20000000 kB\n"}
	for name, one := range map[string]struct {
		file, says string
		waits      bool
	}{
		"nothing is short":               {"", "", false},
		"our programs wait for it":       {"memory.pressure", "some avg10=0.00 avg60=0.00 avg300=41.00 total=1\n", true},
		"our programs are near the edge": {"memory.current", strconv.Itoa(12 * gb), true},
		"we have no limit":               {"memory.high", "max\n", false},
		"the computer has little left":   {"meminfo", "MemAvailable:    7000000 kB\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, says := range calm {
				if file == one.file {
					says = one.says
				}
				if err := os.WriteFile(filepath.Join(dir, file), []byte(says), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if why := (memory{dir, filepath.Join(dir, "meminfo")}).short(); (why != "") != one.waits {
				t.Errorf("it says %q", why)
			}
		})
	}
	if why := (memory{"/nowhere", "/nowhere"}).short(); why != "" {
		t.Errorf("without those files it says %q", why)
	}
}
