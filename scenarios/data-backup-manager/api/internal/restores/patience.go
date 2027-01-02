package restores

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"data-backup-manager/internal/makeway"
)

// How long a verification may take. The numbers in this block are estimates,
// not measurements: change them when finished verifications say otherwise.
const (
	// limitFactor is how much longer than expected a verification may take.
	limitFactor = 1.5
	// limitMargin is added for what does not grow with the size of the copy:
	// opening the repository, and removing the scratch folder.
	limitMargin = 30 * time.Minute
	// assumedSpeed, in bytes a second, stands in for a destination that has no
	// finished verification to measure.
	assumedSpeed = 10_000_000
	// leastArrival is what must arrive in every arrivalWindow of a restore.
	leastArrival  = 1_000_000_000
	arrivalWindow = 30 * time.Minute
	shortestLimit = time.Hour
	longestLimit  = 24 * time.Hour
)

const (
	// speedSamples is how many finished verifications a destination's speed is
	// taken from. The slowest of them counts.
	speedSamples = 3
	// leastMeasured is the smallest copy whose verification says something about
	// speed. With a smaller one most of the time goes into opening the
	// repository, and it would make every large copy there look too big to test.
	leastMeasured = 1_000_000_000
)

// Patience bounds one verification. Zero fields take the values above.
type Patience struct {
	Shortest, Longest time.Duration
	// Arrival bytes must arrive in every Window while the copy is restored.
	Window  time.Duration
	Arrival int64
}

func (p Patience) orDefault() Patience {
	if p.Shortest <= 0 {
		p.Shortest = shortestLimit
	}
	if p.Longest <= 0 {
		p.Longest = longestLimit
	}
	if p.Window <= 0 {
		p.Window = arrivalWindow
	}
	if p.Arrival <= 0 {
		p.Arrival = leastArrival
	}
	return p
}

// limit is how long a verification of size bytes may run at speed bytes a
// second. It reports false when that is longer than any may take. A copy of
// unknown size gets the longest limit: too little arriving still ends it.
func (p Patience) limit(size int64, speed float64) (time.Duration, bool) {
	if size <= 0 {
		return p.Longest, true
	}
	needed := float64(size)/speed*limitFactor + limitMargin.Seconds()
	if needed > p.Longest.Seconds() {
		return time.Duration(min(needed, maxSeconds) * float64(time.Second)), false
	}
	return max(time.Duration(needed*float64(time.Second)), min(p.Shortest, p.Longest)), true
}

// maxSeconds keeps an absurd size within a time.Duration.
const maxSeconds = 1e9

// SnapshotSizes knows how many bytes a restore of a snapshot writes.
type SnapshotSizes interface {
	// SnapshotBytes returns 0 when the size is unknown.
	SnapshotBytes(ctx context.Context, destinationID, snapshotID string) (int64, error)
}

// ErrTooBigToTest refuses a verification that could not end within the longest
// limit. Nothing was started, and nothing is known to be wrong with the copy.
type ErrTooBigToTest struct {
	Bytes          int64
	Needs, Longest time.Duration
	// LastVerifiedAt is when an earlier copy was verified there. Zero is never.
	LastVerifiedAt time.Time
}

func (e ErrTooBigToTest) Error() string {
	since := "Never tested"
	if !e.LastVerifiedAt.IsZero() {
		since = "Not tested since " + e.LastVerifiedAt.Format("2 January 2006")
	}
	return fmt.Sprintf("%s, because reading back its %s could take %s, and a test may take at most %s.",
		since, inWords(e.Bytes), spell(e.Needs), spell(e.Longest))
}

// CutOff is why a verification was ended before it had a result. It says
// nothing about whether the backup is good.
type CutOff string

const (
	CutOffNoProgress CutOff = "no_progress"
	CutOffTimeLimit  CutOff = "time_limit"
	// CutOffInterrupted is a server that stopped.
	CutOffInterrupted CutOff = "interrupted"
	// CutOffGaveWay is a backup that needed the disk.
	CutOffGaveWay CutOff = "gave_way"
	// CutOffNoRoom is that again and again: the time between two backups is too
	// short for this copy.
	CutOffNoRoom CutOff = "no_room_between_backups"
)

// maxGaveWay is how many verifications of a copy in a row may give way before
// it counts as too big to be tested between backups.
const maxGaveWay = 3

var (
	errVerifyLimit = errors.New("the verification reached its time limit")
	errNoProgress  = errors.New("too little arrived")
)

const interrupted = "The test was interrupted because Data Backup Manager was restarted." + saysNothing

const saysNothing = " That says nothing about whether the backup is good."

// cutOff tells a verification that was ended early from one that failed.
func (s *service) cutOff(ctx context.Context, rec Restore, workErr error) (CutOff, string) {
	if rec.Mode != ModeVerify {
		return "", ""
	}
	switch cause := context.Cause(ctx); {
	case errors.Is(workErr, makeway.ErrStopping):
		return CutOffInterrupted, interrupted
	case errors.Is(workErr, makeway.ErrGaveWay):
		return s.gaveWay(ctx, rec)
	case errors.Is(cause, errNoProgress):
		p := s.deps.Patience
		return CutOffNoProgress, fmt.Sprintf("The test was stopped because less than %s was read in %s.", inWords(p.Arrival), spell(p.Window)) + saysNothing
	case errors.Is(cause, errVerifyLimit):
		return CutOffTimeLimit, fmt.Sprintf("The test was stopped after %s, the longest it was given.", spell(rec.Limit)) + saysNothing
	case errors.Is(cause, context.Canceled):
		return CutOffInterrupted, interrupted
	}
	return "", ""
}

