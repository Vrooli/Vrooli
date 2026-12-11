package companion_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Feature: a companion-created claim carries the resource's declared policy
//
//	As an operator who declared an idle-unload TTL in resource.json
//	I want every claim the companion creates to carry it
//	So that a resident model is unloaded after the declared dwell instead of
//	staying resident for days.

// repoRoot is the source root as seen from this package directory.
var repoRoot = filepath.Join("..", "..", "..")

// Scenario: the manifest's idle policy and ladder reach the ledger row.
func TestDeclaredIdlePolicyReachesTheClaim(t *testing.T) {
	// Given a resource that declares a 15 minute idle grace and unload TTL
	spec := internalcapacity.ResourceClaimSpec{
		ResourceKind: "vram", PreferredBytes: 12 << 30, Priority: "service",
		YieldWhenIdle: true, IdleGraceSeconds: 900, IdleUnloadTTLSeconds: 900,
		Profile: &internalcapacity.DegradeProfile{
			Steps: []internalcapacity.DegradeStep{{Label: "big", AmountBytes: 12 << 30}, {Label: "cpu"}},
			Apply: internalcapacity.DegradeApply{Verb: "capacity", Argv: []string{"degrade", "--to", "{label}"}},
		},
	}
	h := newHost(t)
	runner, err := companion.New(companion.Config{Resource: "ollama", Observer: observed(7 << 30), Ledger: h.Ledger}.WithClaimSpec(spec))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// When the companion sees a model and creates the claim
	runner.SyncOnce(context.Background())

	// Then the row carries the declared idle policy, tier, no-reclaim grant and ladder
	row := h.Stored(h.Only("ollama").ClaimID)
	if row.IdleGrace != 15*time.Minute || row.IdleUnloadTTL != 15*time.Minute || !row.YieldWhenIdle {
		t.Errorf("idle policy = grace %s ttl %s yield %v, want 15m/15m/true", row.IdleGrace, row.IdleUnloadTTL, row.YieldWhenIdle)
	}
	if row.Priority != internalcapacity.PriorityService || row.PreferredBytes != 12<<30 || row.FloorBytes != 0 || row.OwnerKind != "resource" {
		t.Errorf("claim = %+v, want a resource-owned service claim preferring 12 GiB with no floor", row)
	}
	if row.DegradeProfile == nil || len(row.DegradeProfile.Steps) != 2 || row.DegradeProfile.Steps[1].Label != "cpu" || row.DegradeProfile.Apply.Verb != "capacity" {
		t.Errorf("profile = %+v, want the declared two-step ladder and its apply verb", row.DegradeProfile)
	}
}

// Scenario: every resource that runs the companion carries its manifest.
func TestEveryCompanionResourceManifestReachesItsClaim(t *testing.T) {
	for _, resource := range []string{"ollama", "ollaya", "reranker", "pii-detector", "unstructured-io"} {
		t.Run(resource, func(t *testing.T) {
			// Given the resource's real manifest
			spec, ok, err := internalcapacity.LoadResourceClaimSpec(repoRoot, resource)
			if err != nil || !ok {
				t.Fatalf("LoadResourceClaimSpec(%s) = ok %v, err %v", resource, ok, err)
			}
			h := newHost(t)
			runner, err := companion.New(companion.Config{Resource: resource, Observer: observed(1 << 30), Ledger: h.Ledger}.WithClaimSpec(spec))
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			// When the companion creates a claim
			runner.SyncOnce(context.Background())

			// Then the declared values are on it, and none that are not declared
			row := h.Stored(h.Only(resource).ClaimID)
			if row.YieldWhenIdle != spec.YieldWhenIdle {
				t.Errorf("yield-when-idle = %v, manifest says %v", row.YieldWhenIdle, spec.YieldWhenIdle)
			}
			if want := time.Duration(spec.IdleGraceSeconds) * time.Second; row.IdleGrace != want {
				t.Errorf("idle grace = %s, manifest declares %s", row.IdleGrace, want)
			}
			if want := time.Duration(spec.IdleUnloadTTLSeconds) * time.Second; row.IdleUnloadTTL != want {
				t.Errorf("idle unload TTL = %s, manifest declares %s", row.IdleUnloadTTL, want)
			}
			if kind := spec.ResourceKind; kind != "" && row.ResourceKind != kind {
				t.Errorf("claim is on the %s axis, manifest declares %s", row.ResourceKind, kind)
			}
			if spec.Priority != "" && internalcapacity.PriorityTierName(row.Priority) != spec.Priority {
				t.Errorf("claim is at the %s tier, manifest declares %s", internalcapacity.PriorityTierName(row.Priority), spec.Priority)
			}
		})
	}
}

