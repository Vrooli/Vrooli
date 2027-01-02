package instance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/rental"
	"compute-manager/internal/rental/rentaltest"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	acquireKey = "dm-acquire:release-op-1"
	enrollKey  = "dm-enroll:release-op-1"
	releaseKey = "dm-release:release-op-1"
	renewKey   = "dm-renew:release-op-1"
)

// lifecycleTokens knows three bearer tokens: Deployment Manager's own, one with
// a scope too many and another app's.
type lifecycleTokens struct{}

func (lifecycleTokens) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (lifecycleTokens) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	p := identity.Principal{Kind: identity.ActorService, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: lifecycleSubject, Audience: LifecycleAudience, Scopes: []string{lifecycleScope}}
	switch strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") {
	case "deployment-manager":
	case "wide":
		p.Scopes = append(p.Scopes, "compute-manager:write")
	case "other":
		p.Subject = "service:another-app"
	default:
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, p.Source)
	}
	return p, nil
}

func bearer(token string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+token)
			return next(ctx, req)
		}
	}))
}

func somebody(name string) rentaltest.As {
	return func(ctx context.Context) context.Context {
		return identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: name, Source: identity.SourcePersonalLocal})
	}
}

type app struct {
	*testing.T
	*rentaltest.World
	site *rentaltest.Site
	// dm is Deployment Manager with its own token.
	dm instanceconnect.InstanceServiceClient
}

func open(t *testing.T) *app {
	w := rentaltest.New(t)
	profiles := map[string]profile{"web-console/staging": {Deployment: "Web Console (staging)", Provider: "fake", Size: "small", Regions: []string{"eu"}, Image: "ubuntu-24.04", SSHUser: "root", LifetimeSeconds: 86400}}
	site := rentaltest.Serve(t, newModule(w.Engine, lifecycleTokens{}, profiles), map[string]rentaltest.As{"alice": somebody("alice"), "bob": somebody("bob"), "agent": rentaltest.Agent})
	return &app{T: t, World: w, site: site, dm: instanceconnect.NewInstanceServiceClient(site.Client, site.URL, bearer("deployment-manager"))}
}

func (a *app) as(name string) instanceconnect.InstanceServiceClient {
	return instanceconnect.NewInstanceServiceClient(a.site.Client, a.site.URL, rentaltest.By(name))
}

func ask[M any](m *M) *connect.Request[M] { return connect.NewRequest(m) }

func (a *app) want(err error, code connect.Code, what string) {
	a.Helper()
	if err == nil || connect.CodeOf(err) != code {
		a.Fatalf("%s: got %v, want %v", what, err, code)
	}
}

func staging() *instancev1.AcquireInstanceRequest {
	return &instancev1.AcquireInstanceRequest{IdempotencyKey: acquireKey, ProfileId: "web-console/staging", Region: "eu"}
}

func (a *app) acquire() *instancev1.Instance {
	a.Helper()
	got, err := a.dm.AcquireInstance(a.Context(), ask(staging()))
	if err != nil {
		a.Fatal(err)
	}
	return got.Msg.Instance
}

