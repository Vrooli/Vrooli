package capacity

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// Reconcile diffs observed per-process GPU usage (attributed to a
// container/scenario/resource) against the active claim ledger and returns a
// finding per observed consumer above policy.TrackingThreshold. It only
// observes and classifies — no enforcement. UNCLAIMED and
// OVER_CLAIM are warn-level; CLAIMED is info. sizing, when given, says in an
// OVER_CLAIM message how the reservation was sized and what evidence sizes it
// now.
func Reconcile(ctx context.Context, snapshot hostinventory.Snapshot, ledger []CapacityClaim, attr Attributor, policy Policy, sizing ClaimSizer) []Finding {
	observations := observeClaimUsage(ctx, ledger, snapshot, attr)
	var findings []Finding
	// A reservation covers the aggregate, not each worker independently.
	sharedPIDs := map[string][]int{}
	for _, group := range observations.groups {
		for _, c := range group.claims {
			for _, proc := range group.procs {
				sharedPIDs[c.ClaimID] = append(sharedPIDs[c.ClaimID], proc.PID)
			}
		}
	}
	for _, c := range ledger {
		workers := observations.assigned[c.ClaimID]
		share, shared := observations.shares[c.ClaimID]
		if len(workers) == 0 && !shared {
			continue
		}
		observed := share
		var pids []int
		for _, proc := range workers {
			observed += int64(proc.UsedBytes)
			pids = append(pids, proc.PID)
		}
		pids = append(pids, sharedPIDs[c.ClaimID]...)
		if observed < policy.TrackingThreshold {
			continue
		}
		idx := gpuIndexValue(c.GPUIndex)
		f := Finding{Class: FindingClaimed, OwnerID: c.OwnerID, OwnerKind: c.OwnerKind, ResourceKind: ResourceKindVRAM, GPUIndex: &idx, ClaimID: c.ClaimID, ClaimedBytes: c.AmountBytes, ObservedBytes: observed, ObservedPeakBytes: c.ObservedPeakBytes, Severity: "info", PIDs: pids}
		if len(workers) == 1 && !shared {
			f.PID = workers[0].PID
			f.ProcessName = workers[0].ProcessName
		}
		if c.AmountBytes == 0 && observed > 0 {
			f.Class, f.Severity = FindingOverClaim, ActionWarn
			f.Message = fmt.Sprintf("owner %q workers %v use %s on gpu %d while the claim requires zero GPU memory%s", c.OwnerID, pids, humanBytes(observed), idx, describeSizing(sizing, c))
		} else if observed > c.AmountBytes && observed-c.AmountBytes > policy.ReconcileWarnThreshold {
			f.Class = FindingOverClaim
			f.Severity = ActionWarn
			f.Message = fmt.Sprintf("owner %q workers %v use %s on gpu %d but reserve %s (aggregate drift > %s)%s", c.OwnerID, pids, humanBytes(observed), idx, humanBytes(c.AmountBytes), humanBytes(policy.ReconcileWarnThreshold), describeSizing(sizing, c))
		} else {
			f.Message = fmt.Sprintf("owner %q workers %v use %s on gpu %d against a %s claim", c.OwnerID, pids, humanBytes(observed), idx, humanBytes(c.AmountBytes))
		}
		findings = append(findings, f)
	}
	// Apportioned shares stop at each claim's amount, so a holder whose
	// processes use more than all its claims together is reported here.
	for _, group := range observations.groups {
		var reserved int64
		var pids []int
		for _, c := range group.claims {
			reserved += c.AmountBytes
		}
		for _, proc := range group.procs {
			pids = append(pids, proc.PID)
		}
		if group.total <= reserved+policy.ReconcileWarnThreshold {
			continue
		}
		last := group.claims[len(group.claims)-1]
		idx := group.gpu
		findings = append(findings, Finding{Class: FindingOverClaim, OwnerID: last.OwnerID, OwnerKind: last.OwnerKind, ResourceKind: ResourceKindVRAM, GPUIndex: &idx, ClaimID: last.ClaimID, ClaimedBytes: reserved, ObservedBytes: group.total, Severity: ActionWarn, PIDs: pids,
			Message: fmt.Sprintf("holder pid %d workers %v use %s on gpu %d but its %d claims reserve %s (aggregate drift > %s)", group.holder.PID, pids, humanBytes(group.total), idx, len(group.claims), humanBytes(reserved), humanBytes(policy.ReconcileWarnThreshold))})
	}
	for _, unbound := range observations.unbound {
		proc := unbound.proc
		if int64(proc.UsedBytes) < policy.TrackingThreshold {
			continue
		}
		idx := proc.GPUIndex
		findings = append(findings, Finding{Class: FindingUnclaimed, OwnerID: observedOwnerLabel(unbound.attr, proc), ResourceKind: ResourceKindVRAM, GPUIndex: &idx, PID: proc.PID, ProcessName: proc.ProcessName, ObservedBytes: int64(proc.UsedBytes), Severity: ActionWarn, Message: fmt.Sprintf("GPU consumer pid %d has no unique capacity claim association: %s", proc.PID, unbound.reason)})
	}
	return findings
}

