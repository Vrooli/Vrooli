package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"image-tools/internal/jobs"
)

type warmRunner interface {
	Run(ctx context.Context, program string, args []string) error
	Close() error
}

type warmSidecarRunner struct {
	mu            sync.Mutex
	gate          chan struct{}
	cmd           *exec.Cmd
	exited        chan struct{}
	stdin         io.WriteCloser
	encoder       *json.Encoder
	decoder       *json.Decoder
	idleTimeout   time.Duration
	idleTimer     *time.Timer
	activity      uint64
	resident      *leaseGroup
	residentModel string
	residentMeta  map[string]string
	residencyID   string
	// residentGPUUUID/residentGPUBytes describe the GPU claim the resident model
	// holds (zero for CPU residency); lastUsed orders idle residents for yielding.
	residentGPUUUID  string
	residentGPUBytes int64
	lastUsed         time.Time
}

func newWarmSidecarRunner() *warmSidecarRunner {
	return &warmSidecarRunner{gate: make(chan struct{}, 1), idleTimeout: 30 * time.Second}
}

type warmRequest struct {
	Argv []string `json:"argv"`
}

type warmResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Trace string `json:"trace,omitempty"`
	// Kind is the worker's own account of a failure it can classify (the request
	// was invalid); an absent kind is a fault of the run.
	Kind string            `json:"kind,omitempty"`
	Meta map[string]string `json:"meta,omitempty"`
}

func (r *warmSidecarRunner) Run(ctx context.Context, program string, args []string) error {
	reserved, _ := ctx.Value(warmReservationKey{}).(*warmSidecarRunner)
	if reserved != r {
		select {
		case r.gate <- struct{}{}:
			defer func() { <-r.gate }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if reserved == r && r.resident == nil {
		return errors.New("warm worker residency is no longer admitted")
	}
	r.activateLocked()
	if err := r.ensureStarted(ctx, program); err != nil {
		return err
	}
	if err := r.exchangeLocked(ctx, args); err != nil {
		return err
	}
	if reserved == r {
		r.recordResidencyPeakRSSLocked(ctx)
		return nil
	}
	if admitted, _ := ctx.Value(operationMemoryContextKey{}).(bool); admitted {
		return r.stopLocked()
	}
	r.idleLocked()
	return nil
}

func (r *warmSidecarRunner) activateLocked() {
	r.activity++
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
}

func (r *warmSidecarRunner) idleLocked() {
	activity := r.activity
	r.idleTimer = time.AfterFunc(r.idleTimeout, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.activity == activity {
			_ = r.stopLocked()
		}
	})
}

// The exchange goroutine owns the captured streams. Stop the process
// before waiting for a cancelled read, then join it before returning.
func (r *warmSidecarRunner) exchangeLocked(ctx context.Context, args []string) error {
	encoder, decoder := r.encoder, r.decoder
	done := make(chan error, 1)
	var resp warmResponse
	go func(done chan<- error) {
		if err := encoder.Encode(warmRequest{Argv: args}); err != nil {
			done <- err
			return
		}
		done <- decoder.Decode(&resp)
	}(done)
	var err error
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case err = <-done:
		done = nil
		if err == nil {
			err = resp.apply(ctx)
		}
		if err == nil {
			return nil
		}
	}
	stopErr := r.stopLocked()
	if done != nil {
		<-done
	}
	if stopErr != nil {
		return errors.Join(err, fmt.Errorf("%w: warm worker cleanup: %w", jobs.ErrReleaseLeaksWork, stopErr))
	}
	return err
}

