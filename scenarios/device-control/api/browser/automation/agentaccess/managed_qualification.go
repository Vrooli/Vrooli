package agentaccess

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type managedQualification struct {
	client     *driver.Client
	meter      sessionpermission.ByteBudgetVerifier
	mu         sync.Mutex
	report     sessionpermission.BackendReport
	retryAfter time.Time
	lastErr    error
}

// NewManagedCapabilityReporter qualifies the local adapter in a fresh context.
// A failed attempt never mints a receipt. Serialize retries to avoid exhausting
// browser capacity when the driver is starting or unavailable.
func NewManagedCapabilityReporter(client *driver.Client, meter sessionpermission.ByteBudgetVerifier) CapabilityReporter {
	return &managedQualification{client: client, meter: meter}
}

func (q *managedQualification) BackendReports(ctx context.Context) ([]sessionpermission.BackendReport, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A partial observation may be transient. Keep the measured basic capabilities
	// available and recheck the missing tree at most once per minute on demand.
	if !slices.Contains(q.report.Capabilities, sessionpermission.CapabilityAccessibilityTree) && time.Now().After(q.retryAfter) {
		probe, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		report, err := q.probe(probe)
		switch {
		case err == nil:
			q.lastErr = nil
			q.report = report
			q.retryAfter = time.Now().Add(time.Minute)
		case q.report.Qualified:
			q.retryAfter = time.Now().Add(time.Minute)
		default:
			q.lastErr = err
			q.retryAfter = time.Now().Add(5 * time.Second)
		}
	}
	if q.lastErr != nil {
		return nil, q.lastErr
	}
	return []sessionpermission.BackendReport{q.report}, nil
}

func (q *managedQualification) probe(ctx context.Context) (report sessionpermission.BackendReport, err error) {
	execution := uuid.NewString()
	// Numeric UUID groups separated by hyphens can look like a phone
	// number to the accessibility redactor. Use one continuous word.
	challenge := strings.ReplaceAll(execution, "-", "_")
	// Serve only a synthetic challenge on an ephemeral loopback port. No
	// caller-provided URL, network dependency, or operator page is involved.
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return report, err
	}
	server := &http.Server{ReadHeaderTimeout: 2 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><p>Browser capability check</p>", challenge)
	})}
	go server.Serve(listener)
	defer server.Close()
	target := "http://" + listener.Addr().String() + "/"
	session, err := q.client.CreateSession(ctx, &driver.CreateSessionRequest{
		ExecutionID: execution, WorkflowID: uuid.NewString(),
		Options: driver.SessionOptions{
			PermissionProfile: &sessionpermission.Profile{ID: "managed-qualification", ProfileID: "managed-qualification", ProfileMode: "fresh", Effect: sessionpermission.EffectAct, Approval: sessionpermission.ApprovalNone, View: true, Control: true, URLAllow: []string{target + "*"}},
			Viewport:          driver.Viewport{Width: 640, Height: 480}, BrowserBackend: string(sessionpermission.BackendManaged), ReuseMode: "fresh", FrameScale: "css", Labels: map[string]string{"source": "agentaccess-qualification"}},
	})
	if err != nil {
		return report, fmt.Errorf("create qualification session: %w", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, closeErr := q.client.CloseSessionWithLease(cleanup, session.SessionID, execution, session.LeaseID)
		err = errors.Join(err, closeErr)
	}()
	if session.Reused || session.LeaseID == "" || session.ActivePageID == "" {
		return report, errors.New("driver did not return a fresh leased page")
	}

	page, err := q.client.Navigate(ctx, session.SessionID, execution, session.LeaseID, &driver.NavigateRequest{ExpectedPageID: session.ActivePageID, URL: target, WaitUntil: "load", TimeoutMs: 5000, Capture: true})
	if err != nil {
		return report, fmt.Errorf("navigate qualification page: %w", err)
	}
	if page.DriverPageID != session.ActivePageID || page.URL != target || page.Title != challenge || page.Screenshot == "" {
		return report, errors.New("managed browser did not render the qualification page")
	}
	state, err := q.client.GetNavigationState(ctx, session.SessionID, execution, session.LeaseID, session.ActivePageID)
	if err != nil {
		return report, fmt.Errorf("observe qualification page: %w", err)
	}
	if state.URL != target || state.Title != challenge {
		return report, errors.New("qualification page state mismatch")
	}
	caps := []sessionpermission.Capability{
		sessionpermission.CapabilityObserve,
		sessionpermission.CapabilityControl,
		sessionpermission.CapabilityExtensionInventory,
		sessionpermission.CapabilityExtensionHostPermissions,
		sessionpermission.CapabilityExtensionInstall,
		sessionpermission.CapabilityExtensionLoad,
	}
	// The normalized tree is optional. Never advertise it on screenshot
	// evidence alone, or prevent basic navigation if it is unavailable.
	tree, treeErr := q.client.GetAccessibilityTree(ctx, session.SessionID, execution, session.LeaseID, session.ActivePageID)
	var unavailable map[sessionpermission.Capability]string
	if treeErr == nil && tree.Tree.Root.Name == challenge && tree.Tree.NodeCount > 0 {
		caps = append(caps, sessionpermission.CapabilityAccessibilityTree)
	} else {
		unavailable = map[sessionpermission.Capability]string{
			sessionpermission.CapabilityAccessibilityTree: "The accessibility probe was inconclusive. Use a screenshot or check again in a minute.",
		}
	}
	if q.meter != nil {
		req := sessionpermission.ActionRequest{SessionID: session.SessionID, LeaseID: session.LeaseID, OwnerID: execution, Kind: "observe", CurrentURL: target}
		if err := q.meter.AuthorizeBrowserBytes(ctx, req, 256<<20); err != nil {
			return report, fmt.Errorf("measure qualification transfer: %w", err)
		}
		if err := q.meter.AuthorizeBrowserBytes(ctx, req, 1); !errors.Is(err, ErrBrowserTransferBudgetExceeded) {
			return report, errors.New("managed browser did not enforce the qualification transfer limit")
		}
		caps = append(caps, sessionpermission.CapabilityByteBudget)
	}
	return sessionpermission.BackendReport{Backend: sessionpermission.BackendManaged, Qualified: true, EvidenceID: session.SessionID, Capabilities: caps, Unavailable: unavailable}, nil
}
