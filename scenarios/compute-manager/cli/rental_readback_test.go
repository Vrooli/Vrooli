package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const argsEnv = "CM_TEST_ARGS"

// TestMain lets this binary play the command line in a process of its own, so
// that no command can find a real session.
func TestMain(m *testing.M) {
	raw := os.Getenv(argsEnv)
	if raw == "" {
		os.Exit(m.Run())
	}
	var args []string
	app, err := NewApp()
	if err = errors.Join(err, json.Unmarshal([]byte(raw), &args)); err == nil {
		err = app.Run(args)
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

type cli struct {
	*testing.T
	base string
}

func (c cli) run(args ...string) (string, error) {
	c.Helper()
	raw, err := json.Marshal(append([]string{"--api-base", c.base}, args...))
	if err != nil {
		c.Fatal(err)
	}
	command := exec.Command(os.Args[0])
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "COMPUTE_MANAGER_API_TOKEN=local-fixture", "HOME=" + c.TempDir(), argsEnv + "=" + string(raw)}
	output, err := command.Output()
	return string(output), err
}

func (c cli) says(args []string, want ...string) string {
	c.Helper()
	output, err := c.run(args...)
	if err != nil {
		c.Fatalf("%v: %v %s", args, err, output)
	}
	for _, text := range want {
		if !strings.Contains(output, text) {
			c.Fatalf("%v does not say %q: %s", args, text, output)
		}
	}
	return output
}

func (c cli) refuses(args ...string) {
	c.Helper()
	if output, err := c.run(args...); err == nil {
		c.Fatalf("%v was accepted: %s", args, output)
	}
}

// serve runs one service as the API does, for a caller who is signed in.
func serve(path string, handler http.Handler) func(*testing.T) cli {
	return func(t *testing.T) cli {
		t.Helper()
		mux := http.NewServeMux()
		mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"status":"healthy"}`)
		})
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer local-fixture" {
				http.Error(w, "session required", http.StatusUnauthorized)
				return
			}
			handler.ServeHTTP(w, r)
		})
		server := httptest.NewServer(mux)
		t.Cleanup(server.Close)
		return cli{t, server.URL}
	}
}

// rentals remembers what it was asked, and refuses a digest it never gave.
type rentals struct {
	rentalconnect.UnimplementedRentalServiceHandler
	reviewed []*rentalv1.Change
	applied  []*rentalv1.ApplyChangeRequest
	gate     rentalv1.Gate
}

var soon = timestamppb.New(time.Date(2100, 1, 2, 15, 0, 0, 0, time.UTC))

func usd(cents int64) *sharedv1.Money {
	return &sharedv1.Money{Currency: "USD", Micros: cents * 10_000}
}

func (r *rentals) ReviewChange(_ context.Context, req *connect.Request[rentalv1.ReviewChangeRequest]) (*connect.Response[rentalv1.ReviewChangeResponse], error) {
	r.reviewed = append(r.reviewed, req.Msg.GetChange())
	return connect.NewResponse(&rentalv1.ReviewChangeResponse{Review: &rentalv1.Review{
		Digest: "digest-1", Change: req.Msg.GetChange(), About: usd(120), AtMost: usd(150), EndsAt: soon, LatestEndAt: soon, ExpiresAt: soon, Gate: r.gate, GateReason: gateReason(r.gate),
		Consequences: []*rentalv1.Consequence{{Kind: "only_while_on"}},
		Files: &computersv1.FilesPlan{
			What: "copy", Folders: []string{"~/Files"}, LeftOut: []string{"databases", "system"}, Place: "Tower", StartsAt: soon, RiskDetail: "It is slow.", EnoughUntil: soon,
			WhileOff: &computersv1.FilesWhileOff{Where: "lost", Reason: "Harbor is full"},
		},
		Limit: &rentalv1.LimitCheck{Limit: usd(5000), Due: usd(1000), Adds: usd(150)},
	}}), nil
}

func gateReason(g rentalv1.Gate) string {
	if g == rentalv1.Gate_GATE_UNSPECIFIED {
		return ""
	}
	return "Because of the gate."
}

func (r *rentals) ApplyChange(_ context.Context, req *connect.Request[rentalv1.ApplyChangeRequest]) (*connect.Response[rentalv1.ApplyChangeResponse], error) {
	if req.Msg.GetDigest() != "digest-1" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("look again"))
	}
	r.applied = append(r.applied, req.Msg)
	return connect.NewResponse(&rentalv1.ApplyChangeResponse{Operation: &rentalv1.Operation{Id: "op-1", ComputerId: "rental:7", Change: r.reviewed[len(r.reviewed)-1], State: rentalv1.OperationState_OPERATION_STATE_WORKING}}), nil
}

func (r *rentals) GetReceipt(_ context.Context, req *connect.Request[rentalv1.GetReceiptRequest]) (*connect.Response[rentalv1.GetReceiptResponse], error) {
	return connect.NewResponse(&rentalv1.GetReceiptResponse{Receipt: &rentalv1.Receipt{
		RentalId: req.Msg.GetRentalId(), ComputerName: "Harbor", ProviderName: "One", StartedAt: soon, EndedAt: soon, EndedBy: "end_time", Cost: usd(99), Basis: sharedv1.Basis_BASIS_OUR_COUNT,
		Gone:  []*rentalv1.GoneFact{{Kind: "server", ProviderResourceId: "s-1", ConfirmedGoneAt: soon, ConfirmedBy: "watcher"}, {Kind: "disk", ProviderResourceId: "d-1"}},
		Files: &rentalv1.FilesFact{State: "copied", Place: "Tower", Folders: []string{"~/Files"}, LeftOut: []string{"databases"}, Disks: []*rentalv1.DiskLeft{{Kind: "disk", Id: "disk-9", Name: "Photos", Monthly: usd(440)}}},
	}}), nil
}

var applyCommand = regexp.MustCompile(`compute-manager (rental apply \S+ --key \S+)`)

func TestAChangeIsShownBeforeItHappens(t *testing.T) {
	r := &rentals{}
	c := serve(rentalconnect.NewRentalServiceHandler(r))(t)
	shown := c.says([]string{"rental", "rent", "one/eu/small", "--for", "2h", "--name", "Harbor"}, "Nothing has changed yet", "about 1.20 USD, at most 1.50 USD", "10.00 USD of 50.00 USD", "while this computer is on",
		"Keeps a copy of ~/Files on Tower", "Not in the copy: databases, system folders", "It is slow.", "is long enough", "If this computer is off then, its files are lost: Harbor is full")
	if len(r.applied) != 0 {
		t.Fatal("looking at a price rented something")
	}
	if rent := r.reviewed[0].GetRent(); rent.GetOfferId() != "one/eu/small" || rent.GetName() != "Harbor" || rent.GetDuration().AsDuration() != 2*time.Hour {
		t.Fatalf("asked for %v", rent)
	}
	next := applyCommand.FindStringSubmatch(shown)
	if next == nil {
		t.Fatalf("no command to go on with: %s", shown)
	}
	c.says(strings.Fields(next[1]), "op-1", "working")
	if len(r.applied) != 1 || r.applied[0].GetIdempotencyKey() == "" {
		t.Fatalf("applied %v", r.applied)
	}
	again := applyCommand.FindStringSubmatch(c.says([]string{"rental", "end", "7"}))
	if again == nil || again[1] == next[1] {
		t.Fatal("two changes share a key, so the second one would be taken for the first")
	}
}

func TestARefusedChangeOffersNoWayToDoIt(t *testing.T) {
	r := &rentals{gate: rentalv1.Gate_GATE_OVER_LIMIT}
	c := serve(rentalconnect.NewRentalServiceHandler(r))(t)
	if shown := c.says([]string{"rental", "keep", "rental:7"}, "Because of the gate."); applyCommand.MatchString(shown) {
		t.Fatalf("offers to go on: %s", shown)
	}
	r.gate = rentalv1.Gate_GATE_AGENT_MUST_ASK
	if shown := c.says([]string{"rental", "keep", "rental:7"}, "To ask a person"); !applyCommand.MatchString(shown) {
		t.Fatalf("an agent cannot ask: %s", shown)
	}
}

func TestEveryChangeAsksForExactlyThat(t *testing.T) {
	r := &rentals{}
	c := serve(rentalconnect.NewRentalServiceHandler(r))(t)
	for _, one := range []struct {
		args []string
		want string
	}{
		{[]string{"rent", "o", "--task", "a", "--task", "b", "--expected", "4h", "--at-most", "1d"}, `{"rent":{"offerId":"o","forTasks":{"taskIds":["a","b"],"expected":"14400s","atMost":"86400s"}}}`},
		{[]string{"rent", "o", "--keep"}, `{"rent":{"offerId":"o","keep":true}}`},
		{[]string{"change-end", "7", "--until", "2100-01-02T15:00:00Z"}, `{"computerId":"rental:7","changeEnd":{"endsAt":"2100-01-02T15:00:00Z"}}`},
		{[]string{"change-end", "7", "--no-copy"}, `{"computerId":"rental:7","changeEnd":{"copyFiles":false}}`},
		{[]string{"rent", "o", "--for", "1h", "--no-copy"}, `{"rent":{"offerId":"o","duration":"3600s","copyFiles":false}}`},
		{[]string{"keep", "rental:7"}, `{"computerId":"rental:7","keep":{}}`},
		{[]string{"end", "7", "--copy-files"}, `{"computerId":"rental:7","endNow":{"copyFiles":true}}`},
		{[]string{"end-after-tasks", "7", "--park"}, `{"computerId":"rental:7","endAfterTasks":{"park":true}}`},
		{[]string{"stay", "7"}, `{"computerId":"rental:7","stay":{}}`},
		{[]string{"park", "7"}, `{"computerId":"rental:7","park":{}}`},
		{[]string{"bring-back", "7", "--for", "3h"}, `{"computerId":"rental:7","bringBack":{"duration":"10800s"}}`},
		{[]string{"move", "7", "one/eu/tiny"}, `{"computerId":"rental:7","moveToSmaller":{"offerId":"one/eu/tiny"}}`},
		{[]string{"rent", "o", "--task", "a", "--expected", "1h", "--start", "2100-01-02T03:00:00Z", "--round", "2100-01-03T03:00:00Z"}, `{"rent":{"offerId":"o","forTasks":{"taskIds":["a"],"expected":"3600s","repeats":true},"startAt":"2100-01-02T03:00:00Z","rounds":["2100-01-03T03:00:00Z"]}}`},
		{[]string{"change-rounds", "op-1", "--add", "2100-01-04T03:00:00Z", "--leave-out", "2100-01-03T03:00:00Z"}, `{"changeRounds":{"approvalId":"op-1","add":["2100-01-04T03:00:00Z"],"leaveOut":["2100-01-03T03:00:00Z"]}}`},
		{[]string{"change-rounds", "op-1", "--leave-out-rest"}, `{"changeRounds":{"approvalId":"op-1","leaveOutRest":true}}`},
		{[]string{"delete-leftover", "one/disk/3"}, `{"deleteLeftover":{"leftoverId":"one/disk/3"}}`},
	} {
		c.says(append([]string{"rental"}, one.args...))
		raw, err := protojson.Marshal(r.reviewed[len(r.reviewed)-1])
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.ReplaceAll(string(raw), " ", ""); got != one.want {
			t.Errorf("%v asked for %s, want %s", one.args, got, one.want)
		}
	}
	asked := len(r.reviewed)
	for _, args := range [][]string{
		{"rent", "o"}, {"rent", "o", "--for", "2h", "--keep"}, {"rent", "o", "--for", "0h"}, {"rent", "o", "--for", ""}, {"rent", "o", "--for", "2h", "--at-most", "3h"},
		{"change-end", "7"}, {"change-end", "7", "--until", ""}, {"change-end", "7", "--copy-files", "--no-copy"}, {"change-end", "7", "--until", "tomorrow"}, {"change-end", "7", "--until", "0001-01-01T00:00:00Z"},
		{"bring-back", "7"}, {"change-rounds", "op-1"}, {"change-rounds", "op-1", "--add", "tomorrow"}, {"apply", "digest-1"},
	} {
		c.refuses(append([]string{"rental"}, args...)...)
	}
	if len(r.reviewed) != asked || len(r.applied) != 0 {
		t.Fatal("an unclear request reached the API")
	}
}

func TestAReceiptNeverSaysGoneTooEarly(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	c := serve(rentalconnect.NewRentalServiceHandler(&rentals{}))(t)
	c.says([]string{"rental", "receipt", "rental:7"}, "0.99 USD (our count)", "Not everything is confirmed gone", "confirmed by watcher", "disk d-1 · not confirmed gone",
		"Files copied Tower, from ~/Files", "Never copied: databases", "cannot be copied yet: Photos (")
	raw := c.says([]string{"rental", "receipt", "7", "--json"})
	var response rentalv1.GetReceiptResponse
	if err := protojson.Unmarshal([]byte(raw), &response); err != nil || response.GetReceipt().GetRentalId() != "7" || len(response.GetReceipt().GetGone()) != 2 {
		t.Fatalf("%s: %v", raw, err)
	}
}

type instances struct {
	instanceconnect.UnimplementedInstanceServiceHandler
	ended int
}

const releaseKey = "release-fixture-1234"

func (instances) GetInstance(_ context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	return connect.NewResponse(&instancev1.GetInstanceResponse{
		Instance:       &instancev1.Instance{Id: req.Msg.Id, Tenant: "owner", Provider: "one", ProviderInstanceId: "target", State: instancev1.InstanceState_INSTANCE_STATE_UNKNOWN},
		ReleaseReceipt: &instancev1.ReleaseReceipt{IdempotencyKey: "expiry-vm-7", Owner: "owner", Provider: "one", ProviderInstanceId: "target", Action: "expire", InstanceId: req.Msg.Id, State: instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS},
	}), nil
}

func (s *instances) DestroyInstance(_ context.Context, req *connect.Request[instancev1.DestroyInstanceRequest]) (*connect.Response[instancev1.DestroyInstanceResponse], error) {
	s.ended++
	return connect.NewResponse(&instancev1.DestroyInstanceResponse{
		Instance: &instancev1.Instance{Id: req.Msg.Id, Tenant: "owner", Provider: "one", State: instancev1.InstanceState_INSTANCE_STATE_UNKNOWN},
		Receipt:  &instancev1.ReleaseReceipt{InstanceId: req.Msg.Id, Owner: "owner", Provider: "one", IdempotencyKey: req.Msg.IdempotencyKey, Action: "release", State: instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS},
	}), nil
}

func (instances) GetSpendReceipt(_ context.Context, req *connect.Request[instancev1.GetSpendReceiptRequest]) (*connect.Response[instancev1.GetSpendReceiptResponse], error) {
	return connect.NewResponse(&instancev1.GetSpendReceiptResponse{Receipt: &instancev1.SpendReceipt{IdempotencyKey: req.Msg.IdempotencyKey, Provider: "one", RequestState: "fulfilled", InstanceId: "vm-7", QuoteState: "approved", Currency: "EUR", TotalMinorPerMonth: 449, SourceVersion: "v1", ObservedAt: soon}}), nil
}

func TestInstanceCommandsNeverCallAnUnconfirmedEndDone(t *testing.T) {
	served := &instances{}
	c := serve(instanceconnect.NewInstanceServiceHandler(served))(t)
	c.says([]string{"instance", "get", "vm-7"}, "expiry-vm-7", "charges may continue")
	c.says([]string{"instance", "spend-receipt", "review-fixture-123"}, "EUR 4.49", "fulfilled", "vm-7")
	c.refuses("instance", "destroy", "vm-7", "--idempotency-key", releaseKey, "--confirm-id", "vm-8")
	c.refuses("instance", "destroy", "vm-7", "--confirm-id", "vm-7")
	c.refuses("instance", "destroy", "vm-7", "--idempotency-key", releaseKey)
	if served.ended != 0 {
		t.Fatal("ended without a full confirmation")
	}
	c.says([]string{"instance", "destroy", "vm-7", "--idempotency-key", releaseKey, "--confirm-id", "vm-7"}, "ambiguous", "charges may continue", releaseKey)
	if served.ended != 1 {
		t.Fatalf("ended %d times", served.ended)
	}
}
