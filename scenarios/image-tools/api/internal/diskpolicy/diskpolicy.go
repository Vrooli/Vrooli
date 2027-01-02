// Package diskpolicy is the one place Image Tools shapes a disk reservation for
// the shared host ledger and describes the floor that ledger applies.
//
// Image Tools names no floor. The ledger holds every ordinary disk job to the
// host's disk_floor policy lever (`vrooli capacity policy get disk_floor`), and
// a write of at most 64 MiB in total to its small-write (metadata) floor. Where
// Image Tools shows or plans headroom it reads the floor from the broker.
package diskpolicy

import (
	"context"
	"errors"
	"fmt"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// SmallWriteMaxBytes is the most a small-write disk job may declare in total.
const SmallWriteMaxBytes = sharedcapacity.DiskJobMetadataMaxPeakBytes

// FloorReader reads the floor the shared ledger holds an ordinary disk job to.
// The shared broker implements it.
type FloorReader interface {
	DiskFloor(context.Context) (int64, error)
}

// Floor reads the host disk floor through floors.
func Floor(ctx context.Context, floors FloorReader) (int64, error) {
	if floors == nil {
		return 0, errors.New("diskpolicy: the shared disk floor is unavailable")
	}
	floor, err := floors.DiskFloor(ctx)
	if err != nil {
		return 0, fmt.Errorf("diskpolicy: read the shared disk floor: %w", err)
	}
	return floor, nil
}

// Request fills a ledger request for a write of the declared paths. Small
// writes use the ledger's small-write class; everything else is an ordinary job
// that the ledger holds to the host floor.
func Request(owner, job string, paths []sharedcapacity.DiskJobPath) sharedcapacity.DiskJobRequest {
	req := sharedcapacity.DiskJobRequest{OwnerID: owner, JobID: job, Paths: paths}
	if SmallWrite(paths) {
		req.Class = sharedcapacity.DiskJobClassMetadata
	}
	return req
}

// SmallWrite reports whether the declared peaks fit the ledger's small-write
// class.
func SmallWrite(paths []sharedcapacity.DiskJobPath) bool {
	var total int64
	for _, p := range paths {
		if p.PeakBytes <= 0 || total > SmallWriteMaxBytes-p.PeakBytes {
			return false
		}
		total += p.PeakBytes
	}
	return total > 0
}

func human(n int64) string { return fmt.Sprintf("%.1f GiB", float64(n)/float64(1<<30)) }

// Status is the diagnostic view of the policy on one filesystem.
type Status struct {
	Path                string   `json:"path"`
	FloorBytes          int64    `json:"floor_bytes"`
	FloorReasons        []string `json:"floor_reasons"`
	DiskTotalBytes      int64    `json:"disk_total_bytes"`
	FreeBytes           int64    `json:"free_bytes"`
	HeadroomBytes       int64    `json:"headroom_bytes"`
	FloorPercentOfDisk  float64  `json:"floor_percent_of_disk"`
	SmallWriteMaxBytes  int64    `json:"small_write_max_bytes"`
	SmallWriteFloor     string   `json:"small_write_floor"`
	InstallPeakFormula  string   `json:"install_peak_formula"`
	JobAdmissionSummary string   `json:"job_admission_summary"`
}

// Describe reports the host floor and the room above it at path.
func Describe(ctx context.Context, path string, floors FloorReader) (Status, error) {
	floor, err := Floor(ctx, floors)
	if err != nil {
		return Status{}, err
	}
	total, free, err := observe(path)
	if err != nil {
		return Status{}, err
	}
	st := Status{
		Path: path, FloorBytes: floor,
		FloorReasons:   []string{fmt.Sprintf("host disk floor %s: the shared capacity ledger holds every ordinary disk job to the host's disk_floor policy (`vrooli capacity policy get disk_floor`); Image Tools names no floor of its own", human(floor))},
		DiskTotalBytes: total, FreeBytes: free, HeadroomBytes: free - floor,
		SmallWriteMaxBytes:  SmallWriteMaxBytes,
		SmallWriteFloor:     "the shared ledger's small-write floor (8 GiB) for writes of at most 64 MiB in total, such as a link import",
		InstallPeakFormula:  "model install = artifact + max(10%, 64 MiB) at the model root + tool scratch max(128 MiB, min(artifact/16, 2 GiB)) + Hub cache allowance min(artifact, 512 MiB); growth extends the lease to observed bytes + 25% (at least 1 GiB) before each further write",
		JobAdmissionSummary: "a job is admitted when free space >= (every other active reservation) + this job's peak + the floor; when only other owners' in-flight reservations cause a denial the job waits and is admitted again instead of failing",
	}
	if total > 0 {
		st.FloorPercentOfDisk = float64(floor) / float64(total) * 100
	}
	return st, nil
}