func TestDeploymentManagerTakesJoinsAndReleasesOneServer(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	a := open(t)
	ctx := t.Context()
	_, err := a.dm.GetAcquireReceipt(ctx, ask(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: acquireKey}))
	a.want(err, connect.CodeNotFound, "a receipt before the order")

	item := a.acquire()
	if again := a.acquire(); again.Id != item.Id || a.Fake.CreateCalls != 1 {
		t.Fatalf("asked twice, ordered %d times", a.Fake.CreateCalls)
	}
	if item.State != instancev1.InstanceState_INSTANCE_STATE_RUNNING || item.Tenant != "deployment-manager" || item.SpendIdempotencyKey != acquireKey || !item.ExpiresAt.AsTime().Equal(a.At.Add(24*time.Hour)) {
		t.Fatalf("%v", item)
	}
	if a.Bridge.Starts != 0 {
		t.Fatal("taking a server joined it")
	}
	other := staging()
	other.LifetimeSeconds = 3600
	_, err = a.dm.AcquireInstance(ctx, ask(other))
	a.want(err, connect.CodeAlreadyExists, "one key for another order")
	receipt, err := a.dm.GetAcquireReceipt(ctx, ask(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: acquireKey}))
	if err != nil {
		t.Fatal(err)
	}
	// Deployment Manager holds the receipt to exactly these facts.
	if s := receipt.Msg.SpendReceipt; receipt.Msg.State != "acquired" || s.InstanceId != item.Id || s.IdempotencyKey != acquireKey || s.AdmissionDecision != "approved" || s.QuoteState != "approved" || s.RequestState != "fulfilled" || s.TotalMinorPerMonth != 500 || s.CapMonthlyMinor != 709 {
		t.Fatalf("%v", receipt.Msg)
	}

	join := &instancev1.EnrollInstanceRequest{IdempotencyKey: enrollKey, AcquisitionIdempotencyKey: acquireKey, InstanceId: item.Id}
	for range 2 {
		joined, err := a.dm.EnrollInstance(ctx, ask(join))
		if err != nil || joined.Msg.Receipt.State != instancev1.EnrollmentState_ENROLLMENT_STATE_READY || joined.Msg.Instance.BridgeMachineId == "" || joined.Msg.Instance.BridgeMachineId != joined.Msg.Receipt.BridgeMachineId {
			t.Fatalf("%v %v", joined, err)
		}
	}
	if a.Bridge.Starts != 1 {
		t.Fatalf("joined %d times", a.Bridge.Starts)
	}
	read, err := a.dm.GetEnrollmentReceipt(ctx, ask(&instancev1.GetEnrollmentReceiptRequest{IdempotencyKey: enrollKey}))
	if err != nil || read.Msg.Receipt.AcquisitionIdempotencyKey != acquireKey || read.Msg.Receipt.InstanceId != item.Id {
		t.Fatalf("%v %v", read, err)
	}

	_, err = a.dm.GetDestroyReceipt(ctx, ask(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: releaseKey}))
	a.want(err, connect.CodeNotFound, "a release nobody asked for")
	_, err = a.dm.GetDestroyReceipt(ctx, ask(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: acquireKey}))
	a.want(err, connect.CodeFailedPrecondition, "an order's key read as a release")
	for range 2 {
		if _, err := a.dm.DestroyInstance(ctx, ask(&instancev1.DestroyInstanceRequest{Id: item.Id, IdempotencyKey: releaseKey})); err != nil {
			t.Fatal(err)
		}
	}
	gone, err := a.dm.GetDestroyReceipt(ctx, ask(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: releaseKey}))
	if err != nil {
		t.Fatal(err)
	}
	if r := gone.Msg.Receipt; r.State != instancev1.ReleaseState_RELEASE_STATE_RELEASED || r.Owner != "deployment-manager" || r.InstanceId != item.Id || r.ProviderInstanceId != item.ProviderInstanceId || r.Action != "release" || gone.Msg.Instance.State != instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		t.Fatalf("%v", gone.Msg)
	}
	if left := a.Fake.Charging(); len(left) != 0 {
		t.Fatalf("still there: %v", left)
	}
}

func TestLostRepliesAreReadNotRepeated(t *testing.T) {
	a := open(t)
	a.Fake.LoseCreateResponse = true
	a.Fake.FailWith("list", provider.ErrFakeOffline)
	_, err := a.dm.AcquireInstance(t.Context(), ask(staging()))
	a.want(err, connect.CodeUnavailable, "an order whose reply was lost")
	_, err = a.dm.GetAcquireReceipt(t.Context(), ask(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: acquireKey}))
	a.want(err, connect.CodeUnavailable, "its receipt")
	a.Fake.FailWith("list", nil)
	a.At = a.At.Add(time.Minute)
	if a.acquire().ProviderInstanceId == "" || a.Fake.CreateCalls != 1 {
		t.Fatalf("ordered %d times", a.Fake.CreateCalls)
	}
}

