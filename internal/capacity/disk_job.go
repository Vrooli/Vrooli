package capacity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
)

// ErrDiskAdmissionDenied reports that a disk job would breach the floor given
// current free bytes and every other active reservation.
var ErrDiskAdmissionDenied = errors.New("capacity: disk reservation denied")

// ErrDiskLeaseLapsed reports that a disk lease missed its heartbeat deadline and
// was settled: admission no longer counts its reserved peak, so the owner may
// not keep writing against it. The owner reserves again (or completes, if it
// can attest cleanup).
var ErrDiskLeaseLapsed = errors.New("capacity: disk lease lapsed after its heartbeat deadline")

// DiskJobPath is one write-capable path and its peak additional bytes. Paths
// resolving to the same canonical directory are deduplicated (maximum peak),
// while distinct paths on one filesystem are summed.
type DiskJobPath struct {
	Path              string `json:"path"`
	Role              string `json:"role"`
	PeakBytes         int64  `json:"peak_bytes"`
	DockerContainer   string `json:"docker_container,omitempty"`
	DockerDestination string `json:"docker_destination,omitempty"`
	DockerUpperDir    bool   `json:"docker_upper_dir,omitempty"`
	DockerRootDir     bool   `json:"docker_root_dir,omitempty"`
}

const (
	// DiskJobClassMetadata declares a job that writes only small metadata
	// (a lockfile, a manifest): its declared peak may not exceed
	// DiskJobMetadataMaxPeakBytes, and it is admitted against
	// DiskJobMetadataFloorBytes instead of the host disk floor. It never
	// lowers the floor any other job is held to.
	DiskJobClassMetadata = "metadata"
	// DiskJobMetadataMaxPeakBytes bounds the total declared peak of a metadata job.
	DiskJobMetadataMaxPeakBytes int64 = 64 << 20
	// DiskJobMetadataFloorBytes is the free space a metadata job must leave. It
	// is far above any plausible metadata write, so a host that is truly out of
	// space still refuses, while a host that is merely inside the host floor
	// does not stop a lockfile from being published. The disk_floor lever is
	// always above it.
	DiskJobMetadataFloorBytes int64 = 8 << 30
	// DiskJobFloorBytes is the default of the disk_floor policy lever: the
	// post-peak free space every ordinary disk job must leave. Owners name no
	// floor; the ledger applies the lever. It is deliberately below the largest
	// single-model install peak so a host with room for one more model is not
	// refused merely because the install would bring free space near the floor.
	DiskJobFloorBytes int64 = 50 << 30
)

// DiskJobRequest atomically reserves every filesystem touched by one job.
type DiskJobRequest struct {
	OwnerID      string        `json:"owner_id"`
	JobID        string        `json:"job_id"`
	ProcessID    int           `json:"process_id,omitempty"`
	ProcessStart string        `json:"process_start,omitempty"`
	Paths        []DiskJobPath `json:"paths"`
	// FloorBytes is empty for every ordinary owner: the ledger holds the job to
	// the disk_floor policy lever. A nonzero value can only raise that floor,
	// and a metadata job may not name one.
	FloorBytes int64 `json:"floor_bytes,omitempty"`
	// Class is empty for an ordinary job (host disk floor) or
	// DiskJobClassMetadata.
	Class string `json:"class,omitempty"`
}

type DiskJobFilesystem struct {
	FilesystemID       string `json:"filesystem_id"`
	PeakBytes          int64  `json:"peak_bytes"`
	FloorBytes         int64  `json:"floor_bytes"`
	AvailableBytes     int64  `json:"available_bytes"`
	OtherReservedBytes int64  `json:"other_reserved_bytes"`
	ActualDeltaBytes   *int64 `json:"actual_delta_bytes,omitempty"`
	ActualDeltaBasis   string `json:"actual_delta_basis"`
}

const diskJobActualDeltaBasis = "filesystem_available_bytes_decrease"

