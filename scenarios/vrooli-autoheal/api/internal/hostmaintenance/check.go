package hostmaintenance

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostsession"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

// CheckID is the registry id of the observation check. It is a system check
// because the sensor is the kernel, not a scenario or a resource.
const CheckID = "system-host-maintenance"

// Check reads the kernel memory snapshot, classifies it, and lets the service
// raise the operator decision. It implements no recovery action: a reboot is
// never a scripted remediation.
type Check struct {
	service  *Service
	read     func(context.Context) (hostinventory.Snapshot, error)
	bootID   func() string
	now      func() time.Time
	interval int
}

// CheckOption configures a Check.
type CheckOption func(*Check)

// WithService attaches the decision-raising service. A nil service leaves the
// check as a read-only observation, which is what bootstrap gets before handlers
// exist.
func WithService(service *Service) CheckOption {
	return func(c *Check) { c.service = service }
}

// WithSnapshotReader replaces the memory snapshot source; tests pin it.
func WithSnapshotReader(read func(context.Context) (hostinventory.Snapshot, error)) CheckOption {
	return func(c *Check) {
		if read != nil {
			c.read = read
		}
	}
}

// WithCheckClock replaces the wall clock for the observation timestamp.
func WithCheckClock(now func() time.Time) CheckOption {
	return func(c *Check) {
		if now != nil {
			c.now = now
		}
	}
}

// WithCheckBootID replaces the boot-id reader; tests use it to simulate a reboot.
func WithCheckBootID(bootID func() string) CheckOption {
	return func(c *Check) {
		if bootID != nil {
			c.bootID = bootID
		}
	}
}

// WithInterval overrides the observation cadence in seconds.
func WithInterval(seconds int) CheckOption {
	return func(c *Check) {
		if seconds > 0 {
			c.interval = seconds
		}
	}
}

