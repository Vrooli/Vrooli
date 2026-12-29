package restores

import "sync"

// turns keeps a disk to one verification at a time, however many destinations
// lie on it. A verification reads a whole copy and then reads it again, so two
// of them, or one beside a restore a person asked for, make each other slower.
//
// A restore a person asked for never waits: getting data back comes before
// proving that it could be done.
type turns struct {
	mu      sync.Mutex
	reading map[string]int
	waiting map[string][]RestoreJob
	// clearing counts removals of a scratch copy that go on after a turn.
	clearing map[string]int
}

func newTurns() *turns {
	return &turns{reading: map[string]int{}, waiting: map[string][]RestoreJob{}, clearing: map[string]int{}}
}

// take reports whether the job may run now. If not, leave hands it out later.
func (t *turns) take(job RestoreJob) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if job.Restore.Mode == ModeVerify && t.reading[job.disk] > 0 {
		t.waiting[job.disk] = append(t.waiting[job.disk], job)
		return false
	}
	t.reading[job.disk]++
	return true
}

// leave ends a job's turn and returns the verification whose turn it is now.
func (t *turns) leave(disk string) (RestoreJob, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reading[disk]--
	if t.reading[disk] > 0 {
		return RestoreJob{}, false
	}
	delete(t.reading, disk)
	waiting := t.waiting[disk]
	if len(waiting) == 0 {
		return RestoreJob{}, false
	}
	if len(waiting) == 1 {
		delete(t.waiting, disk)
	} else {
		t.waiting[disk] = waiting[1:]
	}
	t.reading[disk] = 1
	return waiting[0], true
}

// withdraw takes a verification out of the line before its turn.
func (t *turns) withdraw(disk, id string) (RestoreJob, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	waiting := t.waiting[disk]
	for i, job := range waiting {
		if job.Restore.ID == id {
			t.waiting[disk] = append(waiting[:i:i], waiting[i+1:]...)
			return job, true
		}
	}
	return RestoreJob{}, false
}

// clear reports a removal on the disk until done is called.
func (t *turns) clear(disk string) (done func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clearing[disk]++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.clearing[disk]--; t.clearing[disk] == 0 {
			delete(t.clearing, disk)
		}
	}
}

func (t *turns) taken(disk string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reading[disk]+t.clearing[disk] > 0
}