// gaveWay tells one backup that came in between from a copy that never fits
// between two of them.
func (s *service) gaveWay(ctx context.Context, rec Restore) (CutOff, string) {
	const once = "The test was stopped because a backup needed the drive." + saysNothing
	earlier, err := s.deps.Repo.ListRestores(context.WithoutCancel(ctx), rec.TargetID, defaultRestoreListLimit)
	if err != nil {
		s.logf("verify %s: earlier tests can't be read: %v", rec.ID, err)
		return CutOffGaveWay, once
	}
	inARow := 1
	for _, r := range earlier {
		if r.ID == rec.ID || r.Mode != ModeVerify || !terminal(r.Status) || r.DestinationID != rec.DestinationID || r.CutOff == CutOffInterrupted {
			continue
		}
		if r.CutOff != CutOffGaveWay && r.CutOff != CutOffNoRoom {
			break
		}
		inARow++
	}
	if inARow < maxGaveWay {
		return CutOffGaveWay, once
	}
	size := "This copy"
	if rec.Bytes > 0 {
		size += ", " + inWords(rec.Bytes) + ","
	}
	return CutOffNoRoom, fmt.Sprintf("%s is too big to be tested between backups: the last %d tests all had to stop for one.", size, inARow) + saysNothing
}

// LongestVerify is the longest that any verification may run once its turn
// has come. Restore.Limit is that of one of them.
func (s *service) LongestVerify() time.Duration { return s.deps.Patience.Longest }

// allow sets a verification's size and limit, or refuses it.
func (s *service) allow(ctx context.Context, rec *Restore) error {
	if s.deps.Sizes != nil {
		size, err := s.deps.Sizes.SnapshotBytes(ctx, rec.DestinationID, rec.SnapshotID)
		if err != nil {
			return fmt.Errorf("read the size of snapshot %q: %w", rec.SnapshotID, err)
		}
		rec.Bytes = size
	}
	speed, err := s.speedAt(ctx, rec.DestinationID)
	if err != nil {
		return err
	}
	limit, fits := s.deps.Patience.limit(rec.Bytes, speed)
	if fits {
		rec.Limit = limit
		return nil
	}
	refusal := ErrTooBigToTest{Bytes: rec.Bytes, Needs: limit, Longest: s.deps.Patience.Longest}
	verified, err := s.deps.Repo.LastVerifiedByTargetDestination(ctx, []string{rec.TargetID})
	if err != nil {
		return err
	}
	for _, v := range verified {
		if v.DestinationID == rec.DestinationID {
			refusal.LastVerifiedAt = v.LastVerifiedAt
		}
	}
	return refusal
}

// speedAt is the slowest of the last verifications of a destination, in bytes
// a second. It covers the whole verification, as the limit does.
func (s *service) speedAt(ctx context.Context, destinationID string) (float64, error) {
	done, err := s.deps.Repo.LastMeasured(ctx, destinationID, leastMeasured, speedSamples)
	if err != nil {
		return 0, err
	}
	slowest := 0.0
	for _, r := range done {
		took := r.FinishedAt.Sub(r.StartedAt).Seconds()
		if took <= 0 {
			continue
		}
		if speed := float64(r.Bytes) / took; slowest == 0 || speed < slowest {
			slowest = speed
		}
	}
	if slowest == 0 {
		return assumedSpeed, nil
	}
	return slowest, nil
}

// watchProgress ends a verification when too little of its copy passes in a
// window. soFar says how much did until now. The caller stops the watch when
// that part of the work has returned.
func (s *service) watchProgress(ctx context.Context, job RestoreJob, soFar func(context.Context) (int64, error)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Go(func() {
		p := s.deps.Patience
		tick := time.NewTicker(p.Window)
		defer tick.Stop()
		before, known := int64(0), true
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			now, err := soFar(ctx)
			if err != nil {
				// What can't be measured ends nothing.
				if ctx.Err() == nil {
					s.logf("verify %s: progress can't be measured: %v", job.Restore.ID, err)
				}
				known = false
				continue
			}
			enoughLeft := job.Restore.Bytes <= 0 || job.Restore.Bytes-before >= p.Arrival
			if known && enoughLeft && now-before < p.Arrival {
				job.control.end(errNoProgress)
				return
			}
			before, known = now, true
		}
	})
	return func() {
		cancel()
		watch.Wait()
	}
}

// arrivedIn measures a restore by the files under its scratch folder.
func arrivedIn(dir string) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) { return arrived(ctx, dir) }
}

// arrived adds up the files under dir. Files that vanish meanwhile are the
// restore's own temporary ones.
func arrived(ctx context.Context, dir string) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && entry.Type().IsRegular() {
			var info fs.FileInfo
			if info, err = entry.Info(); err == nil {
				total += info.Size()
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
	return total, err
}

func inWords(bytes int64) string {
	for _, unit := range []struct {
		size int64
		name string
	}{{1_000_000_000_000, "TB"}, {1_000_000_000, "GB"}, {1_000_000, "MB"}} {
		if bytes >= unit.size {
			return oneDecimal(float64(bytes)/float64(unit.size)) + " " + unit.name
		}
	}
	return strconv.FormatInt(bytes, 10) + " bytes"
}

func spell(d time.Duration) string {
	switch {
	case d >= 2*time.Hour:
		return oneDecimal(d.Hours()) + " hours"
	case d >= time.Minute:
		return oneDecimal(d.Minutes()) + " minutes"
	}
	return d.String()
}

func oneDecimal(v float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
}
