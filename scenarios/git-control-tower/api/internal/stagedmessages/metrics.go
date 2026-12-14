package stagedmessages

import (
	"container/heap"
	"context"
	"math"
	"sort"
	"time"

	"git-control-tower/internal/reviewjobs"
)

// OperationalMetrics is a snapshot derived only from durable staged-message
// rows. Rates are nil when there is no denominator; unknown start/token
// receipts are never counted as zero-work refusals.
type OperationalMetrics struct {
	ObservedAt                time.Time        `json:"observed_at"`
	Jobs                      int64            `json:"jobs"`
	TerminalJobs              int64            `json:"terminal_jobs"`
	AwaitingProviderJobs      int64            `json:"awaiting_provider_jobs"`
	FailedJobs                int64            `json:"failed_jobs"`
	FailureRate               *float64         `json:"failure_rate,omitempty"`
	FailuresByCode            map[string]int64 `json:"failures_by_code"`
	TerminalDurationCount     int64            `json:"terminal_duration_count"`
	TerminalDurationMillis    int64            `json:"terminal_duration_millis_total"`
	TerminalDurationSamples   int64            `json:"terminal_duration_sample_count"`
	TerminalDurationUnknown   int64            `json:"terminal_duration_unknown_count"`
	TerminalDurationCapped    bool             `json:"terminal_duration_samples_capped"`
	TerminalDurationP50MS     *int64           `json:"terminal_duration_p50_millis,omitempty"`
	TerminalDurationP95MS     *int64           `json:"terminal_duration_p95_millis,omitempty"`
	TerminalDurationP99MS     *int64           `json:"terminal_duration_p99_millis,omitempty"`
	ZeroWorkRefusals          int64            `json:"proven_zero_work_refusals"`
	DuplicateRetries          int64            `json:"duplicate_retries"`
	JobsWithDuplicateRetries  int64            `json:"jobs_with_duplicate_retries"`
	RetryAttempts             int64            `json:"retry_attempts"`
	RetryEligibleJobs         int64            `json:"retry_eligible_jobs"`
	RetriedEligibleJobs       int64            `json:"retried_eligible_jobs"`
	RetryRate                 *float64         `json:"retry_rate,omitempty"`
	RetryLineageKnownJobs     int64            `json:"retry_lineage_known_jobs"`
	RetryLineageUnknownJobs   int64            `json:"retry_lineage_unknown_jobs"`
	TokensUsedTotal           int64            `json:"tokens_used_total"`
	TokenUsageKnownJobs       int64            `json:"token_usage_known_jobs"`
	TokenUsageUnknownJobs     int64            `json:"token_usage_unknown_jobs"`
	ChargeMicroUSDTotal       int64            `json:"charge_micro_usd_total"`
	ChargeKnownJobs           int64            `json:"charge_known_jobs"`
	ChargeUnknownJobs         int64            `json:"charge_unknown_jobs"`
	ExecutionStartKnownJobs   int64            `json:"execution_start_known_jobs"`
	ExecutionStartUnknownJobs int64            `json:"execution_start_unknown_jobs"`
	AmbiguousOutcomeJobs      int64            `json:"ambiguous_outcome_jobs"`
	// AmbiguousOutcomeRate is the rate of explicit ambiguous codes over all
	// observed jobs. Unclassified historical failures remain visible separately.
	AmbiguousOutcomeRate         *float64 `json:"ambiguous_outcome_rate,omitempty"`
	StuckDispatch                int64    `json:"stuck_dispatch"`
	StuckReconciliation          int64    `json:"stuck_reconciliation"`
	StuckThresholdSeconds        int64    `json:"stuck_threshold_seconds"`
	ActiveQueueAgeCount          int64    `json:"active_queue_age_count"`
	ActiveQueueAgeUnknown        int64    `json:"active_queue_age_unknown_count"`
	ActiveQueueAgeP50MS          *int64   `json:"active_queue_age_p50_millis,omitempty"`
	ActiveQueueAgeP95MS          *int64   `json:"active_queue_age_p95_millis,omitempty"`
	ActiveQueueAgeP99MS          *int64   `json:"active_queue_age_p99_millis,omitempty"`
	QueueToStageCount            int64    `json:"queue_to_stage_count"`
	QueueToStageUnknown          int64    `json:"queue_to_stage_unknown_count"`
	QueueToStageCapped           bool     `json:"queue_to_stage_samples_capped"`
	QueueToStageP50MS            *int64   `json:"queue_to_stage_p50_millis,omitempty"`
	QueueToStageP95MS            *int64   `json:"queue_to_stage_p95_millis,omitempty"`
	QueueToStageP99MS            *int64   `json:"queue_to_stage_p99_millis,omitempty"`
	QueueToAttachedJobCount      int64    `json:"queue_to_attached_job_count"`
	QueueToAttachedJobUnknown    int64    `json:"queue_to_attached_job_unknown_count"`
	QueueToAttachedJobCapped     bool     `json:"queue_to_attached_job_samples_capped"`
	QueueToAttachedJobP50MS      *int64   `json:"queue_to_attached_job_p50_millis,omitempty"`
	QueueToAttachedJobP95MS      *int64   `json:"queue_to_attached_job_p95_millis,omitempty"`
	QueueToAttachedJobP99MS      *int64   `json:"queue_to_attached_job_p99_millis,omitempty"`
	ProviderStartCallSampleCount int64    `json:"provider_start_call_sample_count"`
	ProviderStartCallUnknown     int64    `json:"provider_start_call_unknown_count"`
	ProviderStartCallPending     int64    `json:"provider_start_call_pending_count"`
	ProviderStartCallCapped      bool     `json:"provider_start_call_samples_capped"`
	ProviderStartCallP50MS       *int64   `json:"provider_start_call_p50_millis,omitempty"`
	ProviderStartCallP95MS       *int64   `json:"provider_start_call_p95_millis,omitempty"`
	ProviderStartCallP99MS       *int64   `json:"provider_start_call_p99_millis,omitempty"`
}

