package atlas

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestSimulationReplay(t *testing.T) {
	const raw = `{"id":"lab","revision":2,"mode":"reservation","actor":"operator","operation":"reserve","owner":"provider","item":"seat","rule":"one debit","guard":true,"deduplicate":true,"required":"requestId:string, units:number","provided":"units:number,requestId:string","payload":"{\"requestId\":\"a\",\"units\":1}","capacity":2}`
	if err := validateContract(json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	var c simulationContract
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	expect := func(fault, want string) {
		t.Helper()
		got, err := c.replay(fault)
		if got != want || err != nil {
			t.Fatalf("%s: got %s, %v, want %s", fault, got, err, want)
		}
	}
	expect("normal", "Passed")
	expect("missing", "Held")
	expect("outage", "Held")
	expect("duplicate", "Passed")
	*c.Deduplicate = false
	expect("duplicate", "Counterexample")
	expect("lost", "Counterexample")
	*c.Capacity = 1
	expect("lost", "Passed")
	*c.Capacity = 0
	expect("normal", "Held")
	*c.Capacity = 2
	*c.Guard = false
	expect("missing", "Counterexample")
	for _, mode := range []string{"review", "handoff"} {
		c.Mode = mode
		expect("normal", "Passed")
		expect("missing", "Counterexample")
		expect("duplicate", "Counterexample")
	}
	c.Mode = "reservation"
	c.Provided = "requestId:string,units:boolean"
	if _, err := c.replay("normal"); err == nil {
		t.Fatal("accepted incompatible provider fields")
	}
	c.Provided = c.Required
	for _, invalid := range []string{`{}`, `{"requestId":"","units":1}`, `{"requestId":"a","units":0.5}`} {
		c.Payload = invalid
		if _, err := c.replay("normal"); err == nil {
			t.Fatal("accepted invalid reservation", invalid)
		}
	}
}

func TestSimulationRejectsFalseClaims(t *testing.T) {
	bypass, dedupe, capacity := false, true, 2
	contract := simulationContract{
		ID: "test", Revision: 3, Actor: "Instructor", Operation: "Transfer",
		Item: "Seat", Rule: "Hold if missing", Mode: "handoff", Capacity: &capacity,
		Guard: &bypass, Deduplicate: &dedupe,
	}
	run := simulationRun{
		Contract: contract, ID: "test", Revision: 3, Subject: "context", At: time.Now(),
		Fault: "missing", Result: "Counterexample",
	}
	check := func(entry simulationRun, wantValid bool) {
		t.Helper()
		body, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateSimulation(body); (err == nil) != wantValid {
			t.Fatalf("valid=%v, got %v for %s", wantValid, err, body)
		}
	}
	check(run, true)
	claim := run
	claim.Result = "Passed"
	check(claim, false)
	run.Previous = &claim
	check(run, false)
	run.Previous = nil
	run.Revision++
	check(run, false)
}

// The real transaction boundary must reject a false result together with
// the sketch edit, leaving its world revision available for a corrected run.
func TestSimulationAndContractCommitTogether(t *testing.T) {
	service, _ := fixture(t)
	ctx := t.Context()
	if err := service.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	id := "turn-queue"
	guard, retry, capacity := false, true, 2
	c := simulationContract{
		ID: id, Revision: 1, Mode: "handoff", Operation: "Transfer", Actor: "Instructor",
		Item: "Seat 04", Rule: "Hold if missing", Guard: &guard, Deduplicate: &retry, Capacity: &capacity,
	}
	encoded, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	next := func(key, result string) error {
		t.Helper()
		r := simulationRun{ID: id, Revision: c.Revision, Contract: c, Subject: "learning", At: time.Now(), Fault: "missing", Result: result}
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		_, err = service.CommitWorld(ctx, mutation("learning", 1, key,
			edit("contract", id, string(encoded)), edit("simulation", id, string(body))))
		return err
	}
	if err := next("false-claim", "Passed"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected the UI claim to be replayed and rejected, got %v", err)
	}
	if err := next("corrected", "Counterexample"); err != nil {
		t.Fatalf("could not commit the actual outcome on the same revision: %v", err)
	}
}
