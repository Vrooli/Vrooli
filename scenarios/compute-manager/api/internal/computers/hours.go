package computers

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"compute-manager/internal/costs"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
)

const (
	// A computer is looked at once a minute. An hour seen less than this is
	// unknown: what it did in the rest of it could be anything.
	wholeHour = 45
	habitSpan = 30 * 24 * time.Hour
	hoursKept = 40 * 24 * time.Hour
	hourForm  = "2006-01-02T15:00:00Z"
)

// hourSeen is one look at one computer, or the peaks of several.
type hourSeen struct {
	samples, busy             int
	cores                     float64
	memory, gpuMemory, diskBy int64
}

func (s store) addHour(ctx context.Context, id string, hour time.Time, v hourSeen) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO computer_hours(computer_id,hour,samples,busy,cores,memory_bytes,gpu_memory_bytes,disk_bytes) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(computer_id,hour) DO UPDATE SET samples=computer_hours.samples+excluded.samples,busy=computer_hours.busy+excluded.busy,
 cores=MAX(computer_hours.cores,excluded.cores),memory_bytes=MAX(computer_hours.memory_bytes,excluded.memory_bytes),
 gpu_memory_bytes=MAX(computer_hours.gpu_memory_bytes,excluded.gpu_memory_bytes),disk_bytes=MAX(computer_hours.disk_bytes,excluded.disk_bytes)`,
		id, hour.UTC().Format(hourForm), v.samples, v.busy, v.cores, v.memory, v.gpuMemory, v.diskBy)
	return err
}

// inUse says whether anything is happening on it. A full graphics memory counts,
// because a loaded model uses little processor until it is asked.
func inUse(c *computersv1.Computer) bool {
	gpu := c.GetHardware().GetGpuMemoryBytes()
	return len(running(c.Tasks)) > 0 ||
		c.GetReading().GetCpuPercent() >= busyCPU ||
		gpu > 0 && c.GetReading().GetGpuMemoryUsedBytes() > gpu/10
}

// look keeps what one minute showed of a computer, under the hour it was in.
// The peaks come from every reading of that hour, not only the newest.
func (s *Service) look(ctx context.Context, c *computersv1.Computer, history []Reading, now time.Time) error {
	hour := now.Truncate(time.Hour)
	v := hourSeen{}
	switch {
	case inUse(c):
		v.samples, v.busy = 1, 1
	case c.Reading != nil && c.Reading.CpuPercent != nil && c.TasksKnown:
		v.samples = 1
	}
	for _, r := range history {
		m := r.Moment
		if at := m.GetAt().AsTime(); at.Before(hour) || at.After(now.Add(time.Minute)) {
			continue
		}
		v.cores = max(v.cores, r.Cores*m.GetCpuPercent()/100)
		v.memory = max(v.memory, m.GetMemoryUsedBytes())
		v.gpuMemory = max(v.gpuMemory, m.GetGpuMemoryUsedBytes())
		v.diskBy = max(v.diskBy, m.GetDiskUsedBytes())
	}
	if v == (hourSeen{}) {
		return nil
	}
	return s.store.addHour(ctx, c.Id, hour, v)
}

// listedID is the id a computer's records are kept under, from any id it is
// known by.
func (s *Service) listedID(ctx context.Context, id string) (string, error) {
	known, err := s.store.ids(ctx)
	if err != nil {
		return "", err
	}
	if listed := known[id]; listed != "" {
		return listed, nil
	}
	return id, nil
}

// Hours says for each hour that was watched whether the computer was used.
// An hour that is missing is unknown.
func (s *Service) Hours(ctx context.Context, computerID string, from, to time.Time) (map[time.Time]bool, error) {
	id, err := s.listedID(ctx, computerID)
	if err != nil {
		return nil, err
	}
	out := map[time.Time]bool{}
	err = s.store.each(ctx, `SELECT hour,samples,busy FROM computer_hours WHERE computer_id=? AND hour>=? AND hour<?`, func(rows *sql.Rows) error {
		var hour string
		var samples, busy int
		if err := rows.Scan(&hour, &samples, &busy); err != nil {
			return err
		}
		at, err := time.Parse(hourForm, hour)
		if err != nil {
			return err
		}
		if busy > 0 || samples >= wholeHour {
			out[at] = busy > 0
		}
		return nil
	}, id, from.UTC().Truncate(time.Hour).Format(hourForm), to.UTC().Format(hourForm))
	return out, err
}

// Habit is how the computer was used in the last 30 days.
func (s *Service) Habit(ctx context.Context, computerID string) (costs.Habit, error) {
	var out costs.Habit
	id, err := s.listedID(ctx, computerID)
	if err != nil {
		return out, err
	}
	now := s.Now().UTC()
	err = s.store.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT substr(hour,1,10)),COALESCE(MAX(cores),0),COALESCE(MAX(memory_bytes),0),COALESCE(MAX(gpu_memory_bytes),0),COALESCE(MAX(disk_bytes),0)
 FROM computer_hours WHERE computer_id=? AND hour>=?`, id, now.Add(-habitSpan).Format(hourForm)).
		Scan(&out.Days, &out.Cores, &out.MemoryBytes, &out.GPUMemoryBytes, &out.DiskBytes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	idleSince, err := s.store.idle(ctx)
	if err != nil {
		return out, err
	}
	if v, ok := idleSince[id]; ok && now.Sub(v.ObservedAt) <= idleGap {
		days := int(now.Sub(v.Since) / (24 * time.Hour))
		out.IdleDays = &days
	}
	return out, nil
}

// NeverSuggest lists the computers a person wants no advice about, under every
// id each is known by.
func (s *Service) NeverSuggest(ctx context.Context) (map[string]bool, error) {
	preferences, err := s.store.preferences(ctx)
	if err != nil {
		return nil, err
	}
	known, err := s.store.ids(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, p := range preferences {
		if p.NeverSuggest {
			out[id] = true
		}
	}
	for key, id := range known {
		if preferences[id].NeverSuggest {
			out[key] = true
		}
	}
	return out, nil
}
