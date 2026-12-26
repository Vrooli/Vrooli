package ai

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"slices"
	"strconv"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/diskpolicy"
	"image-tools/internal/fetch"
	"image-tools/internal/jobs"
)

func (a *workAdmission) reserveDisk() error {
	e, job, meta, group, pl, ctx := a.engine, a.job, a.meta, a.group, a.payload, a.group.ctx
	rootProvider, ok := e.deps.Store.(interface {
		ReservationRoot(context.Context) (string, error)
	})
	if !ok {
		return errors.New("ai: blob store does not expose its routed output filesystem for disk admission")
	}
	outputRoot, err := rootProvider.ReservationRoot(ctx)
	if err != nil {
		return fmt.Errorf("ai: resolve output filesystem for disk admission: %w", err)
	}
	inputPixels, err := e.diskInputPixelCounts(ctx, pl)
	if err != nil {
		return err
	}
	outputPeak, tempPeak, err := estimateDiskPeakForInputs(pl, inputPixels)
	if err != nil {
		return err
	}
	lease, err := e.deps.Disk.ReserveDiskJob(ctx, diskpolicy.Request(
		// The jobs scheduler can re-run admission for the same durable job
		// after a capacity-busy refusal. Disk receipts are immutable and
		// owner/job keys are unique, so give each admission attempt a distinct
		// job key while keeping the owner tied to the durable image job.
		"image-tools:"+job.ID, job.ID+"/admission/"+uuid.NewString(),
		[]sharedcapacity.DiskJobPath{
			{Path: outputRoot, Role: "generated-output-and-publication", PeakBytes: outputPeak},
			{Path: os.TempDir(), Role: "worker-temporary-files", PeakBytes: tempPeak},
		},
	))
	if err != nil {
		return diskAdmissionError(ctx, e.deps.Disk, err, outputRoot, outputPeak+tempPeak)
	}
	if lease == nil {
		return errors.New("ai: disk admission returned no job lease")
	}
	group.renew("disk job", lease)
	reservation := lease.Reservation()
	meta["disk_job_reservation_id"] = reservation.ID
	meta["disk_job_attempt_id"] = reservation.JobID
	meta["disk_job_filesystems"] = strconv.Itoa(len(reservation.Filesystems))
	for i, filesystem := range reservation.Filesystems {
		prefix := fmt.Sprintf("disk_job_filesystem_%d_", i)
		meta[prefix+"id"] = filesystem.FilesystemID
		meta[prefix+"peak_bytes"] = strconv.FormatInt(filesystem.PeakBytes, 10)
		meta[prefix+"available_bytes"] = strconv.FormatInt(filesystem.AvailableBytes, 10)
		meta[prefix+"other_reserved_bytes"] = strconv.FormatInt(filesystem.OtherReservedBytes, 10)
	}

	return nil
}

func recordDiskJobCompletionMeta(meta map[string]string, receipt sharedcapacity.DiskJobReceipt) {
	meta["disk_job_completion_status"] = receipt.Status
	meta["disk_job_completion_filesystems"] = strconv.Itoa(len(receipt.Filesystems))
	for i, filesystem := range receipt.Filesystems {
		prefix := fmt.Sprintf("disk_job_filesystem_%d_", i)
		meta[prefix+"completion_actual_delta_status"] = "unavailable"
		if filesystem.ActualDeltaBytes != nil {
			meta[prefix+"actual_delta_bytes"] = strconv.FormatInt(*filesystem.ActualDeltaBytes, 10)
			meta[prefix+"actual_delta_basis"] = filesystem.ActualDeltaBasis
			meta[prefix+"completion_actual_delta_status"] = "measured"
		}
	}
}

const (
	maxDiskImagePixels            int64 = 128_000_000
	imageToolsDiskPlanningCeiling int64 = 25 << 30
)

// estimateDiskPeak bounds managed outputs and temporary raster materialization
// from the image ingest limits. Unknown input dimensions use the maximum allowed
// pixel area; all arithmetic is checked before admission.
func estimateDiskPeak(pl Payload) (outputBytes, tempBytes int64, err error) {
	return estimateDiskPeakForInputs(pl, nil)
}