// describeSizing states the basis of a claim's reservation and, when the
// evidence now sizes it differently, the sized amount.
func describeSizing(sizing ClaimSizer, c CapacityClaim) string {
	if sizing == nil {
		return ""
	}
	sized, ok := sizing.Claim(c)
	if !ok {
		return ""
	}
	out := fmt.Sprintf("; rung %q is %s, declared %s", sized.Rung, sized.Basis, humanBytes(sized.DeclaredBytes))
	if sized.SizedBytes != c.AmountBytes {
		out += fmt.Sprintf(", evidence sizes it %s", humanBytes(sized.SizedBytes))
	}
	if sized.Note != "" {
		out += " (" + sized.Note + ")"
	}
	return out
}

type (
	unboundProcess struct {
		proc   hostinventory.GPUProcess
		attr   Attribution
		reason string
	}
	// holderGroup is one holder's processes on one GPU where that holder has
	// several VRAM claims. Their total is apportioned across the claims.
	holderGroup struct {
		holder Holder
		gpu    int
		claims []CapacityClaim // creation order
		procs  []hostinventory.GPUProcess
		total  int64
	}
	// Keep the sweep's identity and lineage decision for a resident
	// correction. Sampling PID names a second time under the lock could
	// assign another holder's worker to the wrong resource.
	processEvidence struct {
		process hostinventory.GPUProcess
		owners  map[string]bool
		held    bool
	}
	claimUsage struct {
		evidence []processEvidence
		assigned map[string][]hostinventory.GPUProcess
		// shares are the apportioned bytes of claims in a holderGroup. Only the
		// sum over a group matters to accounting; a share is not a per-claim
		// measurement, so it never writes a durable footprint and a zero share
		// is not absence.
		shares    map[string]int64
		groups    []holderGroup
		uncertain ExpiryExclusions
		unbound   []unboundProcess
	}
)

// present reports whether some GPU process is attributed to the claim.
func (u claimUsage) present(claimID string) bool {
	if len(u.assigned[claimID]) > 0 {
		return true
	}
	_, shared := u.shares[claimID]
	return shared
}

// holderClaimKey names one holder on one GPU.
type holderClaimKey struct {
	gpu    int
	holder Holder
}

// holderClaims indexes the active VRAM claims whose holder this process may
// probe, by GPU and holder, each list in creation order.
type holderClaims struct {
	byKey map[holderClaimKey][]CapacityClaim
	gpus  map[int]bool
}

func indexHolderClaims(claims []CapacityClaim) holderClaims {
	index := holderClaims{byKey: map[holderClaimKey][]CapacityClaim{}, gpus: map[int]bool{}}
	for _, c := range claims {
		if !IsActiveClaimStatus(c.Status) || c.ResourceKind != ResourceKindVRAM || !c.Holder.local() {
			continue
		}
		key := holderClaimKey{gpu: gpuIndexValue(c.GPUIndex), holder: c.Holder}
		index.byKey[key] = append(index.byKey[key], c)
		index.gpus[key.gpu] = true
	}
	for _, list := range index.byKey {
		sort.SliceStable(list, func(i, j int) bool {
			if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
				return list[i].CreatedAt.Before(list[j].CreatedAt)
			}
			return list[i].ClaimID < list[j].ClaimID
		})
	}
	return index
}