func (resp warmResponse) apply(ctx context.Context) error {
	if !resp.OK {
		err := errors.New(strings.TrimSuffix(resp.Error+"\n"+resp.Trace, "\n"))
		if resp.Kind != "" {
			return jobs.Kinded(jobs.ParseFailureKind(resp.Kind), err)
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if meta, _ := ctx.Value(workerResidencyMetadataKey{}).(map[string]string); meta != nil {
		for key, value := range resp.Meta {
			meta["inference_"+key] = value
		}
	}
	return nil
}

func (r *warmSidecarRunner) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopLocked()
}

func (r *warmSidecarRunner) hasResidency(id string) bool {
	if id == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resident != nil && r.resident.ctx.Err() == nil && r.residencyID == id
}

func (r *warmSidecarRunner) ensureStarted(ctx context.Context, program string) error {
	if r.cmd != nil && r.cmd.Process != nil {
		return nil
	}
	cmd := inferenceCommand(context.WithoutCancel(ctx), program, "-m", "image_tools_sidecar.worker")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("warm sidecar stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("warm sidecar stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("warm sidecar stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("warm sidecar start: %w", err)
	}
	r.cmd = cmd
	r.exited = make(chan struct{})
	r.stdin = stdin
	r.encoder = json.NewEncoder(stdin)
	r.decoder = json.NewDecoder(stdout)
	go func() { _, _ = io.Copy(io.Discard, stderr) }()
	exited := r.exited
	go func() { _ = cmd.Wait(); close(exited) }()
	return nil
}

func (r *warmSidecarRunner) stopLocked() error {
	r.activity++
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	var err error
	if r.stdin != nil {
		err = r.stdin.Close()
	}
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
		// Reap before returning: the caller may release capacity immediately.
		<-r.exited
	}
	r.cmd = nil
	r.stdin = nil
	r.encoder = nil
	r.decoder = nil
	r.exited = nil
	if r.resident != nil {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		releaseErr := r.resident.release(cleanup)
		cancel()
		if releaseErr != nil {
			return fmt.Errorf("release warm model residency: %w", releaseErr)
		}
		r.resident, r.residentModel, r.residencyID, r.residentMeta = nil, "", "", nil
		r.residentGPUUUID, r.residentGPUBytes = "", 0
	}
	return err
}

type warmReservationKey struct{}

// reserve obtains exclusive use of this warm worker without blocking a
// scheduler slot. Its resident lease belongs to the worker, while the returned
// job lease only owns the current request. Model switches reap before release.
func (r *warmSidecarRunner) reserve(ctx context.Context, model, jobID string, acquire func(context.Context) (*leaseGroup, error), meta map[string]string) (jobs.Admission, error) {
	select {
	case r.gate <- struct{}{}:
	default:
		return jobs.Admission{}, fmt.Errorf("%w: warm worker is active", jobs.ErrCapacityBusy)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	reused, err := r.prepareLocked(ctx, model, jobID, acquire, meta)
	if err != nil {
		<-r.gate
		return jobs.Admission{}, err
	}
	activity := reportActivity(ctx, r.resident, true)
	if meta != nil {
		maps.Copy(meta, r.residentMeta)
		meta[residentActivityMetadataKey] = activity
		meta[workerResidencyIDMetadataKey] = r.residencyID
		meta[workerResidencyModelMetadataKey] = model
	}
	residentCtx := r.resident.ctx
	jobCtx, cancel := context.WithCancelCause(ctx)
	jobCtx = context.WithValue(jobCtx, workerResidencyMetadataKey{}, meta)
	stop := context.AfterFunc(residentCtx, func() { cancel(context.Cause(residentCtx)) })
	var once sync.Once
	var releaseErr error
	release := func(cleanup context.Context) error {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if jobCtx.Err() != nil || r.cmd == nil {
				releaseErr = r.stopLocked()
			} else {
				r.lastUsed = time.Now()
				if r.resident != nil {
					_ = reportActivity(cleanup, r.resident, false)
				}
				r.idleLocked()
			}
			stop()
			cancel(context.Canceled)
			<-r.gate
		})
		return releaseErr
	}
	return jobs.Admission{
		Context: context.WithValue(jobCtx, warmReservationKey{}, r), Release: release,
		Meta: map[string]string{"warm_reused": fmt.Sprint(reused), "residency_model": model, "residency_idle_seconds": fmt.Sprint(r.idleTimeout.Seconds()), workerResidencyIDMetadataKey: r.residencyID, workerResidencyModelMetadataKey: model},
	}, nil
}