// diskAdmissionError separates the two reasons the shared ledger denies a job.
// When the disk itself is too full for this job above the floor, the job fails
// with the numbers. When raw free space would have been enough and the denial is
// other owners' in-flight reservations (a large model install, another
// scenario's job), nothing is wrong with this job: it waits and is admitted
// again like any busy capacity claim instead of failing.
func diskAdmissionError(ctx context.Context, floors diskpolicy.FloorReader, err error, outputRoot string, peak int64) error {
	if !errors.Is(err, sharedcapacity.ErrDiskAdmissionDenied) {
		return fmt.Errorf("ai: reserve complete disk job peak: %w", err)
	}
	floor, floorErr := diskpolicy.Floor(ctx, floors)
	if floorErr != nil {
		return fmt.Errorf("ai: reserve complete disk job peak: %w", errors.Join(err, floorErr))
	}
	free, statErr := fetch.DefaultDiskAvail(outputRoot)
	if statErr == nil && free-floor >= peak {
		return fmt.Errorf("%w: waiting for other disk reservations to finish (%d bytes free, floor %d, this job needs %d): %w", jobs.ErrCapacityBusy, free, floor, peak, err)
	}
	return fmt.Errorf("ai: reserve complete disk job peak: the disk is too full for this job above the %.1f GiB host floor: %w", float64(floor)/float64(1<<30), err)
}

// Each role materializes a file, even when two roles share a blob.
func (pl Payload) inputKeys() []string {
	keys := make([]string, 0, 3+len(pl.Adapters))
	for _, role := range pl.inputRoles(&inputFiles{}) {
		keys = append(keys, role.key)
	}
	for _, adapter := range pl.Adapters {
		keys = append(keys, adapter.ConditioningImageKey)
	}
	return slices.DeleteFunc(keys, func(key string) bool { return key == "" })
}

func outputPixels(pl Payload) (int64, error) {
	if pl.InputKey != "" && pl.Params["width"] == "" && pl.Params["height"] == "" {
		return maxDiskImagePixels, nil
	}
	total := int64(1)
	for _, dim := range []string{"width", "height"} {
		n := int64(1024)
		if raw := pl.Params[dim]; raw != "" {
			var err error
			n, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || n <= 0 {
				return 0, fmt.Errorf("ai: invalid output %s for disk estimate", dim)
			}
		}
		if n > maxDiskImagePixels/total {
			return 0, errors.New("ai: output dimensions exceed the bounded disk-admission estimate")
		}
		total *= n
	}
	return total, nil
}

func estimateDiskPeakForInputs(pl Payload, inputPixels []int64) (outputBytes, tempBytes int64, err error) {
	pixels, err := outputPixels(pl)
	if err != nil {
		return 0, 0, err
	}
	// A decoded RGBA image plus 25% for encoding and publication. Check
	// the owner ceiling before multiplying by the untrusted variation count.
	variations := int64(max(1, pl.Variations))
	if variations > imageToolsDiskPlanningCeiling/(pixels*5) {
		return 0, 0, errors.New("ai: requested variations exceed the bounded disk-admission estimate")
	}
	outputBytes = pixels * 5 * variations
	keys := pl.inputKeys()
	if len(inputPixels) != 0 && len(inputPixels) != len(keys) {
		return 0, 0, errors.New("ai: input pixel inventory does not match the payload")
	}
	// Keep room for the output under construction and an intermediate.
	tempBytes = (128 << 20) + 2*outputBytes
	for i := range keys {
		p := maxDiskImagePixels
		if len(inputPixels) > 0 {
			p = inputPixels[i]
		}
		if p <= 0 || p > maxDiskImagePixels {
			return 0, 0, errors.New("ai: input pixel count exceeds the bounded disk estimate")
		}
		tempBytes += (64 << 20) + p*4
	}
	if outputBytes > imageToolsDiskPlanningCeiling-tempBytes {
		return 0, 0, fmt.Errorf("ai: generated-output job peak exceeds the %d-byte owner planning ceiling", imageToolsDiskPlanningCeiling)
	}
	return outputBytes, tempBytes, nil
}

func (e *Engine) diskInputPixelCounts(ctx context.Context, pl Payload) ([]int64, error) {
	keys := pl.inputKeys()
	pixels := make([]int64, 0, len(keys))
	for _, key := range keys {
		reader, _, err := e.deps.Store.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("ai: inspect input %q for disk admission: %w", key, err)
		}
		config, _, decodeErr := image.DecodeConfig(reader)
		closeErr := reader.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("ai: close input %q after disk admission inspection: %w", key, closeErr)
		}
		if decodeErr != nil {
			// Formats without a standard-library header decoder retain the
			// existing worst-case estimate; never treat unknown size as small.
			pixels = append(pixels, maxDiskImagePixels)
			continue
		}
		width, height := int64(config.Width), int64(config.Height)
		if width <= 0 || height <= 0 || width > maxDiskImagePixels/height {
			return nil, fmt.Errorf("ai: input %q dimensions exceed the bounded disk estimate", key)
		}
		pixels = append(pixels, width*height)
	}
	return pixels, nil
}