// Scenario: the Ollama manifest's 15 minute unload dwell is on its claim. This
// is the defect: the ledger row had the shared 1 minute grace and no TTL.
func TestOllamaManifestDeclaresFifteenMinuteIdleUnloadOnItsClaim(t *testing.T) {
	spec, _, err := internalcapacity.LoadResourceClaimSpec(repoRoot, "ollama")
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	h := newHost(t)
	runner, err := companion.New(companion.Config{Resource: "ollama", Observer: observed(7 << 30), Ledger: h.Ledger}.WithClaimSpec(spec))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	runner.SyncOnce(context.Background())
	if row := h.Stored(h.Only("ollama").ClaimID); row.IdleGrace != 15*time.Minute || row.IdleUnloadTTL != 15*time.Minute {
		t.Fatalf("ollama claim grace %s ttl %s, want 15m/15m", row.IdleGrace, row.IdleUnloadTTL)
	}
}

// Scenario: a resource that derives its own ladder keeps it as one unit.
func TestResourceDerivedLadderIsNotMixedWithTheManifestLadder(t *testing.T) {
	spec := internalcapacity.ResourceClaimSpec{
		PreferredBytes: 12 << 30, FloorBytes: 0, Priority: "service",
		Profile: &internalcapacity.DegradeProfile{Steps: []internalcapacity.DegradeStep{{Label: "manifest", AmountBytes: 12 << 30}}},
	}
	cfg := companion.Config{PreferredBytes: 6 << 30, FloorBytes: 3 << 30, Profile: `{"steps":[{"label":"own"}]}`}.WithClaimSpec(spec)
	if cfg.PreferredBytes != 6<<30 || cfg.FloorBytes != 3<<30 || !strings.Contains(cfg.Profile, `"own"`) {
		t.Fatalf("config = %+v, want the resource's own ladder preserved", cfg)
	}
	if cfg.Priority != "service" {
		t.Fatalf("priority = %q, want the manifest tier", cfg.Priority)
	}
}

// Scenario: Run applies the declared claim before it claims anything.
func TestRunAppliesTheDeclaredClaim(t *testing.T) {
	h := newHost(t)
	spec := internalcapacity.ResourceClaimSpec{ResourceKind: "vram", PreferredBytes: 1 << 30, Priority: "service", IdleUnloadTTLSeconds: 900}
	err := companion.Run(companion.CommandOptions{
		Config: companion.Config{Resource: "demo", Observer: observed(1 << 30), Ledger: h.Ledger},
		Claim: func(resource string) (internalcapacity.ResourceClaimSpec, bool, error) {
			if resource != "demo" {
				t.Errorf("claim source asked for %q, want the companion's own resource", resource)
			}
			return spec, true, nil
		},
		Stderr: &bytes.Buffer{},
	}, []string{"--once", "--parent-pid", "2"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if row := h.Stored(h.Only("demo").ClaimID); row.IdleUnloadTTL != 15*time.Minute {
		t.Fatalf("idle unload TTL = %s, want the declared 15m", row.IdleUnloadTTL)
	}
}

// Scenario: a companion that cannot read its manifest refuses to start rather
// than create claims without the declared policy.
func TestRunRefusesWithoutADeclaredClaim(t *testing.T) {
	for name, source := range map[string]companion.ClaimSource{
		"unreadable": func(string) (internalcapacity.ResourceClaimSpec, bool, error) {
			return internalcapacity.ResourceClaimSpec{}, false, errors.New("disk on fire")
		},
		"undeclared": func(string) (internalcapacity.ResourceClaimSpec, bool, error) {
			return internalcapacity.ResourceClaimSpec{}, false, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t)
			spy := h.spy()
			err := companion.Run(companion.CommandOptions{
				Config: companion.Config{Resource: "demo", Observer: observed(1 << 30), Ledger: spy},
				Claim:  source,
				Stderr: &bytes.Buffer{},
			}, []string{"--once", "--parent-pid", "2"})
			if err == nil {
				t.Fatal("Run succeeded without a declared claim")
			}
			if spy.lists+spy.claims != 0 || len(h.Live("demo")) != 0 {
				t.Fatalf("lists=%d claims=%d, want no ledger access", spy.lists, spy.claims)
			}
		})
	}
}