// NewCheck builds the observation check. The default reader is the shared
// host-inventory snapshot, which uses the same cached facts the rest of the
// control plane reads.
func NewCheck(opts ...CheckOption) *Check {
	c := &Check{
		read:     hostinventory.Collect,
		bootID:   hostsession.CurrentBootID,
		now:      func() time.Time { return time.Now().UTC() },
		interval: 120,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Check) ID() string    { return CheckID }
func (c *Check) Title() string { return "Kernel Memory Reclaimability" }
func (c *Check) Description() string {
	return "Reports unreclaimable kernel slab as a share of used memory and its growth since this boot"
}

func (c *Check) Importance() string {
	return "Unreclaimable kernel memory never returns to user space without its owner releasing it or a reboot, so a rising reading is a slow-motion out-of-memory condition"
}
func (c *Check) Category() checks.Category  { return checks.CategorySystem }
func (c *Check) IntervalSeconds() int       { return c.interval }
func (c *Check) Platforms() []platform.Type { return nil }

// SetService attaches the decision-raising service after construction. Bootstrap
// registers the check before handlers exist, so main wires the service in once
// the store and publisher are available.
func (c *Check) SetService(service *Service) {
	if c != nil {
		c.service = service
	}
}

// CheckRegistry is the narrow registry surface Attach needs.
type CheckRegistry interface {
	GetCheck(id string) (checks.Check, bool)
}

// Attach wires the service into the already-registered check. It reports
// whether it found the registered check, so a wiring mistake surfaces at startup
// instead of showing up later as an execution that silently never happens.
func Attach(registry CheckRegistry, service *Service) bool {
	if registry == nil || service == nil {
		return false
	}
	check, ok := registry.GetCheck(CheckID)
	if !ok {
		return false
	}
	maintenance, ok := check.(*Check)
	if !ok {
		return false
	}
	maintenance.SetService(service)
	return true
}

func (c *Check) Run(ctx context.Context) checks.Result {
	result := checks.Result{CheckID: c.ID(), Details: map[string]interface{}{}}
	observedAt := c.now()
	snapshot, err := c.read(ctx)
	if err != nil {
		result.Status = checks.StatusUndetermined
		result.Message = "Host memory snapshot is unreadable: " + err.Error()
		result.Details["error"] = err.Error()
		return result
	}
	input := InputFromSnapshot(snapshot, c.bootID(), observedAt)

	var verdict Verdict
	var execDetails map[string]interface{}
	if c.service != nil {
		verdict, err = c.service.Observe(ctx, input)
		if err != nil {
			result.Status = checks.StatusUndetermined
			result.Message = "Host maintenance observation failed: " + err.Error()
			result.Details["error"] = err.Error()
			return result
		}
		// Execution runs here, on the observation tick, and only when a live
		// grant already exists. The service re-checks boot, fingerprint,
		// generation, expiry and the condition itself before acting. Its result
		// is merged after the reading, because the reading owns the map.
		outcome, execErr := c.service.ExecuteAuthorised(ctx, verdict)
		execDetails = map[string]interface{}{"executionState": outcome.State}
		if outcome.Reason != "" {
			execDetails["executionReason"] = outcome.Reason
		}
		if outcome.DelayMinutes > 0 {
			execDetails["executionDelayMinutes"] = outcome.DelayMinutes
		}
		if execErr != nil {
			// A failed schedule is reported beside the reading; it must not
			// overwrite a verdict the operator still needs to see.
			execDetails["executionError"] = execErr.Error()
		}
	} else {
		bars, barsErr := ResolveBars()
		if barsErr != nil {
			result.Status = checks.StatusUndetermined
			result.Message = "Host maintenance setpoint is unreadable: " + barsErr.Error()
			result.Details["setpoint_error"] = barsErr.Error()
			return result
		}
		verdict = Evaluate(input, nil, bars)
	}

	result.Details = verdictDetails(verdict)
	for key, value := range execDetails {
		result.Details[key] = value
	}
	result.Message = verdict.Reason
	switch verdict.Level {
	case LevelOK:
		result.Status = checks.StatusOK
	case LevelWarn, LevelMaintenanceRequired:
		// maintenance_required is not an emergency reading; it is a condition
		// that will not clear without an owner or a reboot, so it stays visible
		// as a warning while the operator decision carries the action.
		result.Status = checks.StatusWarning
	case LevelCritical:
		result.Status = checks.StatusCritical
	default:
		result.Status = checks.StatusNotApplicable
	}
	return result
}

// RecoveryActions is deliberately empty. Reporting the condition and asking the
// operator is the whole check; a scheduled reboot is not a scripted remediation.
func (c *Check) RecoveryActions(lastResult *checks.Result) []checks.RecoveryAction {
	return nil
}

// HasOperatorDecisionPath tells the coverage projection that this check's
// remediation path is the operator decision it raises, not a recovery action.
func (c *Check) HasOperatorDecisionPath() bool { return true }

// ExecuteAction refuses every action id: there are none to run.
func (c *Check) ExecuteAction(ctx context.Context, actionID string) checks.ActionResult {
	return checks.ActionResult{
		ActionID:  actionID,
		CheckID:   c.ID(),
		Timestamp: c.now(),
		Error:     fmt.Sprintf("check %s has no scripted recovery actions", c.ID()),
		Message:   "Kernel memory maintenance is an operator decision, not an automatic action",
	}
}

func verdictDetails(verdict Verdict) map[string]interface{} {
	details := map[string]interface{}{
		"maintenanceLevel":   string(verdict.Level),
		"maintenanceReason":  verdict.Reason,
		"fingerprint":        verdict.Fingerprint,
		"generation":         verdict.Generation,
		"bootId":             verdict.BootID,
		"platform":           verdict.OS,
		"setpointPath":       verdict.SetpointSource,
		"slabBytes":          verdict.SlabBytes,
		"reclaimableBytes":   verdict.Reclaimable,
		"unreclaimableBytes": verdict.Unreclaimable,
		"usedBytes":          verdict.UsedBytes,
		"shareOfUsedPercent": verdict.SharePercent,
		"baselineBytes":      verdict.BaselineBytes,
		"growthBytes":        verdict.GrowthBytes,
		"growthBytesPerDay":  verdict.GrowthBytesPerDay,
		"growthRateKnown":    verdict.GrowthRateKnown,
	}
	if !verdict.BaselineObservedAt.IsZero() {
		details["baselineObservedAt"] = verdict.BaselineObservedAt.UTC().Format(time.RFC3339Nano)
	}
	if !verdict.SuppressedUntil.IsZero() {
		details["suppressedUntil"] = verdict.SuppressedUntil.UTC().Format(time.RFC3339Nano)
		details["suppressionKind"] = verdict.SuppressionKind
	}
	if verdict.GrantID != "" {
		details["grantId"] = verdict.GrantID
	}
	return details
}
