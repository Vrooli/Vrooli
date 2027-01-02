package modelinventory

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"

	"storage-manager/internal/inventorycache"
	"storage-manager/internal/providers"
)

const (
	refreshInterval = 30 * time.Second
	observeTimeout  = 8 * time.Second
	ownerTimeout    = 3 * time.Second
)

type RuntimeDecisionSource interface {
	Last() providers.ModelEvictionDecision
	Policy() providers.ModelRetentionPolicy
}

type Service struct {
	roots       rootRequest
	load        func() (storage.OwnerInventory, error)
	runtime     RuntimeDecisionSource
	imageTools  func(context.Context) imageObservation
	receiptPath func(string) (string, error)
	now         func() time.Time

	mu      sync.Mutex
	pending chan struct{}
	last    *Report
}

func New(repoRoot string, runtime RuntimeDecisionSource) *Service {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	return &Service{
		roots: rootRequest{repoRoot: repoRoot, home: home, cache: cache, getenv: os.Getenv},
		load: func() (storage.OwnerInventory, error) {
			return inventorycache.Load(repoRoot, storage.HostPlatform())
		},
		runtime: runtime, imageTools: newImageToolsReader().observe,
		receiptPath: modelReceiptPath, now: time.Now,
	}
}

// Read shares one bounded observation across concurrent requests. A client
// disconnect never cancels work another reader is already waiting for.
func (s *Service) Read(ctx context.Context) (*Report, error) {
	s.mu.Lock()
	if s.last != nil && s.now().Sub(s.last.ObservedAt) < refreshInterval {
		report := s.last
		s.mu.Unlock()
		return report, nil
	}
	if s.pending == nil {
		s.pending = make(chan struct{})
		go s.refresh()
	}
	done := s.pending
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
		s.mu.Lock()
		report := s.last
		s.mu.Unlock()
		return report, nil
	}
}

func (s *Service) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), observeTimeout)
	defer cancel()
	report := s.observe(ctx)
	s.mu.Lock()
	s.last = &report
	close(s.pending)
	s.pending = nil
	s.mu.Unlock()
}

func (s *Service) observe(ctx context.Context) Report {
	report := Report{
		ObservedAt: s.now().UTC(),
		Coverage: Coverage{
			Status: "complete", Scope: "Model storage declarations, owner-reported Image Tools paths and known cache/share roots on this host.",
			MaxEntries: maxEntries,
			Excluded: []string{
				"Arbitrary home and filesystem trees, unconfigured shares and other users' stores",
				"External model references whose owner does not publish a scoped filesystem path",
				"Symlink targets below model roots and nested filesystems unless separately scoped",
				"Space sharing not reported through device/inode identity, including copy-on-write extents",
			},
		},
		Roots: []Root{}, Findings: []Finding{}, Receipts: []Receipt{}, ReceiptSources: []ReceiptSource{},
	}
	imageCtx, cancel := context.WithTimeout(ctx, ownerTimeout)
	defer cancel()
	imageResult := make(chan imageObservation, 1)
	go func() { imageResult <- s.imageTools(imageCtx) }()
	runtime, policies, stores := s.runtimeReport(report.ObservedAt)
	report.Runtime = runtime
	inventory, err := s.load()
	if err != nil {
		report.Coverage.Evidence = append(report.Coverage.Evidence, "Storage declarations: "+err.Error())
	}
	for _, finding := range inventory.Findings {
		switch finding.Code {
		case "malformed_manifest", "manifest_unreadable":
			report.Coverage.Evidence = append(report.Coverage.Evidence, "Storage declarations: "+finding.Message)
		}
	}
	image := <-imageResult
	report.ImageTools = image.report()
	policies[imageToolsOwner] = image.policy()
	s.roots.declaredRoots(inventory, &report, policies)
	s.roots.appendGovernedModelRoots(&report)
	image.appendRoots(&report, policies[imageToolsOwner])
	appendRuntimeRoots(&report, policies)
	s.roots.appendKnownRoots(&report)
	measureRoots(ctx, &report, maxEntries, s.roots.home, s.roots.cache, s.roots.repoRoot)
	reconcileOwnerLocations(report.Roots, policies)
	applyAliasPolicies(report.Roots)
	report.Findings = append(report.Findings, findings(report.Roots)...)
	imageReceipts, imageSource := image.receipts()
	report.Receipts = append(report.Receipts, imageReceipts...)
	report.ReceiptSources = append(report.ReceiptSources, imageSource)
	for _, owner := range stores {
		receipts, source := resourceReceipts(owner, s.receiptPath)
		report.Receipts = append(report.Receipts, receipts...)
		report.ReceiptSources = append(report.ReceiptSources, source)
	}
	slices.SortStableFunc(report.Receipts, func(a, b Receipt) int {
		left, leftErr := time.Parse(time.RFC3339Nano, a.At)
		right, rightErr := time.Parse(time.RFC3339Nano, b.At)
		if leftErr == nil && rightErr == nil {
			return right.Compare(left)
		}
		return strings.Compare(b.At, a.At)
	})
	if report.Runtime.Status != "observed" {
		report.Coverage.Evidence = append(report.Coverage.Evidence, "Runtime retention: "+report.Runtime.Evidence)
	}
	if report.ImageTools.Status != "observed" {
		report.Coverage.Evidence = append(report.Coverage.Evidence, "Image Tools retention: "+report.ImageTools.Evidence)
	}
	if len(report.Coverage.Evidence) > 0 {
		report.Coverage.Status = "partial"
	}
	return report
}

