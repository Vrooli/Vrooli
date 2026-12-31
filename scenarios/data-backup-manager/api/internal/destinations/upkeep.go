package destinations

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/workgate"
)

const (
	// measureEvery is how old a measurement may get before the next one.
	measureEvery = 24 * time.Hour
	// retryUpkeep is how long to leave a disk alone that was too slow, or that
	// backups took back this often without a break.
	retryUpkeep   = 2 * time.Hour
	maxInterrupts = 3
	upkeepRound   = 10 * time.Minute
)

// Upkeep cleans up and measures repositories while nothing else uses their
// disk, so that no backup has to. Tests of backups come after it: they read a
// repository faster when it is clean.
type Upkeep struct {
	Destinations Service
	Disks        *makeway.Disks
	Work         *workgate.Gate
	// InUse names what uses the disk of a destination, or is due there. Empty
	// means nothing does.
	InUse func(ctx context.Context, destinationID string) (string, error)
	// Cleans lets it delete what no snapshot needs. Without it repositories are
	// only measured.
	Cleans bool
	// CleanAllowed narrows host opt-in to individually verified destinations.
	CleanAllowed func(Destination) bool
	Logger       *log.Logger

	mu    sync.Mutex
	tried map[string]attempt
	disk  string // The one it works on now.
}

// attempt is the last one of a job.
type attempt struct {
	at time.Time
	// interrupts counts the times in a row that a backup ended it.
	interrupts int
}

func (a attempt) rests() bool {
	return (a.interrupts == 0 || a.interrupts >= maxInterrupts) && time.Since(a.at) < retryUpkeep
}

type job struct {
	name string // Also what the log and Claims say.
	due  func(ctx context.Context, id string) (bool, error)
	do   func(ctx context.Context, id string) error
}

// jobs come in this order: a clean repository is smaller and opens faster.
func (u *Upkeep) jobs(d Destination) []job {
	all := []job{
		{name: "clean up", due: func(ctx context.Context, id string) (bool, error) {
			last, err := u.Destinations.LastMaintenance(ctx, id)
			return err == nil && last.Due(time.Now()), err
		}, do: func(ctx context.Context, id string) error {
			_, err := u.Destinations.Maintain(ctx, id)
			return err
		}},
		{name: "measure", due: func(ctx context.Context, id string) (bool, error) {
			last, _, err := u.Destinations.LastMeasurement(ctx, id)
			return err == nil && time.Since(last.MeasuredAt) >= measureEvery && time.Since(last.DamageAt) >= measureEvery, err
		}, do: func(ctx context.Context, id string) error {
			_, err := u.Destinations.MeasureUsage(ctx, id)
			return err
		}},
	}
	if !u.Cleans && (u.CleanAllowed == nil || !u.CleanAllowed(d)) {
		return all[1:]
	}
	return all
}

// Run works until ctx ends.
func (u *Upkeep) Run(ctx context.Context) {
	tick := time.NewTicker(upkeepRound)
	defer tick.Stop()
	for {
		u.Round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Round does what is due, one repository after the other.
func (u *Upkeep) Round(ctx context.Context) {
	list, err := u.Destinations.ListDestinations(ctx, 0)
	if err != nil {
		u.Logger.Printf("upkeep: list destinations: %v", err)
		return
	}
	for _, d := range list {
		for _, j := range u.jobs(d) {
			if ctx.Err() != nil {
				return
			}
			due, err := u.due(ctx, j, d.ID)
			if why := ""; err == nil && due {
				why, err = u.InUse(ctx, d.ID)
				due = why == ""
			}
			if err != nil {
				u.Logger.Printf("upkeep: %s %s: %v", j.name, d.Name, err)
			} else if due {
				u.run(ctx, j, d)
			}
		}
	}
}

func (u *Upkeep) due(ctx context.Context, j job, id string) (bool, error) {
	u.mu.Lock()
	last := u.tried[j.name+id]
	u.mu.Unlock()
	if last.rests() {
		return false, nil
	}
	return j.due(ctx, id)
}

// Claims reports whether upkeep works on the disk of a destination, or will as
// soon as it is free.
func (u *Upkeep) Claims(ctx context.Context, d Destination) (string, error) {
	u.mu.Lock()
	working := u.disk == destinationreadiness.DiskKey(d.DeviceIdentity, d.ID)
	u.mu.Unlock()
	if working {
		return "its stores are cleaned up or measured", nil
	}
	for _, j := range u.jobs(d) {
		if due, err := u.due(ctx, j, d.ID); err != nil || due {
			return "it is due to be cleaned up or measured", err
		}
	}
	return "", nil
}

func (u *Upkeep) run(ctx context.Context, j job, d Destination) {
	work, err := u.Work.Admit(ctx, "repository_upkeep")
	if errors.Is(err, workgate.ErrClosed) {
		return
	}
	defer work.Done()
	disk := destinationreadiness.DiskKey(d.DeviceIdentity, d.ID)
	reading, end := u.Disks.Background(work.Start(ctx), disk)
	defer end()
	u.mu.Lock()
	u.disk = disk
	u.mu.Unlock()
	began := time.Now()
	err = j.do(reading, d.ID)

	u.mu.Lock()
	defer u.mu.Unlock()
	u.disk = ""
	if u.tried == nil {
		u.tried = map[string]attempt{}
	}
	last := attempt{at: began}
	if makeway.GaveWay(reading) {
		last.interrupts = u.tried[j.name+d.ID].interrupts%maxInterrupts + 1
	} else if err != nil && ctx.Err() == nil {
		u.Logger.Printf("upkeep: %s %s, after %s: %v", j.name, d.Name, time.Since(began).Round(time.Second), err)
	}
	u.tried[j.name+d.ID] = last
}