type DiskJobPathReceipt struct {
	Path         string              `json:"path"`
	Role         string              `json:"role"`
	FilesystemID string              `json:"filesystem_id"`
	PeakBytes    int64               `json:"peak_bytes"`
	Samples      []DiskJobPathSample `json:"samples,omitempty"`
}

// DiskJobPathSample records owner-supplied byte usage for one declared path.
// The first sample is the baseline; later samples must be monotonic.
type DiskJobPathSample struct {
	Path              string    `json:"path"`
	FilesystemID      string    `json:"filesystem_id"`
	Bytes             int64     `json:"bytes"`
	BaselineBytes     int64     `json:"baseline_bytes"`
	DeltaBytes        int64     `json:"delta_bytes"`
	ObservedAt        time.Time `json:"observed_at"`
	ExceedsPeak       bool      `json:"exceeds_peak"`
	ReservedPeakBytes int64     `json:"reserved_peak_bytes"`
}

type DiskJobHeadroomFilesystem struct {
	FilesystemID            string `json:"filesystem_id"`
	CurrentFreeBytes        int64  `json:"current_free_bytes"`
	OtherReservedBytes      int64  `json:"other_reserved_bytes"`
	CurrentJobPeakBytes     int64  `json:"current_job_peak_bytes"`
	FloorBytes              int64  `json:"floor_bytes"`
	SafeAdditionalPeakBytes int64  `json:"safe_additional_peak_bytes"`
}

type DiskJobHeadroom struct {
	LeaseID     string                      `json:"lease_id"`
	Status      string                      `json:"status"`
	Filesystems []DiskJobHeadroomFilesystem `json:"filesystems"`
}

// DiskHeadroomSnapshot is a read-only refresh of free space against every
// filesystem that currently has a live disk job lease. It includes all active
// peaks, including the lease that the owner would observe separately through
// DiskJobHeadroom.
type DiskHeadroomSnapshot struct {
	ObservedAt  time.Time                `json:"observed_at"`
	ActiveJobs  []DiskJobReceipt         `json:"active_jobs"`
	Filesystems []DiskFilesystemHeadroom `json:"filesystems"`
}

type DiskFilesystemHeadroom struct {
	FilesystemID            string `json:"filesystem_id"`
	ProbePath               string `json:"probe_path"`
	CurrentFreeBytes        int64  `json:"current_free_bytes"`
	ActiveReservedBytes     int64  `json:"active_reserved_bytes"`
	FloorBytes              int64  `json:"floor_bytes"`
	SafeAdditionalPeakBytes int64  `json:"safe_additional_peak_bytes"`
}

// DiskJobReceipt is both the current lease view and its terminal growth
// record. Heartbeat deadlines signal staleness but never release capacity.
type DiskJobReceipt struct {
	ID                string               `json:"id"`
	OwnerID           string               `json:"owner_id"`
	JobID             string               `json:"job_id"`
	ProcessID         int                  `json:"process_id"`
	ProcessStart      string               `json:"process_start"`
	Status            string               `json:"status"`
	Paths             []DiskJobPathReceipt `json:"paths"`
	Filesystems       []DiskJobFilesystem  `json:"filesystems"`
	CreatedAt         time.Time            `json:"created_at"`
	UpdatedAt         time.Time            `json:"updated_at"`
	LastHeartbeatAt   time.Time            `json:"last_heartbeat_at"`
	HeartbeatDeadline time.Time            `json:"heartbeat_deadline_at"`
	CleanupVerified   bool                 `json:"cleanup_verified"`
}

type diskJobFS struct {
	id, path   string
	peak, free int64
}

type diskJobPath struct {
	path, role, fsid string
	probe            string
	peak             int64
}

// HostDiskFloor is the floor every ordinary disk job is held to: the
// disk_floor policy lever, or the test override that replaces it. Owners read
// it to show or plan headroom; they never send it back as a request floor. It
// reads the policy through the store's single connection, so it must run
// outside a ledger transaction.
func (s *SQLiteStore) HostDiskFloor(ctx context.Context) (int64, error) {
	if s.diskFloorOverride != nil {
		return *s.diskFloorOverride, nil
	}
	policy, err := s.GetPolicy(ctx)
	if err != nil {
		return 0, fmt.Errorf("read disk floor policy: %w", err)
	}
	return policy.DiskFloorBytes, nil
}

