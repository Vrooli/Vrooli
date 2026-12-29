package destinations

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
)

// Measurement is the last known size of a repository. Measuring looks up every
// file of it, which takes minutes on a hard disk, so it happens apart from
// backups and its result is kept with its time.
type Measurement struct {
	SizeBytes, BlobCount int64
	// MeasuredAt is zero while the size was never measured.
	MeasuredAt time.Time
	// FreeBytes is what the volume had left then; zero is unknown.
	FreeBytes int64
	// Damage is what the last attempt could not read. The size is then still
	// that of MeasuredAt.
	Damage   string
	DamageAt time.Time
}

// ErrUsageUnknown says that a repository was never measured.
type ErrUsageUnknown struct{ Name string }

func (e ErrUsageUnknown) Error() string {
	return fmt.Sprintf("%q: %s", e.Name, notMeasured)
}

const notMeasured = "its size is measured for the first time when no backup or test uses the drive"

// saysDamage reports whether a failed look at a repository says something about
// the repository, and not about the disk's speed, the key or the engine.
func saysDamage(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	cause := failures.Classify(err)
	return !failures.NothingLearned(cause.Code) && cause.Category != failures.CategoryCredential &&
		cause.Code != failures.ProcessInterrupted && cause.Code != failures.DestinationUnmounted
}

func (s *service) MeasureUsage(ctx context.Context, id string) (Measurement, error) {
	var measured Measurement
	err := s.WithResolvedDestinationForRead(ctx, id, func(d Destination) error {
		var err error
		measured, err = s.measure(ctx, d)
		return err
	})
	return measured, err
}

func (s *service) LastMeasurement(ctx context.Context, id string) (Measurement, bool, error) {
	return s.repo.Measurement(ctx, id)
}

func (s *service) measure(ctx context.Context, d Destination) (Measurement, error) {
	last, _, err := s.repo.Measurement(ctx, d.ID)
	if err != nil {
		return Measurement{}, err
	}
	ctx = engine.WithPatience(ctx, engine.ForALook)
	free, _ := s.volumeRoom(ctx, d)
	stats, err := s.eng.RepoStats(ctx, d.Name)
	if saysDamage(ctx, err) {
		last.Damage, last.DamageAt = s.describeDamage(ctx, d.Name, err), time.Now().UTC()
		s.proofs.drop(d.ID)
		if saveErr := s.repo.SaveMeasurement(ctx, d.ID, last); saveErr != nil {
			return last, fmt.Errorf("%w; it could not be recorded: %w", err, saveErr)
		}
		return last, failures.StoreUnreadable{Finding: last.Damage, Err: err}
	}
	if err != nil {
		return last, fmt.Errorf("measure repository: %w", err)
	}
	now := Measurement{SizeBytes: stats.SizeBytes, BlobCount: stats.BlobCount, MeasuredAt: time.Now().UTC(), FreeBytes: free}
	return now, s.repo.SaveMeasurement(ctx, d.ID, now)
}

// describeDamage lets resource-kopia, which owns the layout, name what can't be
// read.
func (s *service) describeDamage(ctx context.Context, repo string, err error) string {
	const finding = "part of the repository could not be read"
	owner, ok := s.eng.(engine.RepoDamageScanner)
	if !ok {
		return finding
	}
	scan, scanErr := owner.RepoDamageScan(ctx, repo)
	if scanErr != nil || len(scan.Unreadable) == 0 {
		return finding + ": " + failures.BoundedDetail(err)
	}
	counts := map[string]int{}
	for _, entry := range scan.Unreadable {
		counts[strings.ReplaceAll(entry.Class, "_", " ")+", "+strings.ReplaceAll(entry.Problem, "_", " ")]++
	}
	parts := make([]string, 0, len(counts))
	for kind, count := range counts {
		parts = append(parts, fmt.Sprintf("%d (%s)", count, kind))
	}
	sort.Strings(parts)
	return finding + ": " + strings.Join(parts, "; ")
}

