package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appconfig "compute-manager/internal/config"
	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	"golang.org/x/crypto/ssh"
	"google.golang.org/protobuf/types/known/durationpb"
)

// stored is a credential store that holds exactly these fields.
type stored struct {
	credentialclient.Client
	fields map[string]string
}

func (s stored) Resolve(_ context.Context, _, field string) (string, error) {
	if value := s.fields[field]; value != "" {
		return value, nil
	}
	return "", errors.New("not stored")
}

func (s stored) Status(_ context.Context, _, field string) (credentialclient.CredentialStatus, error) {
	return credentialclient.CredentialStatus{Configured: s.fields[field] != ""}, nil
}

// signedIn is the person at this computer, when a request says so.
type signedIn struct{}

func (signedIn) Source() identity.AuthSource { return identity.SourcePersonalLocal }
func (signedIn) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("X-Test-Person") == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourcePersonalLocal)
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "me", Source: identity.SourcePersonalLocal}, nil
}

// bridgeKey answers the one question a new server needs from Bridge.
type bridgeKey struct {
	onboardconnect.UnimplementedOnboardServiceHandler
	key ssh.PublicKey
}

func (b bridgeKey) GetOnboardingPublicKey(context.Context, *connect.Request[onboardv1.GetOnboardingPublicKeyRequest]) (*connect.Response[onboardv1.GetOnboardingPublicKeyResponse], error) {
	return connect.NewResponse(&onboardv1.GetOnboardingPublicKeyResponse{PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(b.key))), Fingerprint: ssh.FingerprintSHA256(b.key)}), nil
}

// StartOnboarding only ever answers whether a rented computer could be joined.
func (bridgeKey) StartOnboarding(_ context.Context, req *connect.Request[onboardv1.StartOnboardingRequest]) (*connect.Response[onboardv1.StartOnboardingResponse], error) {
	if req.Header().Get("X-Dry-Run") != "true" {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("no server to join here"))
	}
	return connect.NewResponse(&onboardv1.StartOnboardingResponse{DryRun: true}), nil
}

func person() connect.ClientOption { return header("X-Test-Person", "me") }

func header(name, value string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(name, value)
			return next(ctx, req)
		}
	}))
}

// running is the whole app, as main runs it, with a pretend provider that speaks
// the real wire format.
type running struct {
	*App
	cloud  *pretend.Cloud
	client *http.Client
	url    string
}

