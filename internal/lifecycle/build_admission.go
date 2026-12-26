package lifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	publiccapacity "github.com/vrooli/vrooli/packages/capacity"
)

// buildAdmissionCleanupTimeout bounds cleanup that runs after a build, for
// example runtime registry bookkeeping.
const buildAdmissionCleanupTimeout = 45 * time.Second

type buildAdmissionBroker interface {
	Admit(context.Context, publiccapacity.Work) (publiccapacity.RenewableLease, publiccapacity.Verdict, error)
	Close() error
}

type buildAdmissionBrokerFactory func(context.Context, string) (buildAdmissionBroker, error)

type buildAdmissionSession struct {
	once     sync.Once
	factory  buildAdmissionBrokerFactory
	maintain func(context.Context, publiccapacity.RenewableLease) *publiccapacity.Scope
	home     string
	broker   buildAdmissionBroker
	err      error
}

func (r *Runner) newBuildAdmissionSession() *buildAdmissionSession {
	factory := r.buildAdmissionFactory
	if factory == nil {
		factory = productionBuildAdmissionBroker
	}
	maintain := r.maintainBuildAdmission
	if maintain == nil {
		maintain = publiccapacity.Maintain
	}
	return &buildAdmissionSession{factory: factory, maintain: maintain, home: r.Home}
}

func (s *buildAdmissionSession) get(ctx context.Context) (buildAdmissionBroker, error) {
	s.once.Do(func() {
		s.broker, s.err = s.factory(ctx, s.home)
		if s.err == nil && s.broker == nil {
			s.err = fmt.Errorf("capacity broker factory returned nil")
		}
	})
	return s.broker, s.err
}

func (s *buildAdmissionSession) close() error {
	if s == nil || s.broker == nil {
		return nil
	}
	return s.broker.Close()
}

func productionBuildAdmissionBroker(ctx context.Context, home string) (buildAdmissionBroker, error) {
	path, err := internalcapacity.DefaultDBPath(home)
	if err != nil {
		return nil, fmt.Errorf("resolve capacity ledger: %w", err)
	}
	broker, err := publiccapacity.NewBroker(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open capacity broker: %w", err)
	}
	return broker, nil
}

// withBuildAdmission holds one broker operation claim around the complete
// install/build/publish sequence for a stale component. The estimate is the
// builder's declared reservation, not a measured process peak. A missing
// estimate or unavailable/denied broker fails closed rather than running an
// unclaimed build.
func (r *Runner) withBuildAdmission(ctx context.Context, itemSlug, component, runID string, reservation int64, work func(context.Context) (int, error)) (count int, resultErr error) {
	session := r.newBuildAdmissionSession()
	count, resultErr = r.withBuildAdmissionSession(ctx, session, itemSlug, component, runID, reservation, work)
	if closeErr := session.close(); closeErr != nil {
		resultErr = errors.Join(resultErr, fmt.Errorf("close component %s capacity broker: %w", component, closeErr))
	}
	return count, resultErr
}

func (r *Runner) withBuildAdmissionSession(ctx context.Context, session *buildAdmissionSession, itemSlug, component, runID string, reservation int64, work func(context.Context) (int, error)) (int, error) {
	if reservation <= 0 {
		return 0, fmt.Errorf("component %s has no declared build memory reservation; retry after its builder declares an estimate", component)
	}
	broker, err := session.get(ctx)
	if err != nil {
		return 0, fmt.Errorf("component %s build admission unavailable: %w", component, err)
	}
	if broker == nil {
		return 0, fmt.Errorf("component %s build admission unavailable: broker factory returned nil", component)
	}
	ownerID, err := buildAdmissionOwnerID(itemSlug, runID, component)
	if err != nil {
		return 0, err
	}
	lease, verdict, err := broker.Admit(ctx, publiccapacity.Work{OwnerID: ownerID, Demand: publiccapacity.Demand{RAMBytes: reservation}})
	if err != nil {
		return 0, fmt.Errorf("component %s build admission failed: %w", component, err)
	}
	if lease == nil {
		return 0, fmt.Errorf("component %s build admission %s (%s); retry when capacity is available", component, verdict.Kind, verdict.Reason)
	}

	scope := session.maintain(ctx, lease)
	count, workErr := work(scope.Context())
	workErr = errors.Join(workErr, ctx.Err())
	scope.StopRenew()
	joined := errors.Join(workErr, scope.Lost())
	if releaseErr := scope.Release(context.WithoutCancel(ctx)); releaseErr != nil {
		joined = errors.Join(joined, fmt.Errorf("release component %s build capacity lease: %w", component, releaseErr))
	}
	return count, joined
}

func buildAdmissionOwnerID(itemSlug, runID, component string) (string, error) {
	if strings.Contains(itemSlug, ":") || strings.Contains(component, ":") {
		return "", fmt.Errorf("invalid component build admission identity")
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("create component build admission identity: %w", err)
	}
	runID = strings.TrimSpace(runID)
	if runID == "" || strings.Contains(runID, ":") {
		runID = fmt.Sprintf("pid-%d-%s", os.Getpid(), hex.EncodeToString(nonce[:]))
	}
	owner := publiccapacity.OwnerIDFor(itemSlug, runID, "build-"+component)
	if owner == "" {
		return "", fmt.Errorf("invalid component build admission identity")
	}
	return owner, nil
}
