package permissionowners

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/internal/accounttool"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
)

type fakeAccountToolOwner struct {
	plan         accounttool.Plan
	afterApply   accounttool.Plan
	planErr      error
	applyErr     error
	reviewCalls  int
	applyCalls   int
	lastHome     string
	lastName     string
	lastReview  string
}

func (f *fakeAccountToolOwner) Review(_ context.Context, home, name string) (accounttool.Plan, error) {
	f.reviewCalls++
	f.lastHome = home
	f.lastName = name
	if f.planErr != nil {
		return accounttool.Plan{}, f.planErr
	}
	return f.plan, nil
}

func (f *fakeAccountToolOwner) Apply(_ context.Context, home, name, reviewSHA256 string) (accounttool.Plan, error) {
	f.applyCalls++
	f.lastHome = home
	f.lastName = name
	f.lastReview = reviewSHA256
	if f.applyErr != nil {
		return accounttool.Plan{}, f.applyErr
	}
	return f.afterApply, nil
}

const fixtureAccountHome = "/home/fixture/vrooli-account"

func useFakeAccountTool(t *testing.T, owner *fakeAccountToolOwner) {
	t.Helper()
	previousOwner, previousHome := AccountToolOwner, AccountToolHome
	AccountToolOwner = owner
	AccountToolHome = func() (string, error) { return fixtureAccountHome, nil }
	t.Cleanup(func() { AccountToolOwner, AccountToolHome = previousOwner, previousHome })
}

func accountToolHumanContext() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{authz.MutationCapability},
	})
}

func fixtureAccountPlan(digest string) accounttool.Plan {
	return accounttool.Plan{
		Name: "node", Version: "22.14.0", Action: "install",
		SHA256: strings.Repeat("a", 64), ReviewSHA256: digest,
		DownloadBytes: 1000, InstalledBytes: 800, RequiredBytes: 1200,
	}
}

func TestAccountToolReviewAndExplicitApplyUseExactDigest(t *testing.T) {
	digest := strings.Repeat("b", 64)
	owner := &fakeAccountToolOwner{plan: fixtureAccountPlan(digest)}
	owner.afterApply = owner.plan
	owner.afterApply.Action = "keep"
	useFakeAccountTool(t, owner)
	ctx := accountToolHumanContext()

	plan, err := accountToolReview(ctx, "local", "node")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Name != "node" || plan.Version != "22.14.0" || plan.Action != "install" ||
		plan.SHA256 != strings.Repeat("a", 64) || plan.ReviewSHA256 != digest ||
		plan.DownloadBytes != 1000 || plan.InstalledBytes != 800 || plan.RequiredBytes != 1200 {
		t.Fatalf("plan = %+v", plan)
	}
	if owner.reviewCalls != 1 || owner.lastHome != fixtureAccountHome || owner.lastName != "node" {
		t.Fatalf("owner review calls=%d home=%q name=%q", owner.reviewCalls, owner.lastHome, owner.lastName)
	}
	if strings.Contains(fmt.Sprintf("%+v", plan), fixtureAccountHome) {
		t.Fatalf("plan leaked account path: %+v", plan)
	}

	before := owner.applyCalls
	if _, err := accountToolApply(ctx, "local", "node", digest, false); err == nil || owner.applyCalls != before {
		t.Fatalf("unapproved apply err=%v applyCalls=%d", err, owner.applyCalls)
	}
	if _, err := accountToolApply(ctx, "local", "node", strings.Repeat("c", 64), true); err == nil || owner.applyCalls != before {
		t.Fatalf("wrong digest apply err=%v applyCalls=%d", err, owner.applyCalls)
	}

	// The review changed after the person approved it. The old digest must not
	// reach the owner's apply path.
	owner.plan.ReviewSHA256 = strings.Repeat("d", 64)
	if _, err := accountToolApply(ctx, "local", "node", digest, true); err == nil || owner.applyCalls != before {
		t.Fatalf("changed review apply err=%v applyCalls=%d", err, owner.applyCalls)
	}
	owner.plan.ReviewSHA256 = digest

	current, err := accountToolApply(ctx, "local", "node", strings.ToUpper(digest), true)
	if err != nil {
		t.Fatal(err)
	}
	if current.Action != "keep" || current.Name != "node" || current.ReviewSHA256 != digest {
		t.Fatalf("current = %+v", current)
	}
	if owner.applyCalls != 1 || owner.lastReview != digest || owner.lastHome != fixtureAccountHome || owner.lastName != "node" {
		t.Fatalf("owner apply calls=%d review=%q home=%q name=%q", owner.applyCalls, owner.lastReview, owner.lastHome, owner.lastName)
	}
}