func run(t *testing.T, bridge http.Handler, who authn.Provider) *running {
	t.Helper()
	cloud, base, done := pretend.Serve("hetzner", nil)
	t.Cleanup(done)
	joins := httptest.NewServer(bridge)
	t.Cleanup(joins.Close)

	dir := t.TempDir()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(dir, "app.db"), tuning)
	if err != nil {
		t.Fatal(err)
	}
	db, err := openDB(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	paths := storage.Paths{DataDir: filepath.Join(dir, "data"), CacheDir: filepath.Join(dir, "cache"), StateDir: filepath.Join(dir, "state"), LogsDir: filepath.Join(dir, "logs"), ConfigDir: filepath.Join(dir, "config")}
	app, err := Build(t.Context(), &Host{
		Config: appconfig.Config{BridgeBaseURL: joins.URL, PretendProviders: map[string]string{"hetzner": base}, ReconcileInterval: time.Hour, ExpiryInterval: 100 * time.Millisecond, MonthlySpendCapMinor: 709},
		DB:     db, Files: filerouting.New(paths), Paths: paths, Source: dir,
		Credentials: stored{fields: map[string]string{"hetzner-api-token": pretend.FullKey, "hetzner-look-token": pretend.LookKey}},
		Auth:        authn.Config{Providers: []authn.Provider{who}},
		Owner:       func(context.Context) (string, error) { return "Bearer owner", nil },
		Resolve:     func(_ context.Context, app string) (string, error) { return "", errors.New(app + " is not running") },
	})
	if err != nil {
		t.Fatal(err)
	}
	app.Start(context.Background())
	t.Cleanup(func() {
		if err := app.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	site := httptest.NewServer(app.Handler())
	t.Cleanup(site.Close)
	return &running{app, cloud, site.Client(), site.URL}
}

func TestRentsAndEndsThroughTheWholeApp(t *testing.T) { // [REQ:COMPUTEM-P0-011]
	bridge := http.NewServeMux()
	bridge.Handle(onboardconnect.NewOnboardServiceHandler(bridgeKey{key: newPublicKey(t)}))
	app := run(t, bridge, signedIn{})
	cloud := app.cloud
	accounts := accountsconnect.NewAccountsServiceClient(app.client, app.url, person())
	rentals := rentalconnect.NewRentalServiceClient(app.client, app.url, person())
	looking := rentalconnect.NewRentalServiceClient(app.client, app.url)

	if _, err := accounts.Connect(t.Context(), connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: "hetzner", Permission: accountsv1.Permission_PERMISSION_RENT})); err != nil {
		t.Fatal(err)
	}
	offers, err := looking.ListOffers(t.Context(), connect.NewRequest(&rentalv1.ListOffersRequest{Duration: durationpb.New(2 * time.Hour)}))
	if err != nil || len(offers.Msg.GetOffers()) == 0 {
		t.Fatalf("%v %v", offers, err)
	}
	rent := &rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: offers.Msg.GetOffers()[0].GetId(), Name: "Harbor", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(2 * time.Hour)}}}}
	review := func(client rentalconnect.RentalServiceClient, change *rentalv1.Change) *rentalv1.Review {
		t.Helper()
		seen, err := client.ReviewChange(t.Context(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
		if err != nil {
			t.Fatal(err)
		}
		return seen.Msg.GetReview()
	}
	apply := func(change *rentalv1.Change) *rentalv1.Operation {
		t.Helper()
		seen := review(rentals, change)
		done, err := rentals.ApplyChange(t.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: seen.GetDigest(), IdempotencyKey: uuid.NewString()}))
		if err != nil {
			t.Fatalf("%v (%v %s)", err, seen.GetGate(), seen.GetGateReason())
		}
		return done.Msg.GetOperation()
	}
	if seen := review(looking, rent); seen.GetGate() != rentalv1.Gate_GATE_NO_LIMIT_SET {
		t.Fatalf("without a limit the review says %v %q", seen.GetGate(), seen.GetGateReason())
	}
	if _, err := accounts.SetLimit(t.Context(), connect.NewRequest(&accountsv1.SetLimitRequest{Monthly: &sharedv1.Money{Currency: "EUR", Micros: 50_000_000}})); err != nil {
		t.Fatal(err)
	}
	if _, err := looking.ApplyChange(t.Context(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: review(looking, rent).GetDigest(), IdempotencyKey: "unsigned"})); connect.CodeOf(err) != connect.CodePermissionDenied && connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("someone who is not signed in rented: %v", err)
	}

	id := apply(rent).GetComputerId()
	eventually(t, "the server is on", func() bool { return len(cloud.Machines()) == 1 })
	instances := instanceconnect.NewInstanceServiceClient(app.client, app.url, person())
	if seen, err := instances.GetInstance(t.Context(), connect.NewRequest(&instancev1.GetInstanceRequest{Id: strings.TrimPrefix(id, "rental:")})); err != nil || seen.Msg.GetInstance().GetRemainingSeconds() <= 0 || seen.Msg.GetInstance().GetCores() == 0 {
		t.Fatalf("other apps read %v %v", seen, err)
	}
	end := &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}}
	eventually(t, "it can be ended", func() bool { return review(rentals, end).GetGate() == rentalv1.Gate_GATE_UNSPECIFIED })
	apply(end)

	var receipt *rentalv1.Receipt
	eventually(t, "there is a receipt", func() bool {
		ended, err := looking.ListEnded(t.Context(), connect.NewRequest(&rentalv1.ListEndedRequest{}))
		if err != nil || len(ended.Msg.GetReceipts()) != 1 {
			return false
		}
		receipt = ended.Msg.GetReceipts()[0]
		return true
	})
	if !receipt.GetReallyGone() || receipt.GetEndedBy() != "person" || receipt.GetCost().GetMicros() <= 0 || len(cloud.Machines()) != 0 || len(cloud.Addresses()) != 0 {
		t.Fatalf("%v, still there: %v %v", receipt, cloud.Machines(), cloud.Addresses())
	}
	happened := activityconnect.NewActivityServiceClient(app.client, app.url, person())
	eventually(t, "both are written down once", func() bool {
		list, err := happened.ListActivity(t.Context(), connect.NewRequest(&activityv1.ListActivityRequest{}))
		kinds := map[string]int{}
		for _, e := range list.Msg.GetHappened() {
			kinds[e.GetKind()]++
		}
		return err == nil && kinds["rented"] == 1 && kinds["ended"] == 1
	})
}

func eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		if holds() {
			return
		}
	}
	t.Fatalf("it never came to this: %s", what)
}