// Scenario: the default claim source reads the resource's own resource.json.
func TestDeclaredClaimReadsTheResourceManifest(t *testing.T) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "RESOURCE_ROOT" {
			return filepath.Join(root, "resources", "ollama")
		}
		return ""
	}
	spec, ok, err := companion.DeclaredClaim(getenv)("ollama")
	if err != nil || !ok {
		t.Fatalf("DeclaredClaim = ok %v, err %v", ok, err)
	}
	if spec.IdleUnloadTTLSeconds != 900 || spec.IdleGraceSeconds != 900 {
		t.Fatalf("spec idle policy = grace %ds/ttl %ds, want 900/900", spec.IdleGraceSeconds, spec.IdleUnloadTTLSeconds)
	}
}

// Feature: a claim whose idle policy predates the manifest converges to it.
//
// No verb edits a claim's idle policy in place, and the live Ollama claim had
// been created before the TTL was carried, so recreating the companion alone
// would never have changed the row.

// declaredPolicy is Ollama's 15 minute dwell, as the manifest declares it.
func declaredPolicy(c *companion.Config) {
	c.PreferredBytes, c.FloorBytes, c.Priority = 12<<30, 0, "service"
	c.YieldWhenIdle, c.IdleGrace, c.IdleUnloadTTL = true, 15*time.Minute, 15*time.Minute
}

// staleClaim seeds the row Ollama had before the TTL was carried: the shared
// 1 minute grace and no unload TTL.
func (h *host) staleClaim(profile string) capacityapp.ClaimView {
	request := companiontest.VRAM("ollama", "resource", 0, 12<<30, 0)
	request.YieldWhenIdle, request.IdleGrace, request.PriorityTier, request.ProfileJSON = true, time.Minute, "service", profile
	return h.Seed(request)
}

func TestClaimWithoutTheDeclaredUnloadTTLIsReplacedOnce(t *testing.T) {
	// Given a live granted claim with the shared 1m grace and no TTL, in use
	h := newHost(t)
	stale := h.staleClaim("")
	if _, err := h.Writer().Activity(context.Background(), capacityapp.Ref{ClaimID: stale.ClaimID, State: "active"}); err != nil {
		t.Fatal(err)
	}

	// When the companion syncs
	h.runner("ollama", observed(7<<30), declaredPolicy).SyncOnce(context.Background())

	// Then the old row is released and exactly one new row carries the declared
	// policy, and is marked active so it is not unloaded mid-request
	if got := h.Stored(stale.ClaimID).Status; got != internalcapacity.StatusReleased {
		t.Fatalf("stale claim status = %s, want released", got)
	}
	fresh := h.Only("ollama")
	row := h.Stored(fresh.ClaimID)
	if fresh.ClaimID == stale.ClaimID || row.IdleUnloadTTL != 15*time.Minute || row.IdleGrace != 15*time.Minute {
		t.Fatalf("replacement = %+v, want a new claim with the declared idle policy", row)
	}
	if fresh.ActivityState != "active" {
		t.Fatalf("replacement activity = %q, want the work owner's active state carried over", fresh.ActivityState)
	}
}

