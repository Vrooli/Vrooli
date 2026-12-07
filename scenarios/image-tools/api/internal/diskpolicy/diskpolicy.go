// Package diskpolicy is the one place Image Tools decides how much free disk a
// write must leave behind, and how much of the disk a job may ask the shared
// host ledger to hold.
//
// The install-sized floor is 120 GiB: the promise a multi-gigabyte checkpoint
// download must keep for the host. A write that is genuinely small is not held
// to that promise, because doing so refused a 300 MB safety classifier on a host
// that merely sat inside the install floor. There are three classes:
//
//   - metadata writes (at most 64 MiB total) use the ledger's small-write class;
//   - bounded acquisitions (at most 2 GiB total) use the 8 GiB bounded floor;
//   - everything else uses the install floor, which an operator may only raise
//     with IMAGE_TOOLS_DISK_FLOOR.
//
// The bounded class applies to both the pre-acquisition headroom check
// (ForAcquisition) and the ledger reservation (Request), so the decision is the
// same wherever it is made.
package diskpolicy

import (
	"fmt"
	"strings"

	"github.com/vrooli/api-core/retention"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

const (
	// EnvFloor raises the floor above the host minimum (for example "200GiB").
	// A value below the host minimum is ignored and reported, never applied.
	EnvFloor = "IMAGE_TOOLS_DISK_FLOOR"

	// HostMinimumFloorBytes is the ordinary-job floor the shared capacity ledger
	// enforces for every owner (internal/capacity, "cannot be lowered below 120
	// GiB outside tests"). The ledger raises any lower request to this value, so
	// requesting less changes nothing; it is mirrored here so the request, the
	// storage planner and the diagnostics agree with the ledger.
	HostMinimumFloorBytes int64 = 120 << 30

	// SmallWriteMaxBytes is the most a small-write disk job may declare in total.
	SmallWriteMaxBytes = sharedcapacity.DiskJobMetadataMaxPeakBytes

	// SmallAcquisitionMaxPeakBytes is the largest write that may use the
	// bounded acquisition floor instead of the install-sized host floor. A
	// safety classifier or a LoRA is a few hundred MB; holding it to the same
	// 120 GiB promise as a 40 GB diffusion checkpoint refused useful work on a
	// host that was merely inside the install floor.
	SmallAcquisitionMaxPeakBytes int64 = 2 << 30

	// SmallAcquisitionFloorBytes is the free space a bounded acquisition must
	// leave. It is well above the write itself, so a host that is truly out of
	// space still refuses.
	SmallAcquisitionFloorBytes int64 = 8 << 30
)

// Floor is the resolved post-job free-space requirement and why.
type Floor struct {
	Bytes   int64    `json:"bytes"`
	Reasons []string `json:"reasons"`
	// OperatorRaised records that IMAGE_TOOLS_DISK_FLOOR set a value above the
	// host minimum. A raised floor applies to every write, including small ones.
	OperatorRaised bool `json:"operator_raised,omitempty"`
}

// Resolve reads the operator override and returns the floor.
func Resolve(getenv func(string) string) Floor {
	f := Floor{Bytes: HostMinimumFloorBytes, Reasons: []string{
		fmt.Sprintf("host minimum %s: the shared capacity ledger refuses to hold an ordinary disk job to less, so Image Tools asks for exactly that and no private number", human(HostMinimumFloorBytes)),
	}}
	raw := ""
	if getenv != nil {
		raw = strings.TrimSpace(getenv(EnvFloor))
	}
	if raw == "" {
		return f
	}
	v, err := retention.ParseBytes(raw)
	switch {
	case err != nil || v < 0:
		f.Reasons = append(f.Reasons, fmt.Sprintf("%s=%q is not a size such as 200GiB: ignored", EnvFloor, raw))
	case v <= HostMinimumFloorBytes:
		f.Reasons = append(f.Reasons, fmt.Sprintf("%s=%s is not above the host minimum: ignored (the ledger would raise it anyway)", EnvFloor, human(v)))
	default:
		f.Bytes = v
		f.OperatorRaised = true
		f.Reasons = append(f.Reasons, fmt.Sprintf("operator raised the floor to %s with %s", human(v), EnvFloor))
	}
	return f
}

// ForAcquisition returns the floor a write of need bytes must leave behind.
// Writes below SmallAcquisitionMaxPeakBytes use the bounded floor unless an
// operator raised the floor explicitly; everything else keeps the configured
// install-sized floor. Callers use this for the pre-acquisition headroom check,
// and Request applies the same rule to the ledger reservation.
func (f Floor) ForAcquisition(need int64) Floor {
	if f.OperatorRaised || need <= 0 || need > SmallAcquisitionMaxPeakBytes {
		return f
	}
	out := f
	out.Bytes = SmallAcquisitionFloorBytes
	out.Reasons = append(append([]string(nil), f.Reasons...), fmt.Sprintf(
		"bounded acquisition %s leaves %s free instead of the install floor: the write is at most %s",
		human(need), human(SmallAcquisitionFloorBytes), human(SmallAcquisitionMaxPeakBytes)))
	return out
}

// Request fills a ledger request for a write of the declared paths: small
// writes use the ledger's small-write class, bounded acquisitions use the
// bounded floor, and everything else is held to the configured floor.
func (f Floor) Request(owner, job string, paths []sharedcapacity.DiskJobPath) sharedcapacity.DiskJobRequest {
	req := sharedcapacity.DiskJobRequest{OwnerID: owner, JobID: job, Paths: paths, FloorBytes: f.Bytes}
	if SmallWrite(paths) {
		req.Class = sharedcapacity.DiskJobClassMetadata
		req.FloorBytes = 0
		return req
	}
	if peak, ok := totalPeak(paths); ok && !f.OperatorRaised && peak <= SmallAcquisitionMaxPeakBytes {
		req.FloorBytes = SmallAcquisitionFloorBytes
	}
	return req
}

// totalPeak sums declared peaks and reports whether the declaration is usable.
func totalPeak(paths []sharedcapacity.DiskJobPath) (int64, bool) {
	var total int64
	for _, p := range paths {
		if p.PeakBytes <= 0 || total > int64(^uint64(0)>>1)-p.PeakBytes {
			return 0, false
		}
		total += p.PeakBytes
	}
	return total, total > 0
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

// Headroom is the free space left above the floor (negative when below it).
func (f Floor) Headroom(freeBytes int64) int64 { return freeBytes - f.Bytes }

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

// Describe reports the floor and the room above it at path.
func Describe(path string, getenv func(string) string) (Status, error) {
	f := Resolve(getenv)
	total, free, err := observe(path)
	if err != nil {
		return Status{}, err
	}
	st := Status{
		Path: path, FloorBytes: f.Bytes, FloorReasons: f.Reasons,
		DiskTotalBytes: total, FreeBytes: free, HeadroomBytes: f.Headroom(free),
		SmallWriteMaxBytes:  SmallWriteMaxBytes,
		SmallWriteFloor:     "the shared ledger's small-write floor (8 GiB) for writes of at most 64 MiB in total, such as a link import",
		InstallPeakFormula:  "model install = artifact + max(10%, 64 MiB) at the model root + tool scratch max(128 MiB, min(artifact/16, 2 GiB)) + Hub cache allowance min(artifact, 512 MiB); growth extends the lease to observed bytes + 25% (at least 1 GiB) before each further write",
		JobAdmissionSummary: fmt.Sprintf("a job is admitted when free space >= (every other active reservation) + this job's peak + the floor; writes of at most %s use the bounded %s floor instead of the install floor, and when only other owners' in-flight reservations cause a denial the job waits and is admitted again instead of failing", human(SmallAcquisitionMaxPeakBytes), human(SmallAcquisitionFloorBytes)),
	}
	if total > 0 {
		st.FloorPercentOfDisk = float64(f.Bytes) / float64(total) * 100
	}
	return st, nil
}