// nearest finds the nearest ancestor-or-self of proc that holds at least one
// active VRAM claim on proc's GPU. The ancestry is read only when such a
// holder exists, so hosts and processes without holders behave as before.
func (h holderClaims) nearest(ctx context.Context, lineage Lineage, proc hostinventory.GPUProcess) (holderClaimKey, bool) {
	if !h.gpus[proc.GPUIndex] {
		return holderClaimKey{}, false
	}
	for _, ancestor := range lineage.Ancestors(ctx, proc.PID) {
		key := holderClaimKey{gpu: proc.GPUIndex, holder: ancestor}
		if len(h.byKey[key]) > 0 {
			return key, true
		}
	}
	return holderClaimKey{}, false
}

// observeClaimUsage assigns each physical process once against the full active
// cohort. Exact normalized identities are evidence; family/prefix names are not
// an operation identity. Ambiguity is unknown presence, never proven absence.
//
// A process that is a claim holder, or descends from one, belongs to that
// holder's VRAM claims on its GPU. For a claim that receives such processes
// this replaces the family rule: a family process outside the holder's tree
// no longer makes the claim uncertain. It is never presence or absence
// evidence for any other claim: whatever the identity rules conclude about
// other claims from that process still stands, and a claim the process would
// have matched exactly becomes uncertain rather than absent. A process with no
// holder in its ancestry is treated exactly as before.
func observeClaimUsage(ctx context.Context, claims []CapacityClaim, snapshot hostinventory.Snapshot, attr Attributor) claimUsage {
	if attr == nil {
		attr = unknownAttributor{}
	}
	result := claimUsage{assigned: map[string][]hostinventory.GPUProcess{}, shares: map[string]int64{}, uncertain: ExpiryExclusions{}}
	holders := indexHolderClaims(claims)
	lineage := lineageFor(attr)
	held := map[holderClaimKey][]hostinventory.GPUProcess{}
	var heldOrder []holderClaimKey
	// beyondFamily records claims made uncertain for a reason other than the
	// family rule; holder attribution never lifts those.
	beyondFamily := map[string]bool{}
	apply := func(mark uncertainMark) {
		result.uncertain[mark.claimID] = mark.reason
		if !mark.family {
			beyondFamily[mark.claimID] = true
		}
	}
	for _, proc := range snapshot.GPUProcesses {
		a := attr.Attribute(ctx, proc.PID)
		ids := ownerCandidates(a, proc)
		binding := bindByIdentity(proc, ids, claims)
		key, heldByClaim := holders.nearest(ctx, lineage, proc)
		result.evidence = append(result.evidence, processEvidence{process: proc, owners: ids, held: heldByClaim})
		if heldByClaim {
			owned := map[string]bool{}
			for _, c := range holders.byKey[key] {
				owned[c.ClaimID] = true
			}
			for _, mark := range binding.marks {
				if !owned[mark.claimID] {
					apply(mark)
				}
			}
			if binding.target != "" && !owned[binding.target] {
				apply(uncertainMark{claimID: binding.target, reason: "process belongs to another claim's holder"})
			}
			if _, seen := held[key]; !seen {
				heldOrder = append(heldOrder, key)
			}
			held[key] = append(held[key], proc)
			continue
		}
		for _, mark := range binding.marks {
			apply(mark)
		}
		if binding.target != "" {
			result.assigned[binding.target] = append(result.assigned[binding.target], proc)
			continue
		}
		result.unbound = append(result.unbound, unboundProcess{proc: proc, attr: a, reason: binding.reason})
	}
	for _, key := range heldOrder {
		owned, procs := holders.byKey[key], held[key]
		for _, c := range owned {
			if !beyondFamily[c.ClaimID] {
				delete(result.uncertain, c.ClaimID)
			}
		}
		if len(owned) == 1 {
			// One claim: the holder's processes are an exact match for it.
			result.assigned[owned[0].ClaimID] = append(result.assigned[owned[0].ClaimID], procs...)
			continue
		}
		group := holderGroup{holder: key.holder, gpu: key.gpu, claims: owned, procs: procs}
		for _, proc := range procs {
			group.total += int64(proc.UsedBytes)
		}
		// Apportion in creation order, each claim up to its granted amount.
		remaining := group.total
		for _, c := range owned {
			share := min(remaining, max(c.AmountBytes, 0))
			result.shares[c.ClaimID] += share
			remaining -= share
		}
		result.groups = append(result.groups, group)
	}
	return result
}

