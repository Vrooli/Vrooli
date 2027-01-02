package folders

import (
	"os"
	"path/filepath"
	"sync"
)

// Spare is left free on every disk. A full disk harms more than a transfer.
const Spare = 1 << 30

// Rooms promises disk space to transfers, so two that each fit cannot start
// together when both do not. One process shares one Rooms.
type Rooms struct {
	mu   sync.Mutex
	held map[string]int64
	// Keep is left free instead of Spare when it is larger.
	Keep int64
	// Free reports the free bytes and the volume of a directory. Nil asks the
	// operating system.
	Free func(dir string) (free int64, volume string, err error)
}

// Room is what a disk can take right now.
type Room struct {
	Needs int64 `json:"needs"`
	Has   int64 `json:"has"`
}

func (r Room) Enough() bool { return r.Needs <= r.Has }

// Check reports whether bytes more would fit beside dir, which need not exist.
func (r *Rooms) Check(dir string, bytes int64) (Room, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	room, _, err := r.check(dir, bytes)
	return room, err
}

func (r *Rooms) check(dir string, bytes int64) (Room, string, error) {
	ask := r.Free
	if ask == nil {
		ask = freeOn
	}
	free, volume, err := ask(nearest(dir))
	if err != nil {
		return Room{}, "", refuse(ReasonCannotWrite, "%v", err)
	}
	return Room{Needs: max(bytes, 0), Has: max(free-max(Spare, r.Keep)-r.held[volume], 0)}, volume, nil
}

// Hold is space promised to one transfer.
type Hold struct {
	once   sync.Once
	rooms  *Rooms
	volume string
	bytes  int64
}

// Hold promises bytes beside dir, or refuses with ReasonNoRoom.
func (r *Rooms) Hold(dir string, bytes int64) (*Hold, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	room, volume, err := r.check(dir, bytes)
	if err != nil {
		return nil, err
	}
	if !room.Enough() {
		return nil, refuse(ReasonNoRoom, "needs %d bytes, has %d", room.Needs, room.Has)
	}
	if r.held == nil {
		r.held = make(map[string]int64)
	}
	r.held[volume] += room.Needs
	return &Hold{rooms: r, volume: volume, bytes: room.Needs}, nil
}

// Release gives the space back. Releasing twice, or nothing, does no harm.
func (h *Hold) Release() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		h.rooms.mu.Lock()
		h.rooms.held[h.volume] -= h.bytes
		h.rooms.mu.Unlock()
	})
}

// nearest is the closest directory above dir that exists.
func nearest(dir string) string {
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}