func TestAccountToolDeniesNonLocalAgentsAndUnownedContexts(t *testing.T) {
	digest := strings.Repeat("e", 64)
	owner := &fakeAccountToolOwner{plan: fixtureAccountPlan(digest)}
	owner.afterApply = owner.plan
	owner.afterApply.Action = "keep"
	useFakeAccountTool(t, owner)

	readOnly := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-1", Verified: true,
		Source: identity.SourceScenarioAuthenticator, Scopes: []string{"vrooli-onboarding:read"},
	})
	agent := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "run-1", Verified: true,
		Source: identity.SourceAgentProvenance, Scopes: []string{authz.MutationCapability},
	})
	for name, test := range map[string]struct {
		ctx    context.Context
		target string
		name   string
	}{
		"anonymous":  {context.Background(), "local", "node"},
		"read only":  {readOnly, "local", "node"},
		"agent":      {agent, "local", "node"},
		"remote":     {accountToolHumanContext(), "other", "node"},
		"path name":  {accountToolHumanContext(), "local", "../node"},
		"empty name": {accountToolHumanContext(), "local", " "},
	} {
		if _, err := accountToolReview(test.ctx, test.target, test.name); err == nil {
			t.Errorf("%s review was accepted", name)
		}
		for _, approve := range []bool{false, true} {
			if _, err := accountToolApply(test.ctx, test.target, test.name, digest, approve); err == nil {
				t.Errorf("%s apply approve=%v was accepted", name, approve)
			}
		}
	}
	if owner.reviewCalls != 0 || owner.applyCalls != 0 {
		t.Fatalf("owner called for denied request: review=%d apply=%d", owner.reviewCalls, owner.applyCalls)
	}
}

func TestAccountToolMapsBlockedAndRedactsOwnerErrors(t *testing.T) {
	owner := &fakeAccountToolOwner{plan: accounttool.Plan{
		Name: "node", Action: "blocked", Reason: "occupied",
	}}
	useFakeAccountTool(t, owner)
	ctx := accountToolHumanContext()

	blocked, err := accountToolReview(ctx, "local", "node")
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Action != "blocked" || blocked.Reason != "occupied" {
		t.Fatalf("blocked = %+v", blocked)
	}
	blockedDigest := strings.Repeat("f", 64)
	owner.plan.ReviewSHA256 = blockedDigest
	if _, err := accountToolApply(ctx, "local", "node", blockedDigest, true); err == nil || owner.applyCalls != 0 {
		t.Fatalf("blocked apply err=%v calls=%d", err, owner.applyCalls)
	}

	owner.planErr = fmt.Errorf("inspect %s secret-name: denied", fixtureAccountHome)
	if _, err := accountToolReview(ctx, "local", "node"); err == nil || strings.Contains(err.Error(), fixtureAccountHome) || strings.Contains(err.Error(), "secret-name") {
		t.Fatalf("review error leaked path: %v", err)
	}
	owner.planErr = errors.New("GET https://example.invalid/private failed")
	if _, err := accountToolReview(ctx, "local", "node"); err == nil || strings.Contains(err.Error(), "http") || strings.Contains(err.Error(), "example.invalid") {
		t.Fatalf("review error leaked URL: %v", err)
	}

	owner.planErr = nil
	owner.plan = fixtureAccountPlan(strings.Repeat("9", 64))
	owner.applyErr = fmt.Errorf("write %s failed at https://example.invalid/private", fixtureAccountHome)
	_, err = accountToolApply(ctx, "local", "node", strings.Repeat("9", 64), true)
	if err == nil || strings.Contains(err.Error(), fixtureAccountHome) || strings.Contains(err.Error(), "http") || strings.Contains(err.Error(), "example.invalid") {
		t.Fatalf("apply error leaked: %v", err)
	}
}