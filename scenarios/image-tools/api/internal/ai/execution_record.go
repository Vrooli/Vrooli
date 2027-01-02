package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"

	aigateway "image-tools/internal/aigateway"
	"image-tools/internal/backends"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/models"
)

// Keep provider metadata and prompt adjustments separate from the small
// subset of evidence allowed on a failed routed job.
type executionRecord struct {
	route, prompt, meta map[string]string
	requested, started  int
	attempts            []aigateway.EvidenceVariation
	keys                []string
	cost                float64
	costKnown           bool
}

func (r *executionRecord) init(config RouteConfig, pl Payload) {
	r.requested = max(1, pl.Variations)
	r.costKnown = true
	r.meta = map[string]string{}
	r.prompt = map[string]string{}
	r.route = map[string]string{}
	maps.Copy(r.route, routeMeta(pl.Route, config))
	if pl.ConsentBasis != "" {
		r.route[MetaConsentBasis] = pl.ConsentBasis
	}
}

func (r *executionRecord) record(bsel backends.Selection, meta map[string]string, key string, err error) {
	i := r.started
	r.started++
	if attempt, ok := aigateway.EvidenceVariationFromMeta(i, meta); ok {
		r.attempts = append(r.attempts, attempt)
	} else if err != nil && (len(r.attempts) > 0 || bsel.Tier == backends.TierBYOK && bsel.Provider.Name() == models.BackendOpenRouter) {
		r.attempts = append(r.attempts, aigateway.EvidenceVariation{Index: i, Outcome: "failed", CostState: "unknown"})
	}
	if err != nil {
		return
	}
	if i == 0 {
		maps.Copy(r.meta, meta)
		delete(r.meta, aigateway.MetaExecutionAttempt)
	} else {
		// Sequential variations share one claim. The high-water mark for the
		// job must include every successful worker, even if the first was cheap.
		for _, key := range []string{"inference_cuda_peak_allocated_bytes", "inference_cuda_peak_reserved_bytes", "process_peak_rss_bytes"} {
			peak, _ := strconv.ParseInt(r.meta[key], 10, 64)
			if next, err := strconv.ParseInt(meta[key], 10, 64); err == nil && next > peak {
				r.meta[key] = meta[key]
			}
		}
	}
	cost, ok := aigateway.ParseCostUSD(meta)
	r.cost += cost
	r.costKnown = r.costKnown && ok
	r.keys = append(r.keys, key)
}

func (r *executionRecord) completed(pl Payload) map[string]string {
	meta := r.meta
	maps.Copy(meta, r.route)
	maps.Copy(meta, r.prompt)
	if r.costKnown && !math.IsInf(r.cost, 0) && !math.IsNaN(r.cost) {
		meta[aigateway.MetaCostUSD] = strconv.FormatFloat(r.cost, 'f', -1, 64)
		meta[aigateway.MetaCostProvenance] = aigateway.ProviderReportedCostProvenance
		if pl.Route != nil && pl.Tier == backends.TierBYOK.String() && r.cost > pl.Route.MaxCostUSD+1e-9 {
			meta["route_cost_over_cap"] = "true"
		}
	} else {
		delete(meta, aigateway.MetaCostUSD)
		delete(meta, aigateway.MetaCostProvenance)
	}
	return meta
}

func (r *executionRecord) failure(result internaljobs.Result) internaljobs.Result {
	if len(r.route) == 0 && len(r.attempts) == 0 {
		return result
	}
	meta := r.route
	for k, v := range result.Meta {
		if strings.HasPrefix(k, "safety_") || k == MetaNSFWScore {
			meta[k] = v
		}
	}
	if len(r.attempts) > 0 {
		for i := r.started; i < r.requested; i++ {
			r.attempts = append(r.attempts, aigateway.EvidenceVariation{Index: i, Outcome: "not_started", CostState: "unknown"})
		}
		evidence := aigateway.Evidence{SchemaVersion: 1, Complete: false, RequestedVariations: r.requested, Variations: r.attempts}
		if data, err := json.Marshal(evidence); err == nil {
			meta[internaljobs.MetaGatewayExecutionEvidence] = string(data)
		}
	}
	return internaljobs.Result{Meta: meta}
}