// Scenario: a fresh claim asks for the declared ladder and keeps what it is
// granted. The observed size neither sets the request nor resizes the grant:
// use above the grant is attributed to the claim and counted as occupied, and
// the footprint it leaves sizes the rung at the next admission.
func TestFreshClaimAsksForTheDeclarationAndKeepsItsGrant(t *testing.T) {
	// Given a device with 3.5 GiB free
	h := newHost(t)
	h.Occupy(0, gib(24)-gib(7)/2)
	spy := h.spy()
	runner := h.runner("ollama", observed(7<<30), func(c *companion.Config) {
		c.Ledger, c.PreferredBytes, c.FloorBytes = spy, 4<<30, 3<<30
	})

	runner.SyncOnce(context.Background())

	// Then the claim asks for the declared 4 GiB ladder and is granted what fits
	granted := h.Only("ollama")
	row := h.Stored(granted.ClaimID)
	if row.PreferredBytes != 4<<30 || row.FloorBytes != 3<<30 || granted.AmountBytes != 3<<30 {
		t.Fatalf("claim = preferred %d floor %d amount %d, want the 4/3 GiB ladder granted at its 3 GiB floor", row.PreferredBytes, row.FloorBytes, granted.AmountBytes)
	}

	// And the 7 GiB observation never resizes the grant
	runner.SyncOnce(context.Background())
	if again := h.Only("ollama"); again.ClaimID != granted.ClaimID || again.AmountBytes != granted.AmountBytes {
		t.Fatalf("claim changed from %+v to %+v, the observation must not resize the grant", granted, again)
	}
	if spy.claims != 1 || spy.releases != 0 {
		t.Fatalf("claims=%d releases=%d, want one claim and no release", spy.claims, spy.releases)
	}
}

func TestClaimMatchingTheDeclarationIsNotReplaced(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(7<<30), declaredPolicy).SyncOnce(context.Background())
	converged := h.Only("ollama")
	spy := h.spy()

	h.runner("ollama", observed(7<<30), declaredPolicy, func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

	if spy.releases != 0 || spy.claims != 0 || spy.heartbeats != 1 {
		t.Fatalf("releases=%d claims=%d heartbeats=%d, a converged claim must only be heartbeated", spy.releases, spy.claims, spy.heartbeats)
	}
	if got := h.Only("ollama"); got.ClaimID != converged.ClaimID {
		t.Fatalf("claim replaced: %+v", got)
	}
}