func (r *warmSidecarRunner) prepareLocked(ctx context.Context, model, jobID string, acquire func(context.Context) (*leaseGroup, error), meta map[string]string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.activateLocked()
	if r.resident != nil && r.residentModel == model && r.resident.ctx.Err() == nil {
		return r.cmd != nil, nil
	}
	if r.resident != nil || r.cmd != nil {
		if err := r.stopLocked(); err != nil {
			return false, err
		}
	}
	resident, err := claimWarm(ctx, acquire)
	if err != nil {
		return false, err
	}
	r.resident, r.residentModel = resident, model
	r.residencyID = "image-tools-worker-residency:" + jobID
	r.recordGrant(meta)
	return false, nil
}

// Carry only the device grant into the next job. Worker metrics and
// per-request metadata must remain scoped to the original job.
func (r *warmSidecarRunner) recordGrant(meta map[string]string) {
	r.residentMeta = map[string]string{}
	for _, key := range []string{"gpu_capacity_claim_id", "gpu_uuid", "gpu_capacity_policy", gpuCapacityClaimBytesMetadataKey} {
		if value := meta[key]; value != "" {
			r.residentMeta[key] = value
		}
	}
	if claimed, err := strconv.ParseInt(meta[gpuCapacityClaimBytesMetadataKey], 10, 64); err == nil && claimed > 0 {
		r.residentGPUUUID, r.residentGPUBytes = meta["gpu_uuid"], claimed
	}
}

// The job owns cancellation while acquiring. After a successful claim
// only the resident's own lease loss or idle timeout should terminate it.
func claimWarm(ctx context.Context, acquire func(context.Context) (*leaseGroup, error)) (*leaseGroup, error) {
	lifetime, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { cancel(context.Cause(ctx)) })
	g, err := acquire(lifetime)
	stop()
	if ctx.Err() != nil {
		err = errors.Join(err, context.Cause(ctx))
	}
	if err == nil && g == nil {
		err = errors.New("warm worker has no resident lease")
	}
	if err == nil {
		g.stops = append(g.stops, func() { cancel(context.Canceled) })
		return g, nil
	}
	cancel(err)
	if g != nil {
		cleanup, end := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer end()
		if releaseErr := g.release(cleanup); releaseErr != nil {
			return nil, fmt.Errorf("warm admission rollback: %v; %w", err, releaseErr)
		}
	}
	return nil, err
}

// gpuCapacityClaimBytesMetadataKey carries the VRAM a warm residency claimed, so
// the worker knows what yielding it would free.
const gpuCapacityClaimBytesMetadataKey = "gpu_capacity_claim_bytes"

// idleGPUResident is an idle warm worker that holds a GPU claim.
type idleGPUResident struct {
	runner   *warmSidecarRunner
	key      string // residency key, includes the GPU binding
	model    string // model id the operator knows
	bytes    int64
	lastUsed time.Time
}

// idleGPUResident reports whether this worker is idle (no job holds it) and
// keeps a GPU claim on gpuUUID. A held gate means a job is serving or queued on
// the worker, so it is never reported, and it is never blocked on.
func (r *warmSidecarRunner) idleGPUResident(gpuUUID string) (idleGPUResident, bool) {
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	default:
		return idleGPUResident{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.resident == nil || r.residentGPUBytes <= 0 || r.residentGPUUUID != gpuUUID {
		return idleGPUResident{}, false
	}
	model, _, _ := strings.Cut(r.residentModel, "|gpu:")
	return idleGPUResident{runner: r, key: r.residentModel, model: model, bytes: r.residentGPUBytes, lastUsed: r.lastUsed}, true
}

// yieldIdleGPU unloads the worker and releases its claims when it is still idle
// and still holds the resident the caller saw. It returns the unloaded model.
func (r *warmSidecarRunner) yieldIdleGPU(seen idleGPUResident) (string, bool, error) {
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	default:
		return "", false, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.resident == nil || r.residentModel != seen.key || r.residentGPUUUID == "" {
		return "", false, nil
	}
	if err := r.stopLocked(); err != nil {
		return "", false, err
	}
	return seen.model, true, nil
}
