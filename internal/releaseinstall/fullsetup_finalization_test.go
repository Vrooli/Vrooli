package releaseinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFullSetupLocalFinalizationBudgetUsesAuthenticatedWork(t *testing.T) {
	smallPlan := FullSetupPlan{Footprint: FullSetupFootprint{SourceExpandedBytes: 2 << 20, InstalledBytes: 4 << 20}}
	smallPrepared := &preparedFullSetup{sourceExpanded: 2 << 20, sourceEntries: 100}
	small := fullSetupLocalFinalizationBudget(smallPlan, smallPrepared)
	if small < fullSetupLocalFinalizationMinimumBudget || small >= 3*time.Minute {
		t.Fatalf("small profile finalization budget = %v, want bounded near the minimum", small)
	}
	if again := fullSetupLocalFinalizationBudget(smallPlan, smallPrepared); again != small {
		t.Fatalf("budget is not deterministic: %v != %v", again, small)
	}

	largePlan := FullSetupPlan{Footprint: FullSetupFootprint{
		SourceExpandedBytes: 3 << 30, InstalledBytes: 4 << 30,
	}}
	largePrepared := &preparedFullSetup{sourceExpanded: 3 << 30, sourceEntries: 200_000}
	large := fullSetupLocalFinalizationBudget(largePlan, largePrepared)
	if large <= 30*time.Minute || large > fullSetupLocalFinalizationMaximumBudget {
		t.Fatalf("large account finalization budget = %v, want a scaled bounded budget", large)
	}
	if moreEntries := fullSetupLocalFinalizationBudget(largePlan, &preparedFullSetup{sourceExpanded: 3 << 30, sourceEntries: 400_000}); moreEntries <= large {
		t.Fatalf("budget did not grow with authenticated entry count: %v <= %v", moreEntries, large)
	}
	if moreBytes := fullSetupLocalFinalizationBudget(FullSetupPlan{Footprint: FullSetupFootprint{
		SourceExpandedBytes: 4 << 30, InstalledBytes: 5 << 30,
	}}, largePrepared); moreBytes <= large {
		t.Fatalf("budget did not grow with authenticated bytes: %v <= %v", moreBytes, large)
	}
	if capped := fullSetupLocalFinalizationBudget(FullSetupPlan{Footprint: FullSetupFootprint{
		SourceExpandedBytes: ^uint64(0), InstalledBytes: ^uint64(0),
	}}, &preparedFullSetup{sourceEntries: ^uint64(0)}); capped != fullSetupLocalFinalizationMaximumBudget {
		t.Fatalf("overflowing work finalization budget = %v, want explicit maximum", capped)
	}
	if bounded := fullSetupLocalFinalizationBudget(FullSetupPlan{Footprint: FullSetupFootprint{
		SourceExpandedBytes: 1 << 20, InstalledBytes: 1,
	}}, nil); bounded < fullSetupLocalFinalizationMinimumBudget {
		t.Fatalf("budget without prepared measurements = %v, below minimum", bounded)
	}
}

func TestFullSetupLocalFinalizationContextCancellationAndDeadlines(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	ctx, cancelFinalize := fullSetupLocalFinalizationContext(parent, 30*time.Second)
	defer cancelFinalize()
	if err := ctx.Err(); err != nil {
		t.Fatalf("finalization context inherited request cancellation: %v", err)
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("finalization context has no explicit deadline")
	}
	if remaining := time.Until(deadline); remaining <= 0 || remaining > 31*time.Second {
		t.Fatalf("finalization deadline remaining = %v, want budget-bounded", remaining)
	}

	expired, cancelExpired := fullSetupLocalFinalizationContext(parent, -1)
	defer cancelExpired()
	if !errors.Is(expired.Err(), context.DeadlineExceeded) {
		t.Fatalf("negative finalization budget error = %v, want deadline exceeded", expired.Err())
	}
	select {
	case <-expired.Done():
	default:
		t.Fatal("negative finalization budget did not lose authority immediately")
	}

	fallback, cancelFallback := fullSetupLocalFinalizationContext(parent, 0)
	defer cancelFallback()
	fallbackDeadline, ok := fallback.Deadline()
	if !ok || time.Until(fallbackDeadline) < time.Minute {
		t.Fatalf("zero budget fallback deadline = %v ok=%v, want minimum budget", fallbackDeadline, ok)
	}
	capped, cancelCapped := fullSetupLocalFinalizationContext(parent, 48*time.Hour)
	defer cancelCapped()
	cappedDeadline, ok := capped.Deadline()
	if !ok || time.Until(cappedDeadline) > fullSetupLocalFinalizationMaximumBudget+time.Second {
		t.Fatalf("oversized finalization budget deadline = %v ok=%v, want maximum cap", cappedDeadline, ok)
	}
}

