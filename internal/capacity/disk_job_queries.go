package capacity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

func (s *SQLiteStore) GetDiskJob(ctx context.Context, id string) (DiskJobReceipt, error) {
	if s == nil || s.db == nil {
		return DiskJobReceipt{}, errors.New("capacity store is unavailable")
	}
	var r DiskJobReceipt
	var created, updated, heartbeat, deadline string
	var clean int
	err := s.db.QueryRowContext(ctx, `SELECT job_lease_id,owner_id,job_id,process_id,process_start,status,created_at,updated_at,last_heartbeat_at,heartbeat_deadline_at,cleanup_verified FROM capacity_disk_jobs WHERE job_lease_id=?`, id).Scan(&r.ID, &r.OwnerID, &r.JobID, &r.ProcessID, &r.ProcessStart, &r.Status, &created, &updated, &heartbeat, &deadline, &clean)
	if err != nil {
		return r, err
	}
	r.CreatedAt, err = sqliteutil.ParseRequiredTime(created)
	if err != nil {
		return r, err
	}
	r.UpdatedAt, err = sqliteutil.ParseRequiredTime(updated)
	if err != nil {
		return r, err
	}
	r.LastHeartbeatAt, err = sqliteutil.ParseRequiredTime(heartbeat)
	if err != nil {
		return r, err
	}
	r.HeartbeatDeadline, err = sqliteutil.ParseRequiredTime(deadline)
	if err != nil {
		return r, err
	}
	r.CleanupVerified = clean != 0
	rows, err := s.db.QueryContext(ctx, `SELECT p.canonical_path,p.role,p.filesystem_id,p.peak_bytes FROM capacity_disk_job_paths p WHERE p.job_lease_id=? ORDER BY p.filesystem_id,p.canonical_path`, id)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var p DiskJobPathReceipt
		if err := rows.Scan(&p.Path, &p.Role, &p.FilesystemID, &p.PeakBytes); err != nil {
			rows.Close()
			return r, err
		}
		r.Paths = append(r.Paths, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return r, err
	}
	rows.Close()
	for i := range r.Paths {
		p := &r.Paths[i]
		samples, err := s.db.QueryContext(ctx, `SELECT bytes,baseline_bytes,delta_bytes,reserved_peak_bytes,exceeded_reserved_peak,observed_at FROM capacity_disk_job_path_samples WHERE job_lease_id=? AND canonical_path=? ORDER BY sample_id`, id, p.Path)
		if err != nil {
			return r, err
		}
		for samples.Next() {
			var sample DiskJobPathSample
			var observed string
			var exceeded int
			if err := samples.Scan(&sample.Bytes, &sample.BaselineBytes, &sample.DeltaBytes, &sample.ReservedPeakBytes, &exceeded, &observed); err != nil {
				samples.Close()
				return r, err
			}
			sample.Path, sample.FilesystemID = p.Path, p.FilesystemID
			sample.ObservedAt, err = sqliteutil.ParseRequiredTime(observed)
			if err != nil {
				samples.Close()
				return r, err
			}
			sample.ExceedsPeak = exceeded != 0
			p.Samples = append(p.Samples, sample)
		}
		if err := samples.Err(); err != nil {
			samples.Close()
			return r, err
		}
		samples.Close()
	}
	rows, err = s.db.QueryContext(ctx, `SELECT filesystem_id,peak_bytes,j.floor_bytes,available_at_admission_bytes,other_reserved_bytes,actual_delta_bytes FROM capacity_disk_job_filesystems f JOIN capacity_disk_jobs j USING(job_lease_id) WHERE f.job_lease_id=? ORDER BY filesystem_id`, id)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var f DiskJobFilesystem
		var delta sql.NullInt64
		f.ActualDeltaBasis = diskJobActualDeltaBasis
		if err := rows.Scan(&f.FilesystemID, &f.PeakBytes, &f.FloorBytes, &f.AvailableBytes, &f.OtherReservedBytes, &delta); err != nil {
			rows.Close()
			return r, err
		}
		if delta.Valid {
			f.ActualDeltaBytes = &delta.Int64
		}
		r.Filesystems = append(r.Filesystems, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return r, err
	}
	rows.Close()
	return r, nil
}

func (s *SQLiteStore) ListDiskJobs(ctx context.Context, activeOnly bool) ([]DiskJobReceipt, error) {
	return s.listDiskJobs(ctx, "", activeOnly)
}

// ListDiskJobsForOwner returns only receipts for one scenario owner, avoiding
// a read of other owners' paths through shared adapters.
func (s *SQLiteStore) ListDiskJobsForOwner(ctx context.Context, ownerID string, activeOnly bool) ([]DiskJobReceipt, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, fmt.Errorf("disk job owner id is required")
	}
	return s.listDiskJobs(ctx, strings.TrimSpace(ownerID), activeOnly)
}

