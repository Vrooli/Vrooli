package capacity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) HeartbeatDiskJob(ctx context.Context, id, capability string, processID int, processStart string) error {
	return s.mutateDiskJob(ctx, id, capability, processID, processStart, false, true, func(tx *sql.Tx, now time.Time) error {
		res, err := tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET updated_at=?,last_heartbeat_at=?,heartbeat_deadline_at=? WHERE job_lease_id=? AND status='active'`, formatTime(now), formatTime(now), formatTime(now.Add(OperationLeaseTTL)), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("disk job %s is not active", id)
		}
		return nil
	})
}

// SampleDiskJobPath stores an owner-measured byte count for an already
// admitted canonical write path. Passing a largerPeakBytes atomically raises
// that path's reservation only if current filesystem capacity still preserves
// every active reservation and the strongest floor.
func (s *SQLiteStore) SampleDiskJobPath(ctx context.Context, id, capability string, processID int, processStart, path, dockerContainer, dockerDestination string, dockerUpperDir, dockerRootDir bool, bytes, largerPeakBytes int64) (DiskJobReceipt, error) {
	if bytes < 0 || largerPeakBytes < 0 || strings.TrimSpace(path) == "" {
		return DiskJobReceipt{}, fmt.Errorf("disk job path sample requires a path and nonnegative byte counts")
	}
	if err := s.verifyDiskJobOwner(ctx, id, capability, processID, processStart); err != nil {
		return DiskJobReceipt{}, err
	}
	canonical, fsid, _, probePath, err := resolveDiskJobPath(ctx, DiskJobPath{Path: path, DockerContainer: dockerContainer, DockerDestination: dockerDestination, DockerUpperDir: dockerUpperDir, DockerRootDir: dockerRootDir, PeakBytes: 1})
	if err != nil {
		return DiskJobReceipt{}, err
	}
	err = s.mutateDiskJob(ctx, id, capability, processID, processStart, largerPeakBytes > 0, true, func(tx *sql.Tx, now time.Time) error {
		if largerPeakBytes > 0 {
			if _, err := settleLapsedDiskLeasesTx(ctx, tx, now); err != nil {
				return err
			}
		}
		currentFS, currentProbe, err := diskJobFilesystemIdentity(canonical)
		if err != nil {
			if _, _, _, probeErr := diskFilesystem(canonical); probeErr != nil {
				return err
			}
			currentFS = fsid
		}
		if currentFS != fsid {
			return fmt.Errorf("sampled path filesystem identity changed: initial=%s current=%s", fsid, currentFS)
		}
		var declaredFS string
		var oldPeak int64
		if err := tx.QueryRowContext(ctx, `SELECT filesystem_id,peak_bytes FROM capacity_disk_job_paths WHERE job_lease_id=? AND canonical_path=?`, id, canonical).Scan(&declaredFS, &oldPeak); err != nil {
			return fmt.Errorf("sample path is not declared by this lease: %w", err)
		}
		if declaredFS != fsid {
			return fmt.Errorf("sampled path filesystem identity changed: lease=%s current=%s", declaredFS, fsid)
		}
		var baseline, previous int64
		lookupErr := tx.QueryRowContext(ctx, `SELECT baseline_bytes,bytes FROM capacity_disk_job_path_samples WHERE job_lease_id=? AND canonical_path=? ORDER BY sample_id DESC LIMIT 1`, id, canonical).Scan(&baseline, &previous)
		if errors.Is(lookupErr, sql.ErrNoRows) {
			baseline, previous = bytes, bytes
		} else if lookupErr != nil {
			return lookupErr
		} else if bytes < previous {
			return fmt.Errorf("disk path byte sample decreased from %d to %d; preserve monotonic evidence", previous, bytes)
		}
		delta := bytes - baseline
		if largerPeakBytes > 0 {
			if largerPeakBytes < oldPeak || largerPeakBytes < delta {
				return fmt.Errorf("requested peak %d must cover prior peak %d and measured delta %d", largerPeakBytes, oldPeak, delta)
			}
			if largerPeakBytes > oldPeak {
				_, currentFS, free, err := diskFilesystem(currentProbe)
				if err != nil {
					_, currentFS, free, err = diskFilesystem(probePath)
					if err != nil {
						return err
					}
				}
				if currentFS != fsid {
					return fmt.Errorf("filesystem identity changed for %s", canonical)
				}
				var currentPathPeak, floor int64
				if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(peak_bytes),0) FROM capacity_disk_job_paths WHERE job_lease_id=? AND filesystem_id=?`, id, fsid).Scan(&currentPathPeak); err != nil {
					return err
				}
				if currentPathPeak < oldPeak || currentPathPeak-oldPeak > math.MaxInt64-(largerPeakBytes-oldPeak) {
					return fmt.Errorf("filesystem peak overflow on %s", fsid)
				}
				currentPathPeak = currentPathPeak - oldPeak + largerPeakBytes
				if err := tx.QueryRowContext(ctx, `SELECT floor_bytes FROM capacity_disk_jobs WHERE job_lease_id=? AND status='active'`, id).Scan(&floor); err != nil {
					return err
				}
				otherJobs, othersFloor, err := activeDiskJobsOn(ctx, tx, fsid, id)
				if err != nil {
					return err
				}
				if s.metadataJob(floor) {
					var held int64
					if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(peak_bytes),0) FROM capacity_disk_job_paths WHERE job_lease_id=?`, id).Scan(&held); err != nil {
						return err
					}
					if held-oldPeak+largerPeakBytes > DiskJobMetadataMaxPeakBytes {
						return fmt.Errorf("%w: a metadata disk job cannot grow beyond %d bytes; reserve an ordinary job instead", ErrDiskAdmissionDenied, DiskJobMetadataMaxPeakBytes)
					}
				}
				floor = s.jobFloor(floor, othersFloor)
				if otherJobs > math.MaxInt64-currentPathPeak || otherJobs+currentPathPeak > math.MaxInt64-floor || free < otherJobs+currentPathPeak+floor {
					return fmt.Errorf("%w: measured path extension on %s would violate reserved peaks or %d-byte floor", ErrDiskAdmissionDenied, fsid, floor)
				}
				if _, err := tx.ExecContext(ctx, `UPDATE capacity_disk_job_paths SET peak_bytes=? WHERE job_lease_id=? AND canonical_path=?`, largerPeakBytes, id, canonical); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE capacity_disk_job_filesystems SET peak_bytes=? WHERE job_lease_id=? AND filesystem_id=?`, currentPathPeak, id, fsid); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_disk_job_path_samples(job_lease_id,canonical_path,filesystem_id,bytes,baseline_bytes,delta_bytes,reserved_peak_bytes,exceeded_reserved_peak,observed_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, canonical, fsid, bytes, baseline, delta, oldPeak, boolToInt(delta > oldPeak), formatTime(now)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET updated_at=?,last_heartbeat_at=?,heartbeat_deadline_at=? WHERE job_lease_id=?`, formatTime(now), formatTime(now), formatTime(now.Add(OperationLeaseTTL)), id)
		return err
	})
	if err != nil {
		return DiskJobReceipt{}, err
	}
	return s.GetDiskJob(ctx, id)
}

func (s *SQLiteStore) verifyDiskJobOwner(ctx context.Context, id, capability string, processID int, processStart string) error {
	if s == nil || s.db == nil || strings.TrimSpace(id) == "" || capability == "" {
		return fmt.Errorf("disk job lease id and capability are required")
	}
	var storedHash, storedStart, status, deadlineText string
	var storedPID, clean int
	if err := s.db.QueryRowContext(ctx, `SELECT capability_hash,process_id,process_start,status,heartbeat_deadline_at,cleanup_verified FROM capacity_disk_jobs WHERE job_lease_id=?`, id).Scan(&storedHash, &storedPID, &storedStart, &status, &deadlineText, &clean); err != nil {
		return err
	}
	h := sha256.Sum256([]byte(capability))
	if storedHash != hex.EncodeToString(h[:]) || storedPID != processID || storedStart != processStart {
		return fmt.Errorf("disk job lease owner identity does not match")
	}
	if !processIdentityMatches(processID, processStart) {
		return fmt.Errorf("disk job owner process %d is stopped or its identity changed", processID)
	}
	deadline, err := sqliteutil.ParseRequiredTime(deadlineText)
	if err != nil {
		return err
	}
	switch classifyDiskJobLease(status, clean != 0, deadline, s.now()) {
	case diskJobLeaseClosed:
		return fmt.Errorf("disk job %s is not active", id)
	case diskJobLeaseLapsed:
		return fmt.Errorf("%w: disk job %s missed its heartbeat deadline %s; reserve again before writing", ErrDiskLeaseLapsed, id, deadlineText)
	}
	return nil
}

func (s *SQLiteStore) CompleteDiskJob(ctx context.Context, id, capability string, processID int, processStart string) (DiskJobReceipt, error) {
	// Completion frees capacity; it decides nothing, so it never queues behind
	// the admission lock. A release that cannot get the lock inside its short
	// bounded context used to fail jobs that had already succeeded.
	err := s.mutateDiskJob(ctx, id, capability, processID, processStart, false, false, func(tx *sql.Tx, now time.Time) error {
		if err := recordDiskJobGrowth(ctx, tx, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET status='completed',cleanup_verified=1,updated_at=? WHERE job_lease_id=? AND (status='active' OR (status='reconciled' AND cleanup_verified=0))`, formatTime(now), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("disk job %s is not active", id)
		}
		return nil
	})
	if err != nil {
		return DiskJobReceipt{}, err
	}
	return s.GetDiskJob(ctx, id)
}

