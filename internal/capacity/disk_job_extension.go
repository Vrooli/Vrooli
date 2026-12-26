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

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) ExtendDiskJob(ctx context.Context, id, capability string, processID int, processStart string, add []DiskJobPath) (DiskJobReceipt, error) {
	if len(add) == 0 {
		return DiskJobReceipt{}, fmt.Errorf("%w: at least one disk job path is required for extension", ErrInvalidClaim)
	}
	var receipt DiskJobReceipt
	newPaths, newFS, err := resolveDiskJobPaths(ctx, add)
	if err != nil {
		return DiskJobReceipt{}, err
	}
	err = s.mutateDiskJob(ctx, id, capability, processID, processStart, true, true, func(tx *sql.Tx, now time.Time) error {
		if _, err := settleLapsedDiskLeasesTx(ctx, tx, now); err != nil {
			return err
		}
		var jobFloor int64
		if err := tx.QueryRowContext(ctx, `SELECT floor_bytes FROM capacity_disk_jobs WHERE job_lease_id=? AND status='active'`, id).Scan(&jobFloor); err != nil {
			return err
		}
		if s.metadataJob(jobFloor) {
			var held int64
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(peak_bytes),0) FROM capacity_disk_job_paths WHERE job_lease_id=?`, id).Scan(&held); err != nil {
				return err
			}
			for _, p := range newPaths {
				held += p.peak
			}
			if held > DiskJobMetadataMaxPeakBytes {
				return fmt.Errorf("%w: a metadata disk job cannot grow beyond %d bytes; reserve an ordinary job instead", ErrDiskAdmissionDenied, DiskJobMetadataMaxPeakBytes)
			}
		}
		for _, p := range newPaths {
			var prior int64
			err := tx.QueryRowContext(ctx, `SELECT peak_bytes FROM capacity_disk_job_paths WHERE job_lease_id=? AND canonical_path=?`, id, p.path).Scan(&prior)
			if err == nil {
				if p.peak < prior {
					p.peak = prior
				}
				if _, err := tx.ExecContext(ctx, `UPDATE capacity_disk_job_paths SET peak_bytes=?,role=? WHERE job_lease_id=? AND canonical_path=?`, p.peak, p.role, id, p.path); err != nil {
					return err
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			} else if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_job_paths(job_lease_id,filesystem_id,canonical_path,role,peak_bytes) VALUES(?,?,?,?,?)`, id, p.fsid, p.path, p.role, p.peak); err != nil {
				return err
			}
		}
		for _, fs := range newFS {
			var currentPeak, floor, oldPeak int64
			if err := tx.QueryRowContext(ctx, `SELECT peak_bytes,floor_bytes FROM capacity_disk_job_filesystems f JOIN capacity_disk_jobs j USING(job_lease_id) WHERE job_lease_id=? AND filesystem_id=?`, id, fs.id).Scan(&currentPeak, &floor); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			floor = maxInt64(floor, jobFloor)
			otherJobs, othersFloor, err := activeDiskJobsOn(ctx, tx, fs.id, id)
			if err != nil {
				return err
			}
			floor = s.jobFloor(floor, othersFloor)
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(peak_bytes),0) FROM capacity_disk_job_paths WHERE job_lease_id=? AND filesystem_id=?`, id, fs.id).Scan(&oldPeak); err != nil {
				return err
			}
			if otherJobs > math.MaxInt64-oldPeak || otherJobs+oldPeak > math.MaxInt64-floor || fs.free < otherJobs+oldPeak+floor {
				return fmt.Errorf("%w: extension on filesystem %s would leave less than %d bytes", ErrDiskAdmissionDenied, fs.id, floor)
			}
			if currentPeak == 0 {
				if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_job_filesystems(job_lease_id,filesystem_id,filesystem_path,peak_bytes,baseline_free_bytes,available_at_admission_bytes,other_reserved_bytes) VALUES(?,?,?,?,?,?,?)`, id, fs.id, fs.path, oldPeak, fs.free, fs.free, otherJobs); err != nil {
					return err
				}
			} else if _, err := tx.ExecContext(ctx, `UPDATE capacity_disk_job_filesystems SET peak_bytes=? WHERE job_lease_id=? AND filesystem_id=?`, oldPeak, id, fs.id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET updated_at=?,last_heartbeat_at=?,heartbeat_deadline_at=? WHERE job_lease_id=? AND status='active'`, formatTime(now), formatTime(now), formatTime(now.Add(OperationLeaseTTL)), id)
		return err
	})
	if err != nil {
		return DiskJobReceipt{}, err
	}
	receipt, err = s.GetDiskJob(ctx, id)
	return receipt, err
}

// ReattachDiskJob transfers an active reservation to the current process after
// the previous producer identity has exited. It preserves the reservation and
// all path samples; callers must use the exact owner and stable job identity.
// The old capability is rotated and can no longer mutate the lease.
func (s *SQLiteStore) ReattachDiskJob(ctx context.Context, ownerID, jobID, id string) (DiskJobReceipt, string, error) {
	return s.reattachDiskJob(ctx, ownerID, jobID, id, false)
}

// ReattachDiskJobForCleanup transfers a lapsed receipt only to attest cleanup.
// It never renews or recreates an expired reservation.
func (s *SQLiteStore) ReattachDiskJobForCleanup(ctx context.Context, ownerID, jobID, id string) (DiskJobReceipt, string, error) {
	return s.reattachDiskJob(ctx, ownerID, jobID, id, true)
}

func (s *SQLiteStore) reattachDiskJob(ctx context.Context, ownerID, jobID, id string, allowLapsed bool) (DiskJobReceipt, string, error) {
	ownerID, jobID, id = strings.TrimSpace(ownerID), strings.TrimSpace(jobID), strings.TrimSpace(id)
	if s == nil || s.db == nil || ownerID == "" || jobID == "" || id == "" {
		return DiskJobReceipt{}, "", errors.New("disk job reattachment requires owner, job, and lease identity")
	}
	processID := os.Getpid()
	processStart, err := processStartIdentity(processID)
	if err != nil {
		return DiskJobReceipt{}, "", fmt.Errorf("identify current disk job producer: %w", err)
	}
	if !processIdentityMatches(processID, processStart) {
		return DiskJobReceipt{}, "", errors.New("current disk job producer identity is not live")
	}
	capability, err := newDiskJobCapability()
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	capHash := sha256.Sum256([]byte(capability))
	now := s.now()
	err = s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var storedOwner, storedJob, oldStart, status, deadlineText string
		var oldPID, clean int
		if err := tx.QueryRowContext(ctx, `SELECT owner_id,job_id,process_id,process_start,status,heartbeat_deadline_at,cleanup_verified FROM capacity_disk_jobs WHERE job_lease_id=?`, id).Scan(&storedOwner, &storedJob, &oldPID, &oldStart, &status, &deadlineText, &clean); err != nil {
			return err
		}
		if storedOwner != ownerID || storedJob != jobID {
			return fmt.Errorf("disk job lease does not match owner and stable job identity")
		}
		if status == "active" {
			deadline, err := sqliteutil.ParseRequiredTime(deadlineText)
			if err != nil {
				return err
			}
			if !deadline.After(now) {
				if _, err := settleLapsedDiskLeasesTx(ctx, tx, now); err != nil {
					return err
				}
				status = "reconciled"
			}
		}
		if status == "reconciled" && clean == 0 && !allowLapsed {
			return ErrDiskLeaseLapsed
		}
		if status != "active" && !(allowLapsed && status == "reconciled" && clean == 0) {
			return fmt.Errorf("disk job %s is not active", id)
		}
		if processIdentityMatches(oldPID, oldStart) {
			return fmt.Errorf("disk job process %d is still running with the recorded identity", oldPID)
		}
		res, err := tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET process_id=?,process_start=?,capability_hash=?,updated_at=?,last_heartbeat_at=CASE WHEN status='active' THEN ? ELSE last_heartbeat_at END,heartbeat_deadline_at=CASE WHEN status='active' THEN ? ELSE heartbeat_deadline_at END WHERE job_lease_id=? AND owner_id=? AND job_id=? AND status=? AND process_id=? AND process_start=?`, processID, processStart, hex.EncodeToString(capHash[:]), formatTime(now), formatTime(now), formatTime(now.Add(OperationLeaseTTL)), id, ownerID, jobID, status, oldPID, oldStart)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("disk job %s changed during reattachment", id)
		}
		return nil
	})
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	receipt, err := s.GetDiskJob(ctx, id)
	if err != nil {
		return DiskJobReceipt{}, "", err
	}
	return receipt, capability, nil
}