func (s *SQLiteStore) listDiskJobs(ctx context.Context, ownerID string, activeOnly bool) ([]DiskJobReceipt, error) {
	query := `SELECT job_lease_id FROM capacity_disk_jobs`
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if ownerID != "" {
		conditions = append(conditions, `owner_id=?`)
		args = append(args, ownerID)
	}
	if activeOnly {
		conditions = append(conditions, `status='active'`)
	}
	if len(conditions) > 0 {
		query += ` WHERE ` + strings.Join(conditions, ` AND `)
	}
	query += ` ORDER BY created_at,job_lease_id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]DiskJobReceipt, 0, len(ids))
	for _, id := range ids {
		r, e := s.GetDiskJob(ctx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, nil
}

// ListDiskHeadroom refreshes free bytes for all filesystems that have active
// reservations and subtracts every active peak plus the strongest enforced
// floor. This is observational only; it must never be used as a replacement
// for atomic ReserveDiskJob admission.
func (s *SQLiteStore) ListDiskHeadroom(ctx context.Context) (DiskHeadroomSnapshot, error) {
	out := DiskHeadroomSnapshot{ActiveJobs: []DiskJobReceipt{}, Filesystems: []DiskFilesystemHeadroom{}}
	// Observation takes no admission lock: it reads committed rows and changes
	// nothing, so holding the fleet-wide lock across its filesystem probes only
	// delayed real admissions. Lapsed leases are settled first so the view
	// matches what admission would count.
	if _, err := s.SettleLapsedDiskLeases(ctx); err != nil {
		return out, err
	}
	hostFloor, err := s.HostDiskFloor(ctx)
	if err != nil {
		return out, err
	}
	out.ObservedAt = s.now()
	out.ActiveJobs, err = s.ListDiskJobs(ctx, true)
	if err != nil {
		return out, err
	}

	rows, err := s.db.QueryContext(ctx, `SELECT filesystem_id, filesystem_path FROM capacity_disk_job_filesystems f JOIN capacity_disk_jobs j USING(job_lease_id) WHERE j.status='active' ORDER BY filesystem_id, filesystem_path`)
	if err != nil {
		return out, err
	}
	paths := map[string]string{}
	for rows.Next() {
		var fsid, path string
		if err := rows.Scan(&fsid, &path); err != nil {
			rows.Close()
			return out, err
		}
		if paths[fsid] == "" {
			paths[fsid] = path
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	if err := rows.Close(); err != nil {
		return out, err
	}
	fsids := make([]string, 0, len(paths))
	for fsid := range paths {
		fsids = append(fsids, fsid)
	}
	sort.Strings(fsids)
	for _, expectedID := range fsids {
		path := paths[expectedID]
		canonical, fsid, free, err := diskFilesystem(path)
		if err != nil {
			return out, err
		}
		if fsid != expectedID {
			return out, fmt.Errorf("filesystem identity changed for %s: recorded %s, observed %s", path, expectedID, fsid)
		}
		reserved, jobsFloor, err := activeDiskJobsOn(ctx, s.db, fsid, "")
		if err != nil {
			return out, err
		}
		floor := maxInt64(hostFloor, jobsFloor)
		if reserved > math.MaxInt64-floor {
			return out, fmt.Errorf("active reservations and floor overflow accounting range on filesystem %s", fsid)
		}
		out.Filesystems = append(out.Filesystems, DiskFilesystemHeadroom{
			FilesystemID: fsid, ProbePath: canonical, CurrentFreeBytes: free,
			ActiveReservedBytes: reserved, FloorBytes: floor,
			SafeAdditionalPeakBytes: free - reserved - floor,
		})
	}
	return out, nil
}

// ObserveDiskJob reports conservative additional lease capacity on each
// filesystem. The calculation keeps this job's full current peak reserved;
// owners must request an extension before increasing their write bound.
func (s *SQLiteStore) ObserveDiskJob(ctx context.Context, id, capability string, processID int, processStart string) (DiskJobHeadroom, error) {
	var out DiskJobHeadroom
	if strings.TrimSpace(id) == "" || capability == "" {
		return out, fmt.Errorf("disk job lease id and capability are required")
	}
	// Settle first so the headroom reported here excludes leases admission
	// would no longer count, including this job's own if it lapsed.
	if _, err := s.SettleLapsedDiskLeases(ctx); err != nil {
		return out, err
	}
	if err := s.verifyDiskJobOwner(ctx, id, capability, processID, processStart); err != nil {
		return out, err
	}
	r, err := s.GetDiskJob(ctx, id)
	if err != nil {
		return out, err
	}
	out.LeaseID = r.ID
	out.Status = r.Status
	if r.Status != "active" {
		return out, nil
	}
	for _, f := range r.Filesystems {
		var probePath string
		var floor int64
		if err := s.db.QueryRowContext(ctx, `SELECT filesystem_path,j.floor_bytes FROM capacity_disk_job_filesystems x JOIN capacity_disk_jobs j USING(job_lease_id) WHERE x.job_lease_id=? AND x.filesystem_id=?`, id, f.FilesystemID).Scan(&probePath, &floor); err != nil {
			return out, err
		}
		_, fsid, free, err := diskFilesystem(probePath)
		if err != nil {
			return out, err
		}
		if fsid != f.FilesystemID {
			return out, fmt.Errorf("filesystem identity changed for %s", probePath)
		}
		other, othersFloor, err := activeDiskJobsOn(ctx, s.db, fsid, id)
		if err != nil {
			return out, err
		}
		floor = s.jobFloor(floor, othersFloor)
		additional := int64(0)
		if other <= math.MaxInt64-f.PeakBytes && other+f.PeakBytes <= math.MaxInt64-floor {
			remaining := free - (other + f.PeakBytes + floor)
			if remaining > 0 {
				additional = remaining
			}
		}
		out.Filesystems = append(out.Filesystems, DiskJobHeadroomFilesystem{FilesystemID: fsid, CurrentFreeBytes: free, OtherReservedBytes: other, CurrentJobPeakBytes: f.PeakBytes, FloorBytes: floor, SafeAdditionalPeakBytes: additional})
	}
	return out, nil
}