const (
	queueTimingSampleLimit       = 1000
	terminalDurationSampleLimit  = 1000
	providerStartCallSampleLimit = 1000
	minimumP95SampleCount        = 20
	minimumP99SampleCount        = 100
)

type terminalDurationSample struct {
	completedAt time.Time
	jobID       string
	duration    time.Duration
}

type recentTerminalDurationSamples []terminalDurationSample

func (samples recentTerminalDurationSamples) Len() int { return len(samples) }
func (samples recentTerminalDurationSamples) Less(i, j int) bool {
	if samples[i].completedAt.Equal(samples[j].completedAt) {
		return samples[i].jobID < samples[j].jobID
	}
	return samples[i].completedAt.Before(samples[j].completedAt)
}
func (samples recentTerminalDurationSamples) Swap(i, j int) {
	samples[i], samples[j] = samples[j], samples[i]
}
func (samples *recentTerminalDurationSamples) Push(value any) {
	*samples = append(*samples, value.(terminalDurationSample))
}
func (samples *recentTerminalDurationSamples) Pop() any {
	old := *samples
	last := len(old) - 1
	value := old[last]
	old[last] = terminalDurationSample{}
	*samples = old[:last]
	return value
}

func rememberRecentTerminalDurationSample(samples *recentTerminalDurationSamples, sample terminalDurationSample, limit int) bool {
	heap.Push(samples, sample)
	if samples.Len() <= limit {
		return false
	}
	heap.Pop(samples)
	return true
}

