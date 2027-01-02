package schedule

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

type fakeCapacityLease struct {
	mu         sync.Mutex
	released   bool
	heartbeats int
}

func (l *fakeCapacityLease) Release(context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = true
	return nil
}

func (l *fakeCapacityLease) Heartbeat(context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heartbeats++
	return nil
}

// fakeStartBroker records Broker.Start calls and answers with a fixed start.
type fakeStartBroker struct {
	mu     sync.Mutex
	calls  []startCall
	answer capacity.Start
	err    error
	lease  *fakeCapacityLease
}

type startCall struct {
	work  capacity.Deferred
	admit bool
}

func (b *fakeStartBroker) Start(_ context.Context, work capacity.Deferred, admit bool) (capacity.RenewableLease, capacity.Start, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, startCall{work: work, admit: admit})
	if b.err != nil {
		return nil, capacity.Start{}, b.err
	}
	if !b.answer.Run || !admit {
		return nil, b.answer, nil
	}
	return b.lease, b.answer, nil
}

func TestBrokerAdmissionAsksTheStartRule(t *testing.T) {
	broker := &fakeStartBroker{answer: capacity.Start{Run: true}, lease: &fakeCapacityLease{}}
	admission, err := NewBrokerAdmission(broker, "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := testEpoch.Add(6 * time.Hour)
	lease, start, err := admission.Start(context.Background(), StartRequest{
		JobIDs: []string{"job-1"}, Kind: KindCommand, Owner: "model-forge", Tier: TierBatch,
		Demand: capacity.Demand{RAMBytes: 16 << 30, CPUMilli: 2000, VRAMBytes: 9 << 30},
		Run:    45 * time.Minute, NotBefore: testEpoch, Deadline: &deadline, NoReclaim: true,
	})
	if err != nil || !start.Run || lease == nil {
		t.Fatalf("start = %+v lease = %v err = %v, want a started lease", start, lease, err)
	}
	call := broker.calls[0]
	if !call.admit {
		t.Fatal("work that does not admit itself must be asked with admit")
	}
	want := capacity.Deferred{
		Work: capacity.Work{OwnerID: "deferred:model-forge:job-1", Tier: "batch",
			Demand: capacity.Demand{RAMBytes: 16 << 30, CPUMilli: 2000, VRAMBytes: 9 << 30}, NoReclaim: true},
		Run: 45 * time.Minute, NotBefore: testEpoch, Deadline: deadline,
	}
	if !reflect.DeepEqual(call.work, want) {
		t.Fatalf("deferred = %+v\nwant       %+v", call.work, want)
	}
}

func TestBrokerAdmissionSelfAdmittingWorkAsksWithoutAdmit(t *testing.T) {
	broker := &fakeStartBroker{answer: capacity.Start{Run: true}, lease: &fakeCapacityLease{}}
	admission, _ := NewBrokerAdmission(broker, "deferred")
	lease, start, err := admission.Start(context.Background(), StartRequest{
		JobIDs: []string{"job-1"}, Owner: "model-forge", Tier: TierBatch, SelfAdmits: true,
		Demand: capacity.Demand{VRAMBytes: 9 << 30},
	})
	if err != nil || !start.Run {
		t.Fatalf("start = %+v err = %v", start, err)
	}
	if lease != nil {
		t.Fatalf("self-admitting work got a lease %v; the queue must hold no claims for it", lease)
	}
	if broker.calls[0].admit {
		t.Fatal("self-admitting work was asked with admit=true")
	}
}

func TestBrokerAdmissionPassesHoldsAndErrors(t *testing.T) {
	broker := &fakeStartBroker{answer: hold("busyAhead", "other work is expected to need vram during the run")}
	admission, _ := NewBrokerAdmission(broker, "")
	lease, start, err := admission.Start(context.Background(), StartRequest{JobIDs: []string{"a"}, Owner: "o", Tier: TierBatch})
	if err != nil || lease != nil || start.Run || start.Hold != "busyAhead" {
		t.Fatalf("lease = %v start = %+v err = %v, want the hold verbatim", lease, start, err)
	}
	broker.err = errors.New("ledger locked")
	if _, _, err := admission.Start(context.Background(), StartRequest{JobIDs: []string{"a"}, Owner: "o"}); err == nil {
		t.Fatal("a broker error was swallowed")
	}
}

func TestNewBrokerAdmissionRequiresBroker(t *testing.T) {
	if _, err := NewBrokerAdmission(nil, "x"); err == nil {
		t.Fatal("nil broker accepted")
	}
}

// The scheduler asks the real adapter once per batch with the batch's
// aggregate demand and run time, and renews and releases the lease it gets.
func TestSchedulerStartsThroughBrokerAdmission(t *testing.T) {
	broker := &fakeStartBroker{answer: capacity.Start{Run: true}, lease: &fakeCapacityLease{}}
	admission, _ := NewBrokerAdmission(broker, "")
	h := newHarness(t, harnessOptions{Admission: admission, Executor: &fakeExecutor{}})
	h.submit(t,
		jobSpec("a", "embed", "owner", func(j *Job) { j.Demand.RAMBytes = 1 << 30; j.Estimate.Seconds = 30 }),
		jobSpec("b", "embed", "owner", func(j *Job) { j.Demand.RAMBytes = 2 << 30; j.Estimate.Seconds = 60 }),
	)
	result := h.mustTick(t)
	if result.Ran != 2 {
		t.Fatalf("ran = %d (%+v), want 2", result.Ran, result)
	}
	if len(broker.calls) != 1 {
		t.Fatalf("start calls = %d, want one per batch", len(broker.calls))
	}
	work := broker.calls[0].work
	if work.Demand.RAMBytes != 2<<30 || work.Run != 90*time.Second || work.Tier != "batch" {
		t.Fatalf("deferred = %+v, want the largest demand and the summed run time", work)
	}
	if !broker.lease.released {
		t.Fatal("the batch's claims were not released")
	}
}