// metadataJob reports whether a job's stored floor marks it as metadata class.
// A metadata job is stored with exactly the metadata floor, and the disk_floor
// lever is always above it, so an ordinary job is always stored higher.
func (s *SQLiteStore) metadataJob(floor int64) bool {
	if s.diskFloorOverride != nil {
		return floor < *s.diskFloorOverride
	}
	return floor <= s.diskMetadataFloor
}

// jobFloor is the floor a job is held to: its own, raised to the strongest
// floor any other active reservation promised. A metadata job is held to its own
// floor only. The others' floors protect headroom for their bulk writes, and a
// bounded metadata write must not be refused for a promise it cannot meaningfully
// break; its peak still counts in every other job's admission.
func (s *SQLiteStore) jobFloor(own, others int64) int64 {
	if s.metadataJob(own) {
		return own
	}
	return maxInt64(own, others)
}

// diskQuerier is a transaction or the store's connection.
type diskQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// activeDiskJobsOn sums the peaks every active job (except one, when excludeID
// is set) reserves on a filesystem and returns the strongest floor they hold.
func activeDiskJobsOn(ctx context.Context, q diskQuerier, fsid, excludeID string) (reserved, floor int64, err error) {
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(f.peak_bytes),0), COALESCE(MAX(j.floor_bytes),0) FROM capacity_disk_job_filesystems f JOIN capacity_disk_jobs j USING(job_lease_id) WHERE f.filesystem_id=? AND j.status='active' AND j.job_lease_id<>?`, fsid, excludeID).Scan(&reserved, &floor); err != nil {
		return 0, 0, fmt.Errorf("sum disk job reservations on %s: %w", fsid, err)
	}
	return reserved, floor, nil
}

// ReserveDiskJob atomically measures and reserves all declared paths. The
// returned capability must remain private to the owning job process.
func (s *SQLiteStore) ReserveDiskJob(ctx context.Context, req DiskJobRequest) (DiskJobReceipt, string, error) {
	if s == nil || s.db == nil || strings.TrimSpace(req.OwnerID) == "" || strings.TrimSpace(req.JobID) == "" || len(req.Paths) == 0 || req.FloorBytes < 0 {
		return DiskJobReceipt{}, "", fmt.Errorf("%w: owner, job, paths, and nonnegative floor are required", ErrInvalidClaim)
	}
	switch req.Class {
	case "":
		host, err := s.HostDiskFloor(ctx)
		if err != nil {
			return DiskJobReceipt{}, "", err
		}
		req.FloorBytes = maxInt64(req.FloorBytes, host)
	case DiskJobClassMetadata:
		if req.FloorBytes != 0 {
			return DiskJobReceipt{}, "", fmt.Errorf("%w: a metadata disk job is held to the metadata floor and names none of its own", ErrInvalidClaim)
		}
		var declared int64
		for _, p := range req.Paths {
			if p.PeakBytes <= 0 || declared > DiskJobMetadataMaxPeakBytes-p.PeakBytes {
				return DiskJobReceipt{}, "", fmt.Errorf("%w: a metadata disk job may declare at most %d bytes in total", ErrInvalidClaim, DiskJobMetadataMaxPeakBytes)
			}
			declared += p.PeakBytes
		}
		req.FloorBytes = s.diskMetadataFloor
	default:
		return DiskJobReceipt{}, "", fmt.Errorf("%w: unknown disk job class %q", ErrInvalidClaim, req.Class)
	}
	// Path resolution can shell out to docker and probe several filesystems;
	// it needs no serialization, so it runs before the fleet-wide admission
	// lock. Only the sum-and-insert below is the admission decision.
	paths, filesystems, err := resolveDiskJobPaths(ctx, req.Paths)
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	processID := req.ProcessID
	processStart := req.ProcessStart
	if processID == 0 && processStart == "" {
		processID = os.Getpid()
		processStart, err = processStartIdentity(processID)
	} else if processID <= 0 || processStart == "" {
		return DiskJobReceipt{}, "", fmt.Errorf("process id and process start identity must be supplied together")
	}
	if err != nil {
		return DiskJobReceipt{}, "", fmt.Errorf("identify disk job process: %w", err)
	}
	if !processIdentityMatches(processID, processStart) {
		return DiskJobReceipt{}, "", fmt.Errorf("disk job owner process %d is not live with the supplied start identity", processID)
	}
	id, err := newDiskReservationID()
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	capability, err := newDiskJobCapability()
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	capHash := sha256.Sum256([]byte(capability))
	unlock, err := s.LockAdmission(ctx)
	if err != nil {
		return DiskJobReceipt{}, "", fmt.Errorf("lock disk job admission: %w", err)
	}
	defer unlock()
	now := s.now()
	deadline := now.Add(OperationLeaseTTL)
	var receipts []DiskJobFilesystem
	err = s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		receipts = nil
		if _, err := settleLapsedDiskLeasesTx(ctx, tx, now); err != nil {
			return err
		}
		for _, fs := range filesystems {
			reserved, othersFloor, err := activeDiskJobsOn(ctx, tx, fs.id, "")
			if err != nil {
				return err
			}
			floor := maxInt64(req.FloorBytes, othersFloor)
			if req.Class == DiskJobClassMetadata {
				floor = req.FloorBytes
			}
			if reserved > math.MaxInt64-fs.peak || reserved+fs.peak > math.MaxInt64-floor || fs.free < reserved+fs.peak+floor {
				return fmt.Errorf("%w: filesystem %s has %d bytes free, %d bytes reserved, request peak %d, required floor %d", ErrDiskAdmissionDenied, fs.id, fs.free, reserved, fs.peak, floor)
			}
			receipts = append(receipts, DiskJobFilesystem{FilesystemID: fs.id, PeakBytes: fs.peak, FloorBytes: floor, AvailableBytes: fs.free, OtherReservedBytes: reserved})
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_jobs(job_lease_id,owner_id,job_id,process_id,process_start,capability_hash,status,floor_bytes,created_at,updated_at,last_heartbeat_at,heartbeat_deadline_at) VALUES(?,?,?,?,?,?,'active',?,?,?,?,?)`, id, req.OwnerID, req.JobID, processID, processStart, hex.EncodeToString(capHash[:]), req.FloorBytes, formatTime(now), formatTime(now), formatTime(now), formatTime(deadline)); err != nil {
			return fmt.Errorf("create disk job lease: %w", err)
		}
		for _, fs := range filesystems {
			var other int64
			for _, r := range receipts {
				if r.FilesystemID == fs.id {
					other = r.OtherReservedBytes
					break
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_job_filesystems(job_lease_id,filesystem_id,filesystem_path,peak_bytes,baseline_free_bytes,available_at_admission_bytes,other_reserved_bytes) VALUES(?,?,?,?,?,?,?)`, id, fs.id, fs.path, fs.peak, fs.free, fs.free, other); err != nil {
				return fmt.Errorf("record disk job filesystem: %w", err)
			}
		}
		for _, p := range paths {
			if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_job_paths(job_lease_id,filesystem_id,canonical_path,role,peak_bytes) VALUES(?,?,?,?,?)`, id, p.fsid, p.path, p.role, p.peak); err != nil {
				return fmt.Errorf("record disk job path: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	r := DiskJobReceipt{ID: id, OwnerID: req.OwnerID, JobID: req.JobID, ProcessID: processID, ProcessStart: processStart, Status: "active", Filesystems: receipts, CreatedAt: now, UpdatedAt: now, LastHeartbeatAt: now, HeartbeatDeadline: deadline}
	for _, p := range paths {
		r.Paths = append(r.Paths, DiskJobPathReceipt{Path: p.path, Role: p.role, FilesystemID: p.fsid, PeakBytes: p.peak})
	}
	return r, capability, nil
}