// Metrics returns a read-only aggregate. Dispatching jobs (and legacy running
// jobs) without an execution handle await owner admission; jobs with a handle
// await reconciliation with their owner execution.
func (s *Service) Metrics(ctx context.Context, now time.Time, stuckAfter time.Duration) (OperationalMetrics, error) {
	jobs, err := s.store.ListMetrics(ctx, operation)
	if err != nil {
		return OperationalMetrics{}, err
	}
	if now.IsZero() {
		now = s.now()
	}
	if stuckAfter <= 0 {
		stuckAfter = 5 * time.Minute
	}
	out := OperationalMetrics{ObservedAt: now.UTC(), FailuresByCode: map[string]int64{}, StuckThresholdSeconds: int64(stuckAfter.Seconds())}
	var durationTotal time.Duration
	terminalDurationSamples := make(recentTerminalDurationSamples, 0, terminalDurationSampleLimit)
	providerStartCallSamples := make(recentTerminalDurationSamples, 0, providerStartCallSampleLimit)
	retriedJobIDs := make(map[string]struct{})
	for _, job := range jobs {
		if job.Operation != operation {
			continue
		}
		if job.DispatchAttemptedKnown && job.DispatchAttempted {
			switch {
			case job.ProviderStartCallStartedAt == nil:
				out.ProviderStartCallUnknown++
			case job.ProviderStartCallReturnedAt == nil:
				out.ProviderStartCallPending++
			default:
				duration := job.ProviderStartCallReturnedAt.Sub(*job.ProviderStartCallStartedAt)
				if duration < 0 {
					out.ProviderStartCallUnknown++
				} else if rememberRecentTerminalDurationSample(&providerStartCallSamples, terminalDurationSample{
					completedAt: *job.ProviderStartCallReturnedAt, jobID: job.ID, duration: duration,
				}, providerStartCallSampleLimit) {
					out.ProviderStartCallCapped = true
				}
			}
		}
		state := projectedLifecycleState(job)
		errorCode, retryable := projectedErrorCode(job)
		executionStarted, executionStartedKnown := job.ExecutionStarted, job.ExecutionStartedKnown
		tokensUsed, tokensKnown := job.TokensUsed, job.TokensKnown
		chargeMicroUSD, chargeKnown := job.ChargeMicroUSD, job.ChargeKnown
		if isAuthenticationStartRefusal(job) {
			executionStarted, executionStartedKnown = false, true
			tokensUsed, tokensKnown = 0, true
			chargeMicroUSD, chargeKnown = 0, true
		}
		out.Jobs++
		if job.RetryLineageKnown {
			out.RetryLineageKnownJobs++
		} else {
			out.RetryLineageUnknownJobs++
		}
		if job.RetryOfJobID != "" {
			out.RetryAttempts++
			retriedJobIDs[job.RetryOfJobID] = struct{}{}
		}
		if state.Terminal() {
			out.TerminalJobs++
			duration := job.UpdatedAt.Sub(job.CreatedAt)
			if duration < 0 {
				out.TerminalDurationUnknown++
			} else {
				durationTotal += duration
				out.TerminalDurationCount++
				if rememberRecentTerminalDurationSample(&terminalDurationSamples, terminalDurationSample{completedAt: job.UpdatedAt, jobID: job.ID, duration: duration}, terminalDurationSampleLimit) {
					out.TerminalDurationCapped = true
				}
			}
		}
		if state == reviewjobs.AwaitingProvider {
			out.AwaitingProviderJobs++
		}
		if retryable && (state == reviewjobs.Failed || state == reviewjobs.Cancelled || state == reviewjobs.Interrupted || state == reviewjobs.AwaitingProvider) {
			out.RetryEligibleJobs++
		}
		if tokensKnown {
			out.TokenUsageKnownJobs++
			out.TokensUsedTotal += tokensUsed
		} else {
			out.TokenUsageUnknownJobs++
		}
		if chargeKnown {
			out.ChargeKnownJobs++
			out.ChargeMicroUSDTotal += chargeMicroUSD
		} else {
			out.ChargeUnknownJobs++
		}
		if executionStartedKnown {
			out.ExecutionStartKnownJobs++
		} else {
			out.ExecutionStartUnknownJobs++
		}
		switch errorCode {
		case "dispatch_unconfirmed", "execution_status_unavailable", "unknown_owner_status":
			out.AmbiguousOutcomeJobs++
		}
		if state == reviewjobs.Failed || state == reviewjobs.AwaitingProvider {
			if state == reviewjobs.Failed {
				out.FailedJobs++
			}
			if errorCode == "" {
				errorCode = "unclassified"
			}
			out.FailuresByCode[errorCode]++
		}
		if (state.Terminal() || state == reviewjobs.AwaitingProvider) && executionStartedKnown && !executionStarted && tokensKnown && tokensUsed == 0 && chargeKnown && chargeMicroUSD == 0 {
			out.ZeroWorkRefusals++
		}
		if !state.Terminal() && state != reviewjobs.AwaitingProvider && now.Sub(job.UpdatedAt) >= stuckAfter {
			if (state == reviewjobs.Queued || state == reviewjobs.Dispatching || state == reviewjobs.Running) && job.ExecutionID == "" {
				out.StuckDispatch++
			} else if job.ExecutionID != "" {
				out.StuckReconciliation++
			}
		}
		out.DuplicateRetries += job.DuplicateRetries
		if job.DuplicateRetries > 0 {
			out.JobsWithDuplicateRetries++
		}
	}
	// Jobs can appear before their parent in List order, so match retry lineage
	// after collecting all child references.
	out.RetriedEligibleJobs = 0
	for _, job := range jobs {
		_, retryable := projectedErrorCode(job)
		if job.Operation != operation || !retryable {
			continue
		}
		state := projectedLifecycleState(job)
		if state != reviewjobs.Failed && state != reviewjobs.Cancelled && state != reviewjobs.Interrupted && state != reviewjobs.AwaitingProvider {
			continue
		}
		if _, retried := retriedJobIDs[job.ID]; retried {
			out.RetriedEligibleJobs++
		}
	}
	if out.RetryEligibleJobs > 0 {
		rate := float64(out.RetriedEligibleJobs) / float64(out.RetryEligibleJobs)
		out.RetryRate = &rate
	}
	if out.Jobs > 0 {
		rate := float64(out.AmbiguousOutcomeJobs) / float64(out.Jobs)
		out.AmbiguousOutcomeRate = &rate
	}
	if out.TerminalJobs > 0 {
		rate := float64(out.FailedJobs) / float64(out.TerminalJobs)
		out.FailureRate = &rate
	}
	if out.TerminalDurationCount > 0 {
		out.TerminalDurationMillis = durationTotal.Milliseconds()
	}
	durations := make([]time.Duration, len(terminalDurationSamples))
	for i, sample := range terminalDurationSamples {
		durations[i] = sample.duration
	}
	out.TerminalDurationSamples = int64(len(durations))
	out.TerminalDurationP50MS, out.TerminalDurationP95MS, out.TerminalDurationP99MS = durationPercentiles(durations)
	providerStartDurations := make([]time.Duration, len(providerStartCallSamples))
	for i, sample := range providerStartCallSamples {
		providerStartDurations[i] = sample.duration
	}
	out.ProviderStartCallSampleCount = int64(len(providerStartDurations))
	out.ProviderStartCallP50MS, out.ProviderStartCallP95MS, out.ProviderStartCallP99MS = durationPercentiles(providerStartDurations)
	timings, err := s.store.WorktreeQueueTimingSamples(ctx, now, queueTimingSampleLimit)
	if err != nil {
		return OperationalMetrics{}, err
	}
	out.ActiveQueueAgeCount = int64(len(timings.ActiveQueueAges))
	out.ActiveQueueAgeUnknown = timings.ActiveQueueAgeUnknownCount
	out.ActiveQueueAgeP50MS, out.ActiveQueueAgeP95MS, out.ActiveQueueAgeP99MS = durationPercentiles(timings.ActiveQueueAges)
	out.QueueToStageCount = int64(len(timings.QueueToStage))
	out.QueueToStageUnknown = timings.QueueToStageUnknownCount
	out.QueueToStageCapped = timings.QueueToStageSamplesCapped
	out.QueueToStageP50MS, out.QueueToStageP95MS, out.QueueToStageP99MS = durationPercentiles(timings.QueueToStage)
	out.QueueToAttachedJobCount = int64(len(timings.QueueToAttachedJob))
	out.QueueToAttachedJobUnknown = timings.QueueToAttachedJobUnknownCount
	out.QueueToAttachedJobCapped = timings.QueueToAttachedJobSamplesCapped
	out.QueueToAttachedJobP50MS, out.QueueToAttachedJobP95MS, out.QueueToAttachedJobP99MS = durationPercentiles(timings.QueueToAttachedJob)
	return out, nil
}

// durationPercentiles uses nearest-rank quantiles. p95 is withheld below 20
// samples and p99 below 100; low counts therefore cannot imply precision.
func durationPercentiles(samples []time.Duration) (p50, p95, p99 *int64) {
	if len(samples) == 0 {
		return nil, nil, nil
	}
	ordered := append([]time.Duration(nil), samples...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	value := func(percentile float64) *int64 {
		index := int(math.Ceil(percentile*float64(len(ordered)))) - 1
		if index < 0 {
			index = 0
		}
		millis := ordered[index].Milliseconds()
		return &millis
	}
	p50 = value(0.50)
	if len(ordered) >= minimumP95SampleCount {
		p95 = value(0.95)
	}
	if len(ordered) >= minimumP99SampleCount {
		p99 = value(0.99)
	}
	return p50, p95, p99
}