type (
	uncertainMark struct {
		claimID string
		reason  string
		family  bool // set by the family rule
	}
	identityBinding struct {
		target string // the one claim the process exactly matches, if any
		marks  []uncertainMark
		reason string // why the process is unbound when target is empty
	}
)

// bindByIdentity applies the exact-identity and ambiguity rules to one
// process.
func bindByIdentity(proc hostinventory.GPUProcess, ids map[string]bool, claims []CapacityClaim) identityBinding {
	var binding identityBinding
	mark := func(claimID, reason string) {
		binding.marks = append(binding.marks, uncertainMark{claimID: claimID, reason: reason})
	}
	matches := []CapacityClaim{}
	for _, c := range claims {
		if !IsActiveClaimStatus(c.Status) || c.ResourceKind != ResourceKindVRAM || !sameGPU(c.GPUIndex, &proc.GPUIndex) {
			continue
		}
		if ids[strings.TrimSpace(c.OwnerID)] {
			matches = append(matches, c)
		}
	}
	for _, c := range claims {
		if c.OwnerKind == OwnerKindOp && IsActiveClaimStatus(c.Status) && sameGPU(c.GPUIndex, &proc.GPUIndex) {
			if colon := strings.IndexByte(c.OwnerID, ':'); colon > 0 && ids[c.OwnerID[:colon]] && !ids[c.OwnerID] {
				binding.marks = append(binding.marks, uncertainMark{claimID: c.ClaimID, reason: "resource family does not identify an operation", family: true})
			}
		}
	}
	if len(ids) > 1 {
		binding.reason = "conflicting canonical owner identities"
		for _, c := range matches {
			mark(c.ClaimID, binding.reason)
		}
		return binding
	}
	if len(matches) == 1 {
		binding.target = matches[0].ClaimID
		return binding
	}
	binding.reason = "no exact owner binding"
	if len(matches) > 1 {
		binding.reason = "ambiguous owner binding"
		for _, c := range matches {
			mark(c.ClaimID, binding.reason)
		}
	}
	if len(ids) == 0 {
		binding.reason = "process ownership is unknown"
		if processIdentityCouldHideOwner(proc) {
			for _, c := range claims {
				if claimRefreshable(c) && sameGPU(c.GPUIndex, &proc.GPUIndex) {
					mark(c.ClaimID, binding.reason)
				}
			}
		}
	}
	return binding
}

// processIdentityCouldHideOwner identifies unattributed executables whose
// name is too generic to exclude them from any resource claim. Named desktop,
// shell, and agent processes remain unclaimed findings, but they do not make
// a separate resource's exact process footprint unknowable.
func processIdentityCouldHideOwner(proc hostinventory.GPUProcess) bool {
	name := strings.ToLower(strings.TrimSpace(proc.ProcessName))
	if name == "" {
		return true
	}
	if space := strings.IndexAny(name, " \t"); space >= 0 {
		name = name[:space]
	}
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "python", "python3", "python3.10", "python3.11", "python3.12", "python3.13",
		"node", "nodejs", "java", "javaw", "dotnet", "ruby", "perl", "php", "bash", "sh":
		return true
	default:
		return false
	}
}

// ClaimResidencySample is a fresh process-attributed GPU observation for one
// exact resource claim. It is read-only; callers persist the sample together
// with their durable residency transition rather than mutating claim state.
type ClaimResidencySample struct {
	ClaimID    string
	Bytes      int64
	ObservedAt time.Time
}