func TestFullSetupSourceTreeDigestRefusesRedirectedRootsAndHonorsCancellation(t *testing.T) {
	if _, err := fullSetupSourceTreeDigest(context.Background(), "relative/source"); err == nil || !strings.Contains(err.Error(), "canonical absolute") {
		t.Fatalf("relative source root error = %v", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{"", "small payload\n", strings.Repeat("data", 1024)} {
		if err := os.WriteFile(filepath.Join(root, "nested", string(rune('a'+i))+".txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first, err := fullSetupSourceTreeDigest(context.Background(), root)
	if err != nil || len(first) != 64 {
		t.Fatalf("source tree digest = %q, %v", first, err)
	}
	second, err := fullSetupSourceTreeDigest(context.Background(), root)
	if err != nil || second != first {
		t.Fatalf("repeated source tree digest = %q, want %q (%v)", second, first, err)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if digest, err := fullSetupSourceTreeDigest(canceled, root); !errors.Is(err, context.Canceled) || digest != "" {
		t.Fatalf("canceled source tree digest = %q, %v, want context canceled", digest, err)
	}

	link := filepath.Join(t.TempDir(), "source-link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := fullSetupSourceTreeDigest(context.Background(), link); err == nil {
		t.Fatal("symlinked source root was accepted")
	}
}

func TestFullSetupFinalizationIOHonorsCanceledAuthority(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.WriteFile(source, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "destination")
	if _, err := copyFileWithExpectedDigest(canceled, source, destination, hashBytes([]byte("payload"))); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled copy error = %v, want context canceled", err)
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled copy created destination: %v", err)
	}

	proof := &fullSetupProof{Manifest: Manifest{"fixture-asset": hashBytes([]byte("payload"))}}
	ok, detail := verifyInstalledAsset(canceled, source, "fixture-asset", proof)
	if ok || !strings.Contains(detail, "context canceled") {
		t.Fatalf("canceled installed asset verification = ok:%v detail:%q", ok, detail)
	}
}

func TestFullSetupCommittedDeadlineFailureIsDeterministicAndRetryable(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()

	timedOut := req
	timedOut.testLocalFinalizationBudget = -1
	outcome, err := confirmFullSetup(ctx, timedOut, plan.ReviewSHA256, anchor, lookPath)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline-replayed confirm error = %v, want deadline exceeded", err)
	}
	if outcome.Complete || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("deadline-replayed outcome = %+v, must not fabricate completion", outcome)
	}
	if !strings.Contains(outcome.Message, "signed offline verification evidence could not be recorded") {
		t.Fatalf("deadline-replayed message = %q", outcome.Message)
	}
	if _, err := os.Stat(outcome.Result.BinaryPath); err != nil {
		t.Fatalf("signed files were not committed before finalization: %v", err)
	}
	if pending, pendingErr := readFullSetupPending(home); pendingErr != nil || pending == nil {
		t.Fatalf("deadline failure lost pending recovery record: %+v, %v", pending, pendingErr)
	}
	if proof, _, proofErr := readFullSetupProof(home, anchor); proofErr == nil || proof != nil {
		t.Fatalf("deadline failure recorded verification evidence after losing authority: %+v, %v", proof, proofErr)
	}

	retryPlan, retryPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	retryPrepared.close()
	if retryPlan.State != "recovering" || retryPlan.ReviewSHA256 != plan.ReviewSHA256 || len(retryPlan.Blockers) != 0 {
		t.Fatalf("retry plan = %+v", retryPlan)
	}
	retried, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !retried.Complete || !retried.Verification.Ready || !retried.Verification.FullHost {
		t.Fatalf("retry outcome = %+v, err=%v", retried, err)
	}
	if pending, pendingErr := readFullSetupPending(home); pendingErr != nil || pending != nil {
		t.Fatalf("pending record survived retry: %+v, %v", pending, pendingErr)
	}
}

func TestFullSetupUpgradeDeadlineFailurePreservesTransitionMarker(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	lookPath := fullSetupLookPath()
	plan, err := reviewUpgradePlan(ctx, reqB, anchor, lookPath)
	if err != nil || plan.State != "ready" {
		t.Fatalf("upgrade plan = %+v, %v", plan, err)
	}
	timedOut := reqB
	timedOut.testLocalFinalizationBudget = -1
	outcome, err := confirmFullSetupUpgrade(ctx, timedOut, plan.ReviewSHA256, anchor, lookPath)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline-replayed upgrade error = %v, want deadline exceeded", err)
	}
	if outcome.Complete || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("deadline-replayed upgrade outcome = %+v, must not fabricate completion", outcome)
	}
	receipt, found, receiptErr := ReadReceipt(home)
	if receiptErr != nil || !found || receipt.Version != "v1.3.0" {
		t.Fatalf("upgraded receipt after deadline failure = %+v found=%v err=%v", receipt, found, receiptErr)
	}
	if marker, markerErr := readFullSetupTransitionMarker(home); markerErr != nil || marker == nil {
		t.Fatalf("deadline failure lost transition marker: %+v, %v", marker, markerErr)
	}
	if proof, _, proofErr := readFullSetupProof(home, anchor); proofErr != nil || proof == nil || proof.Identity.Version != "v1.2.3" {
		t.Fatalf("deadline failure recorded upgraded evidence after losing authority: %+v, %v", proof, proofErr)
	}
}

func BenchmarkFullSetupSourceTreeDigest(b *testing.B) {
	root := b.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		b.Fatal(err)
	}
	payload := []byte(strings.Repeat("x", 1024))
	for i := 0; i < 256; i++ {
		name := filepath.Join(root, "nested", "file-"+time.Duration(i).String()+".txt")
		if err := os.WriteFile(name, payload, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := fullSetupSourceTreeDigest(context.Background(), root); err != nil {
			b.Fatal(err)
		}
	}
}