func TestOrderAboveItsCapIsBlockedForGood(t *testing.T) {
	a := open(t)
	a.Minor = 710
	_, err := a.dm.AcquireInstance(t.Context(), ask(staging()))
	a.want(err, connect.CodeFailedPrecondition, "an order above the cap")
	got, err := a.dm.GetAcquireReceipt(t.Context(), ask(&instancev1.GetAcquireReceiptRequest{IdempotencyKey: acquireKey}))
	if err != nil || got.Msg.State != "blocked" || got.Msg.Reason == "" || got.Msg.Instance != nil || a.Fake.CreateCalls != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestFailedReleaseIsNotCalledReleased(t *testing.T) {
	a := open(t)
	item := a.acquire()
	a.Fake.FailWith("end", provider.ErrFakeOffline)
	got, err := a.dm.DestroyInstance(t.Context(), ask(&instancev1.DestroyInstanceRequest{Id: item.Id, IdempotencyKey: releaseKey}))
	if err != nil || got.Msg.Receipt.State != instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS || got.Msg.Instance.State != instancev1.InstanceState_INSTANCE_STATE_ORPHANED {
		t.Fatalf("%v %v", got, err)
	}
}

func TestLaterEndForADeployment(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	a := open(t)
	item := a.acquire()
	until := item.ExpiresAt.AsTime().Add(24 * time.Hour)
	ask1 := &instancev1.RequestRenewalRequest{IdempotencyKey: renewKey, InstanceId: item.Id, RequestedUntil: timestamppb.New(until)}
	got, err := a.dm.RequestRenewal(t.Context(), ask(ask1))
	if err != nil {
		t.Fatal(err)
	}
	r := got.Msg.Receipt
	if r.State != instancev1.RenewalState_RENEWAL_STATE_RENEWED || r.Reason == "" || r.QuoteFingerprint == "" || r.SpendIdempotencyKey != acquireKey || !r.PriorExpiresAt.AsTime().Equal(item.ExpiresAt.AsTime()) {
		t.Fatalf("%v", r)
	}
	if again, err := a.dm.RequestRenewal(t.Context(), ask(ask1)); err != nil || again.Msg.Receipt.State != r.State {
		t.Fatalf("a second send: %v %v", again, err)
	}
	now, err := a.dm.GetInstance(t.Context(), ask(&instancev1.GetInstanceRequest{Id: item.Id}))
	if err != nil || !now.Msg.Instance.ExpiresAt.AsTime().Equal(until) {
		t.Fatalf("%v %v", now, err)
	}
	_, err = a.dm.RequestRenewal(t.Context(), ask(&instancev1.RequestRenewalRequest{IdempotencyKey: renewKey + "-2", InstanceId: item.Id, RequestedUntil: timestamppb.New(until)}))
	a.want(err, connect.CodeInvalidArgument, "an end that is not later")
}

func TestOnlyDeploymentManagersOwnTokenManages(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	a := open(t)
	item := a.acquire()
	for name, client := range map[string]instanceconnect.InstanceServiceClient{
		"nobody": a.as("nobody"), "a person": a.as("alice"), "another app": instanceconnect.NewInstanceServiceClient(a.site.Client, a.site.URL, bearer("other")),
		"a wider token": instanceconnect.NewInstanceServiceClient(a.site.Client, a.site.URL, bearer("wide")), "an unknown token": instanceconnect.NewInstanceServiceClient(a.site.Client, a.site.URL, bearer("made-up")),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := client.AcquireInstance(t.Context(), ask(staging())); err == nil {
				t.Error("took a server")
			}
			if got, err := client.GetInstance(t.Context(), ask(&instancev1.GetInstanceRequest{Id: item.Id})); err == nil {
				t.Errorf("read %v", got)
			}
			if _, err := client.DestroyInstance(t.Context(), ask(&instancev1.DestroyInstanceRequest{Id: item.Id, IdempotencyKey: releaseKey})); err == nil {
				t.Error("released it")
			}
		})
	}
	if a.Fake.CreateCalls != 1 || len(a.Fake.Charging()) == 0 {
		t.Fatal("something reached the provider")
	}
	unapproved := staging()
	unapproved.ProfileId = "anything/else"
	_, err := a.dm.AcquireInstance(t.Context(), ask(unapproved))
	a.want(err, connect.CodeFailedPrecondition, "a profile nobody approved")
}

func TestPersonsLocalMachine(t *testing.T) {
	a := open(t)
	ctx, alice := t.Context(), a.as("alice")
	order := &instancev1.RequestInstanceRequest{IdempotencyKey: "a local machine", Provider: "local", Region: "local", Size: "headless-linux", Image: "ubuntu", SshUser: "root", LifetimeSeconds: 600}
	got, err := alice.RequestInstance(ctx, ask(order))
	if err != nil {
		t.Fatal(err)
	}
	item := got.Msg.Instance
	if again, err := alice.RequestInstance(ctx, ask(order)); err != nil || again.Msg.Instance.Id != item.Id || a.Local.CreateCalls != 1 {
		t.Fatalf("%v %v", again, err)
	}
	_, err = a.as("bob").GetInstance(ctx, ask(&instancev1.GetInstanceRequest{Id: item.Id}))
	a.want(err, connect.CodeNotFound, "someone else's machine")
	if list, err := a.as("bob").ListInstances(ctx, ask(&instancev1.ListInstancesRequest{})); err != nil || len(list.Msg.Instances) != 0 {
		t.Fatalf("%v %v", list, err)
	}
	_, err = alice.SnapshotInstance(ctx, ask(&instancev1.SnapshotInstanceRequest{Id: item.Id, Name: "clean"}))
	a.want(err, connect.CodeUnimplemented, "a snapshot where there are none")

	seen, err := alice.GetInstance(ctx, ask(&instancev1.GetInstanceRequest{Id: item.Id}))
	if err != nil || seen.Msg.ReleaseReview == "" || seen.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("%v %v", seen, err)
	}
	_, err = alice.DestroyInstance(ctx, ask(&instancev1.DestroyInstanceRequest{Id: item.Id, IdempotencyKey: releaseKey, ReleaseReview: "of something else"}))
	a.want(err, connect.CodeFailedPrecondition, "a review of another state")
	end := &instancev1.DestroyInstanceRequest{Id: item.Id, IdempotencyKey: releaseKey, ReleaseReview: seen.Msg.ReleaseReview}
	for range 2 {
		gone, err := alice.DestroyInstance(ctx, ask(end))
		if err != nil || gone.Msg.Receipt.State != instancev1.ReleaseState_RELEASE_STATE_RELEASED {
			t.Fatalf("%v %v", gone, err)
		}
	}
	if len(a.Local.Charging()) != 0 {
		t.Fatal("it still runs")
	}
}