// mutateDiskJob verifies the lease owner and runs fn in one ledger transaction.
// serialized takes the fleet-wide admission lock and is for the mutations that
// are themselves admission decisions (a job raising its reserved peak). The
// rest - heartbeat, completion - are guarded single-row updates that SQLite
// already serializes; making them queue behind the admission lock stalled
// them for as long as any admission held it.
func (s *SQLiteStore) mutateDiskJob(ctx context.Context, id, capability string, processID int, processStart string, serialized, requireLive bool, fn func(*sql.Tx, time.Time) error) error {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || capability == "" {
		return fmt.Errorf("disk job lease id and capability are required")
	}
	if serialized {
		unlock, err := s.LockAdmission(ctx)
		if err != nil {
			return err
		}
		defer unlock()
	}
	now := s.now()
	var lapsed error
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		lapsed = nil
		var storedHash, storedStart, status, deadlineText string
		var storedPID, clean int
		if err := tx.QueryRowContext(ctx, `SELECT capability_hash,process_id,process_start,status,heartbeat_deadline_at,cleanup_verified FROM capacity_disk_jobs WHERE job_lease_id=?`, id).Scan(&storedHash, &storedPID, &storedStart, &status, &deadlineText, &clean); err != nil {
			return err
		}
		h := sha256.Sum256([]byte(capability))
		if storedHash != hex.EncodeToString(h[:]) || storedPID != processID || storedStart != processStart {
			return fmt.Errorf("disk job lease owner identity does not match")
		}
		if !processIdentityMatches(processID, processStart) {
			return fmt.Errorf("disk job owner process %d is stopped or its identity changed", processID)
		}
		if requireLive {
			deadline, err := sqliteutil.ParseRequiredTime(deadlineText)
			if err != nil {
				return err
			}
			switch classifyDiskJobLease(status, clean != 0, deadline, now) {
			case diskJobLeaseClosed:
				return fmt.Errorf("disk job %s is not active", id)
			case diskJobLeaseLapsed:
				// Settle in this transaction so admission stops counting the
				// peak now, and commit it: the refusal below is not a rollback.
				if _, err := settleLapsedDiskLeasesTx(ctx, tx, now); err != nil {
					return err
				}
				lapsed = fmt.Errorf("%w: disk job %s missed its heartbeat deadline %s; reserve again before writing", ErrDiskLeaseLapsed, id, deadlineText)
				return nil
			}
		}
		return fn(tx, now)
	})
	if err != nil {
		return err
	}
	return lapsed
}