// ReconcileDiskJob is the explicit crash/cancel recovery path. It releases an
// abandoned lease only after the caller verifies cleanup and the capacity
// owner independently confirms that the bound process identity is gone.
func (s *SQLiteStore) ReconcileDiskJob(ctx context.Context, id string, processStoppedVerified, cleanupVerified bool) (DiskJobReceipt, error) {
	if !processStoppedVerified || !cleanupVerified {
		return DiskJobReceipt{}, fmt.Errorf("disk job reconciliation requires verified stopped process and verified cleanup")
	}
	now := s.now()
	err := s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		var pid int
		var start, status string
		if err := tx.QueryRowContext(ctx, `SELECT process_id,process_start,status FROM capacity_disk_jobs WHERE job_lease_id=?`, id).Scan(&pid, &start, &status); err != nil {
			return err
		}
		if status != "active" {
			return fmt.Errorf("disk job %s is not active", id)
		}
		if processIdentityMatches(pid, start) {
			return fmt.Errorf("disk job process %d is still running with the recorded identity", pid)
		}
		if err := recordDiskJobGrowth(ctx, tx, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE capacity_disk_jobs SET status='reconciled',cleanup_verified=1,updated_at=? WHERE job_lease_id=? AND status='active'`, formatTime(now), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("disk job %s is not active", id)
		}
		return nil
	})
	if err != nil {
		return DiskJobReceipt{}, err
	}
	return s.GetDiskJob(ctx, id)
}

func recordDiskJobGrowth(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, `SELECT filesystem_id,baseline_free_bytes,filesystem_path FROM capacity_disk_job_filesystems WHERE job_lease_id=?`, id)
	if err != nil {
		return err
	}
	type baseline struct {
		fsid string
		free int64
		path string
	}
	var baselines []baseline
	for rows.Next() {
		var b baseline
		if err := rows.Scan(&b.fsid, &b.free, &b.path); err != nil {
			rows.Close()
			return err
		}
		baselines = append(baselines, b)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, b := range baselines {
		_, fsid, free, err := diskFilesystem(b.path)
		if err != nil {
			return fmt.Errorf("measure completion filesystem %s: %w", b.fsid, err)
		}
		if fsid != b.fsid {
			return fmt.Errorf("filesystem identity changed for %s (was %s, now %s)", b.path, b.fsid, fsid)
		}
		delta := b.free - free
		if _, err := tx.ExecContext(ctx, `UPDATE capacity_disk_job_filesystems SET actual_delta_bytes=? WHERE job_lease_id=? AND filesystem_id=?`, delta, id, b.fsid); err != nil {
			return err
		}
	}
	return nil
}