func TestDegradedClaimKeepsItsModeInsteadOfBeingReplaced(t *testing.T) {
	h := newHost(t)
	stale := h.staleClaim(`{"steps":[{"label":"big","amount_bytes":12884901888},{"label":"small","amount_bytes":4294967296}],"upshift":true}`)
	if _, err := h.Writer().Degrade(context.Background(), capacityapp.Ref{ClaimID: stale.ClaimID, ToStep: "small"}); err != nil {
		t.Fatal(err)
	}
	if got := h.Only("ollama"); got.Status != "degraded" {
		t.Fatalf("fixture claim = %+v, want degraded", got)
	}
	spy := h.spy()

	h.runner("ollama", observed(4<<30), declaredPolicy, func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

	if spy.releases != 0 || spy.claims != 0 {
		t.Fatalf("releases=%d claims=%d, a degraded claim records the operating mode and must not be replaced", spy.releases, spy.claims)
	}
}

func TestUndeclaredGraceIsNotTreatedAsDrift(t *testing.T) {
	h := newHost(t)
	h.staleClaim("")
	spy := h.spy()

	h.runner("ollama", observed(7<<30), func(c *companion.Config) { c.Ledger, c.YieldWhenIdle = spy, true }).SyncOnce(context.Background())

	if spy.releases != 0 {
		t.Fatalf("releases=%d, the list view reports the effective grace, so an undeclared grace cannot drift", spy.releases)
	}
}

// Feature: a lost generation race is re-read, not logged as a failure
//
//	The work owner's edge reports activity, which bumps the claim's
//	generation, between this loop's read and its write. The heartbeat stays
//	guarded by the generation, so the loop reads again and retries once.

// syncAgainstRacingWriter syncs a companion whose claim another writer moves
// after the companion has read it, n times over.
func syncAgainstRacingWriter(t *testing.T, h *host, flips int) (*spy, string) {
	t.Helper()
	h.runner("ollama", observed(4<<30)).SyncOnce(context.Background())
	spy := h.spy()
	spy.afterList = h.activityFlip(flips)
	var log strings.Builder
	h.runner("ollama", observed(4<<30), func(c *companion.Config) { c.Ledger, c.Log = spy, &log }).SyncOnce(context.Background())
	return spy, log.String()
}

func TestHeartbeatThatLosesAGenerationRaceRetriesOnceAgainstTheCurrentGeneration(t *testing.T) {
	// Given activity moves the generation between the read and the heartbeat
	h := newHost(t)

	spy, log := syncAgainstRacingWriter(t, h, 1)

	// Then the heartbeat is retried at the new generation and lands
	if spy.heartbeats != 2 || spy.heartbeatGenerations[1] <= spy.heartbeatGenerations[0] || !strings.Contains(log, "retrying once") {
		t.Fatalf("heartbeats at %v log %q, want a failed one then a reported retry at the moved generation", spy.heartbeatGenerations, log)
	}
	if spy.heartbeatGenerations[1] != h.Only("ollama").Generation {
		t.Fatalf("retried at %v, but the claim is at generation %d", spy.heartbeatGenerations, h.Only("ollama").Generation)
	}
}

func TestRetryIsBoundedToOneAttempt(t *testing.T) {
	// Given a writer that moves the generation after every read
	spy, _ := syncAgainstRacingWriter(t, newHost(t), 100)

	if spy.heartbeats != 2 {
		t.Fatalf("heartbeats = %d (%v), want exactly one retry", spy.heartbeats, spy.heartbeatGenerations)
	}
}

func TestRetryNeverFollowsAReplacedClaim(t *testing.T) {
	// Given the claim was replaced between the read and the write
	h := newHost(t)
	h.runner("ollama", observed(4<<30)).SyncOnce(context.Background())
	var replacement capacityapp.ClaimView
	spy := h.spy()
	spy.afterList = func(claims []companion.LedgerClaim) {
		if replacement.ClaimID != "" {
			return
		}
		if _, err := h.Writer().Release(context.Background(), capacityapp.Ref{ClaimID: claims[0].ClaimID}); err != nil {
			t.Fatal(err)
		}
		replacement = h.Seed(companiontest.VRAM("ollama", "resource", 0, 4<<30, 4<<30))
	}

	h.runner("ollama", observed(4<<30), func(c *companion.Config) { c.Ledger = spy }).SyncOnce(context.Background())

	if spy.heartbeats != 1 {
		t.Fatalf("heartbeats = %d, want no retry against a different claim (%v)", spy.heartbeats, spy.heartbeatGenerations)
	}
	if got := h.Stored(replacement.ClaimID); got.Generation != replacement.Generation {
		t.Fatalf("the replacement claim was renewed by a stale loop: %+v", got)
	}
}

func TestReporterHeartbeatRetriesAStaleGenerationOnce(t *testing.T) {
	h := newHost(t)
	h.runner("ollama", observed(4<<30)).SyncOnce(context.Background())
	spy := h.spy()
	spy.afterList = h.activityFlip(1)

	if err := (companion.Reporter{Resource: "ollama", Ledger: spy}).Heartbeat(context.Background()); err != nil {
		t.Fatalf("Heartbeat: %v (generations %v)", err, spy.heartbeatGenerations)
	}
	if spy.heartbeats != 2 {
		t.Fatalf("heartbeats = %d, want one retry", spy.heartbeats)
	}
}