// MeasureClaimResidency attributes one complete GPU-process snapshot against
// the full active claim cohort. A terminal target is included as a temporary
// active candidate solely for exact attribution; no claim status is changed.
// Unknown or ambiguous ownership and incomplete/stale probes remain errors,
// never inferred zero use.
func MeasureClaimResidency(ctx context.Context, cohort []CapacityClaim, target CapacityClaim, snapshot hostinventory.Snapshot, attr Attributor, now time.Time) (ClaimResidencySample, error) {
	if target.ClaimID == "" || target.OwnerKind != OwnerKindResource || target.ResourceKind != ResourceKindVRAM || target.Generation <= 0 {
		return ClaimResidencySample{}, fmt.Errorf("residency sampling requires an exact resource VRAM claim")
	}
	if problem := gpuProcessAbsenceProblem(snapshot, target, now); problem != "" {
		return ClaimResidencySample{}, fmt.Errorf("GPU process inventory cannot verify claim absence: %s", problem)
	}
	count := 0
	for _, claim := range cohort {
		if claim.ClaimID == target.ClaimID {
			count++
		}
	}
	if count > 1 {
		return ClaimResidencySample{}, fmt.Errorf("residency sampling has duplicate target claim identity")
	}
	claims := append([]CapacityClaim(nil), cohort...)
	if count == 0 {
		target.Status = StatusGranted
		claims = append(claims, target)
	}
	usage := observeClaimUsage(ctx, claims, snapshot, attr)
	if reason := usage.uncertain[target.ClaimID]; reason != "" {
		return ClaimResidencySample{}, fmt.Errorf("GPU process ownership for claim %q is uncertain: %s", target.ClaimID, reason)
	}
	if _, shared := usage.shares[target.ClaimID]; shared {
		return ClaimResidencySample{}, fmt.Errorf("claim %q shares its holder's GPU processes with other claims; an apportioned share is not a residency measurement", target.ClaimID)
	}
	var observed int64
	for _, proc := range usage.assigned[target.ClaimID] {
		observed += int64(proc.UsedBytes)
	}
	return ClaimResidencySample{ClaimID: target.ClaimID, Bytes: observed, ObservedAt: snapshot.FieldProvenance["gpu_processes"].ObservedAt.UTC()}, nil
}

func ownerCandidates(a Attribution, proc hostinventory.GPUProcess) map[string]bool {
	result := map[string]bool{}
	for _, id := range []string{a.OwnerID, NormalizeOwnerName(a.ContainerName), NormalizeProcessOwner(proc.ProcessName)} {
		id = strings.TrimSpace(id)
		if id != "" && id != OwnerUnknown {
			result[id] = true
		}
	}
	return result
}

// matchClaim also serves declared-resident adoption; ambiguity must not select
// an arbitrary existing row. Sampling and sweep use one full-cohort assignment.
func matchClaim(active []CapacityClaim, a Attribution, proc hostinventory.GPUProcess) (CapacityClaim, bool) {
	ids := ownerCandidates(a, proc)
	if len(ids) != 1 {
		return CapacityClaim{}, false
	}
	var found CapacityClaim
	count := 0
	for _, c := range active {
		if IsActiveClaimStatus(c.Status) && sameGPU(c.GPUIndex, &proc.GPUIndex) && ids[strings.TrimSpace(c.OwnerID)] {
			found = c
			count++
		}
	}
	return found, count == 1
}

func ownerMatches(claimOwner, candidate string) bool { return claimOwner == candidate }

func observedOwnerLabel(a Attribution, proc hostinventory.GPUProcess) string {
	if a.OwnerID != "" && a.OwnerID != OwnerUnknown {
		return a.OwnerID
	}
	if name := strings.TrimPrefix(strings.TrimSpace(a.ContainerName), "/"); name != "" {
		return name
	}
	if proc.ProcessName != "" {
		if owner := NormalizeProcessOwner(proc.ProcessName); owner != "" {
			return owner
		}
		return proc.ProcessName
	}
	return OwnerUnknown
}

// unknownAttributor is the null attributor (every PID is unknown).
type unknownAttributor struct{}

func (unknownAttributor) Attribute(_ context.Context, pid int) Attribution {
	return Attribution{PID: pid, OwnerID: OwnerUnknown}
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