// volumeRoom reads the free bytes of a destination's volume, and the bytes in
// use on it, from the filesystem. Zero is unknown.
func (s *service) volumeRoom(ctx context.Context, d Destination) (free, used int64) {
	inspector, ok := s.readiness.(recoveryIdentityInspector)
	if !ok || d.BackendKind != BackendFilesystem || d.DeviceIdentity == nil || !d.DeviceIdentity.StrongIdentity() {
		return 0, 0
	}
	observed, err := inspector.InspectDevice(ctx, *d.DeviceIdentity)
	if err != nil || !observed.Mounted || observed.FreeBytes <= 0 {
		return 0, 0
	}
	return observed.FreeBytes, max(0, observed.Identity.TotalBytes-observed.FreeBytes)
}

// freshMeasurement is how long a measurement answers without a new one, even
// when the volume fills up. It bounds what a run can write past the cap.
const freshMeasurement = time.Hour

// WouldBlock decides from what is known without reading the repository. Only
// when the cap may be reached by now is it measured, and a disk too slow for
// that leaves the last known size to decide.
func (s *service) WouldBlock(ctx context.Context, destinationID string, pendingBytes int64) (bool, string, error) {
	d, err := s.repo.GetByID(ctx, destinationID)
	if err != nil {
		return false, "", err
	}
	if d.CapBytes == 0 || d.CapPolicy == CapPolicyAlertOnly {
		return false, "", nil
	}
	free, used := s.volumeRoom(ctx, d)
	if used > 0 && used+pendingBytes <= d.CapBytes {
		return false, "", nil // The repository can't be larger than its volume's contents.
	}
	last, known, err := s.repo.Measurement(ctx, d.ID)
	if err != nil {
		return false, "", err
	}
	if !known || last.MeasuredAt.IsZero() {
		return false, fmt.Sprintf("The storage limit of %q isn't checked yet: %s. Until then only the free space on the drive limits a backup.", d.Name, notMeasured), nil
	}
	if last.reached(free)+pendingBytes <= d.CapBytes {
		return false, "", nil
	}
	if time.Since(last.MeasuredAt) > freshMeasurement {
		if now, err := s.MeasureUsage(ctx, d.ID); err == nil {
			last = now
		} else if ctx.Err() != nil {
			return false, "", ctx.Err()
		}
	}
	if last.SizeBytes+pendingBytes > d.CapBytes {
		return true, fmt.Sprintf("the destination holds %d of its %d bytes, measured %s; write blocked by alert+block policy",
			last.SizeBytes, d.CapBytes, last.MeasuredAt.Format("2 January 15:04 MST")), nil
	}
	return false, "", nil
}

// reached is the size the repository may have by now: what it had, and all that
// the volume has filled up by since.
func (m Measurement) reached(freeNow int64) int64 {
	if m.FreeBytes > 0 && freeNow > 0 && m.FreeBytes > freeNow {
		return m.SizeBytes + m.FreeBytes - freeNow
	}
	return m.SizeBytes
}

func (s *service) GetDestinationUsage(ctx context.Context, id string) (UsageReport, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return UsageReport{}, err
	}
	cleaned, err := s.repo.Maintenance(ctx, id)
	if err != nil {
		return UsageReport{}, err
	}
	last, known, err := s.repo.Measurement(ctx, id)
	switch {
	case err != nil:
		return UsageReport{}, err
	case last.Damage != "":
		return UsageReport{}, failures.StoreUnreadable{Finding: last.Damage}
	case !known || last.MeasuredAt.IsZero():
		return UsageReport{}, ErrUsageUnknown{Name: d.Name}
	}
	return UsageReport{
		UsageBytes: last.SizeBytes,
		CapBytes:   d.CapBytes,
		UsageState: computeUsageState(last.SizeBytes, d.CapBytes),
		CapPolicy:  d.CapPolicy,
		MeasuredAt: last.MeasuredAt,
		Cleaned:    cleaned,
	}, nil
}