const (
	workerResidencyIDMetadataKey      = "worker_residency_id"
	workerResidencyModelMetadataKey   = "worker_residency_model"
	workerResidencyPIDMetadataKey     = "worker_residency_pid"
	workerResidencyPeakRSSBytesKey    = "worker_residency_peak_rss_bytes"
	workerResidencyPeakRSSSourceKey   = "worker_residency_peak_rss_source"
	workerResidencyPeakRSSStatusKey   = "worker_residency_peak_rss_status"
	workerResidencyPeakRSSReasonKey   = "worker_residency_peak_rss_reason"
	workerResidencyPeakRSSLinuxSource = "linux_proc_status_vm_hwm_residency"
)

type workerResidencyMetadataKey struct{}

// recordResidencyPeakRSSLocked snapshots the warm process high-water mark
// after a successful request. Run holds r.mu while calling it. It deliberately
// reports the entire worker/model residency lifetime, not an isolated per-job
// peak.
func (r *warmSidecarRunner) recordResidencyPeakRSSLocked(ctx context.Context) {
	meta, _ := ctx.Value(workerResidencyMetadataKey{}).(map[string]string)
	if meta == nil {
		return
	}

	id := meta[workerResidencyIDMetadataKey]
	model := meta[workerResidencyModelMetadataKey]
	pid := 0
	if r.cmd != nil && r.cmd.Process != nil {
		pid = r.cmd.Process.Pid
	}
	meta[workerResidencyPIDMetadataKey] = strconv.Itoa(pid)
	setUnavailable := func(reason string) {
		delete(meta, workerResidencyPeakRSSBytesKey)
		delete(meta, workerResidencyPeakRSSSourceKey)
		meta[workerResidencyPeakRSSStatusKey] = "unavailable"
		meta[workerResidencyPeakRSSReasonKey] = reason
	}
	if id == "" || id != r.residencyID || model == "" || model != r.residentModel {
		setUnavailable("worker model residency identity changed before RSS capture")
		return
	}
	bytes, err := workerResidencyPeakRSSBytes(pid)
	if err != nil {
		setUnavailable(err.Error())
		return
	}
	meta[workerResidencyPeakRSSBytesKey] = strconv.FormatInt(bytes, 10)
	meta[workerResidencyPeakRSSSourceKey] = workerResidencyPeakRSSLinuxSource
	meta[workerResidencyPeakRSSStatusKey] = "measured"
	delete(meta, workerResidencyPeakRSSReasonKey)
}

func workerInferenceMetadata(ctx context.Context) map[string]string {
	residency, _ := ctx.Value(workerResidencyMetadataKey{}).(map[string]string)
	if len(residency) == 0 {
		return nil
	}
	metrics := make(map[string]string)
	for key, value := range residency {
		if strings.HasPrefix(key, "inference_") {
			metrics[key] = value
		}
	}
	return metrics
}

// workerResidencyPeakRSSBytes reads Linux VmHWM for the exact warm worker PID.
// VmHWM is a process-lifetime high-water mark; it cannot attribute memory to
// one inference and must only be interpreted with a worker residency identity.
func workerResidencyPeakRSSBytes(pid int) (int64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("warm worker PID is unavailable")
	}
	if runtime.GOOS != "linux" {
		return 0, fmt.Errorf("worker residency high-water RSS is unsupported on %s", runtime.GOOS)
	}
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, fmt.Errorf("read Linux worker status for PID %d: %w", pid, err)
	}
	for _, line := range strings.Split(string(status), "\n") {
		if !strings.HasPrefix(line, "VmHWM:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "VmHWM:"))
		if len(fields) != 2 || fields[1] != "kB" {
			return 0, fmt.Errorf("parse Linux worker VmHWM for PID %d: malformed value", pid)
		}
		kib, parseErr := strconv.ParseInt(fields[0], 10, 64)
		if parseErr != nil || kib <= 0 || kib > int64(^uint64(0)>>1)/1024 {
			return 0, fmt.Errorf("parse Linux worker VmHWM for PID %d: invalid high-water value", pid)
		}
		return kib * 1024, nil
	}
	return 0, fmt.Errorf("Linux worker status for PID %d has no VmHWM field", pid)
}