func (s *Service) runtimeReport(now time.Time) (Runtime, map[string]rootPolicy, []string) {
	policies := make(map[string]rootPolicy)
	knownStores := []string{"ollama", "ollaya"}
	for _, id := range knownStores {
		policies[id] = rootPolicy{Unknown, "No current runtime owner retention evidence was observed for this store."}
	}
	if s.runtime == nil {
		return Runtime{Status: "unknown", Evidence: "The model retention provider is unavailable."}, policies, knownStores
	}
	policy := s.runtime.Policy()
	decision := s.runtime.Last()
	result := Runtime{
		Status:   "observed",
		Approval: policy.Approval,
		Policy: &RuntimePolicy{
			CheckIntervalSeconds: int64(policy.CheckInterval / time.Second), IdleWindowSeconds: int64(policy.IdleWindow / time.Second),
			PressureIdleWindowSeconds: int64(policy.EffectivePressureIdleWindow() / time.Second), BudgetEviction: !policy.DisableBudgetEviction,
			NotifyBelowFreePercent: policy.NotifyBelowFreePercent, EvictBelowFreePercent: policy.EvictBelowFreePercent,
			EvictUntilFreePercent: policy.EvictUntilFreePercent, RegistryTagRefetchPenalty: policy.RegistryTagRefetchPenalty,
		},
	}
	if policy.PressureIdleMinimum > 0 {
		result.Policy.PressureIdleMinimumSeconds = int64(policy.PressureIdleMinimum / time.Second)
		result.Policy.PressureIdleMinimumAtFreePercent = &policy.PressureIdleMinimumAtFreePercent
	}
	configured := make(map[string]bool)
	for _, store := range policy.Stores {
		configured[store.Resource] = true
		policies[store.Resource] = rootPolicy{Unknown, "No current runtime owner retention evidence was observed for this store."}
		if !slices.Contains(knownStores, store.Resource) {
			knownStores = append(knownStores, store.Resource)
		}
	}
	for _, store := range knownStores {
		if !configured[store] {
			policies[store] = rootPolicy{AlarmOnly, "This store has no active Storage Manager model eviction policy."}
		}
	}
	if decision.ObservedAt.IsZero() {
		result.Status, result.Evidence = "unknown", "The periodic model retention provider has not completed an observation yet."
		return result, policies, knownStores
	}
	result.Decision = &decision
	if now.Sub(decision.ObservedAt) > 2*policy.CheckInterval {
		result.Status, result.Evidence = "unknown", "The most recent periodic model retention observation is stale."
		return result, policies, knownStores
	}
	mode := rootPolicy{ApprovalRequired, "Storage Manager requires operator approval and the resource owner rechecks the model before eviction."}
	switch policy.Approval {
	case providers.ModelApprovalAutomatic:
		mode = rootPolicy{Unknown, "Automatic eviction requires current exact reacquisition proof. This report does not request that qualification."}
	case providers.ModelApprovalReportOnly:
		mode = rootPolicy{AlarmOnly, "Storage Manager evaluates and reports candidates. The current policy disables eviction."}
	}
	var failed []string
	seen := make(map[string]bool)
	for _, store := range decision.Stores {
		seen[store.Resource] = true
		if store.Error == "" {
			policies[store.Resource] = mode
		} else {
			failed = append(failed, store.Resource)
		}
	}
	for _, store := range policy.Stores {
		if !seen[store.Resource] {
			failed = append(failed, store.Resource)
		}
	}
	if len(failed) > 0 {
		result.Status = "partial"
		if len(failed) >= len(policy.Stores) {
			result.Status = "unknown"
		}
		result.Evidence = fmt.Sprintf("Runtime retention evidence is unavailable for %s.", strings.Join(failed, ", "))
	}
	for _, candidate := range decision.Candidates {
		p, reason := mode.policy, mode.reason
		if !candidate.Eligible {
			p, reason = Protected, candidate.Held
			if reason == "" {
				p, reason = Unknown, "The resource did not report an eligibility reason."
			}
		}
		result.ModelVerdicts = append(result.ModelVerdicts, ModelVerdict{
			Owner: candidate.Resource, Model: candidate.Name, Policy: p, PolicyReason: reason,
		})
	}
	return result, policies, knownStores
}