func TestOrdersThatAreNotForHere(t *testing.T) {
	a := open(t)
	base := func(edit func(*instancev1.RequestInstanceRequest)) *instancev1.RequestInstanceRequest {
		m := &instancev1.RequestInstanceRequest{IdempotencyKey: "a local machine", Provider: "local", Region: "local", Size: "headless-linux"}
		edit(m)
		return m
	}
	for name, tc := range map[string]struct {
		who  string
		m    *instancev1.RequestInstanceRequest
		code connect.Code
	}{
		"a cloud server, which is reviewed first": {"alice", base(func(m *instancev1.RequestInstanceRequest) { m.Provider, m.Region, m.Size = "fake", "eu", "small" }), connect.CodeFailedPrecondition},
		"no provider":       {"alice", base(func(m *instancev1.RequestInstanceRequest) { m.Provider = "" }), connect.CodeInvalidArgument},
		"for somebody else": {"alice", base(func(m *instancev1.RequestInstanceRequest) { m.RequestedBy = "bob" }), connect.CodePermissionDenied},
		"an agent":          {"agent", base(func(*instancev1.RequestInstanceRequest) {}), connect.CodePermissionDenied},
		"nobody":            {"nobody", base(func(*instancev1.RequestInstanceRequest) {}), connect.CodeUnauthenticated},
	} {
		_, err := a.as(tc.who).RequestInstance(t.Context(), ask(tc.m))
		if connect.CodeOf(err) != tc.code || err == nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if a.Fake.CreateCalls+a.Local.CreateCalls != 0 {
		t.Fatal("something was ordered")
	}
}

// Both digests are in other apps' records.
func TestDigestsOtherAppsHold(t *testing.T) {
	s := &service{profiles: map[string]profile{"web-console/staging": {Regions: []string{"nbg1"}, LifetimeSeconds: 86400}}}
	o, err := s.order(&instancev1.AcquireInstanceRequest{ProfileId: "web-console/staging", Region: "NBG1 "}, "deployment-manager")
	if err != nil || o.Digest != sha(`{"Profile":"web-console/staging","Region":"nbg1","LifetimeSeconds":86400}`) {
		t.Fatalf("%v %v", o, err)
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := quoteFingerprint(rental.SpendReceipt{Quote: rental.Quote{Key: "k", Provider: "p", OfferID: "o", Region: "r", Size: "s", Term: "monthly", Currency: "USD", ServerMinor: 5, IPv4Minor: 1, MonthlyMinor: 6, TaxBasis: "pre-tax", SourceURL: "u", SourceVersion: "v", ObservedAt: at, ExpiresAt: at, State: "approved", Fingerprint: "f"}, Cap: rental.Cap{Currency: "USD", MonthlyMinor: 709, TaxBasis: "pre-tax"}})
	want := sha(`{"spend_idempotency_key":"k","provider":"p","offer_id":"o","region":"r","size":"s","term":"monthly","currency":"USD","server_minor_per_month":5,"ipv4_minor_per_month":1,"total_minor_per_month":6,"tax_basis":"pre-tax","source_url":"u","source_version":"v","observed_at":"2026-12-01T00:00:00Z","quote_expires_at":"2026-12-01T00:00:00Z","quote_state":"approved","quote_reason":"","cap_currency":"USD","cap_monthly_minor":709,"cap_tax_basis":"pre-tax","admission_decision":"approved","admission_reason":"","price_provenance_fingerprint":"f"}`)
	if got != want {
		t.Fatal("the quote's fingerprint changed")
	}
}

func TestApprovedProfilesAreReadable(t *testing.T) {
	profiles, err := readProfiles()
	if err != nil || len(profiles) == 0 {
		t.Fatal(err)
	}
	for id, p := range profiles {
		if p.Provider == "" || p.Size == "" || len(p.Regions) == 0 || p.Image == "" || p.Deployment == "" || p.LifetimeSeconds <= 0 {
			t.Errorf("%s says too little: %+v", id, p)
		}
	}
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
