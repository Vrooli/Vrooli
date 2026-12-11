package kernel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The tests replay tools/capacity-model/vectors.json: every case the Lean model
// evaluated, with the model's own answer. The kernel has no other behaviour to
// test; a rule that differs from the model fails here.

type wireAmount struct {
	Pool   Pool  `json:"pool"`
	Amount int64 `json:"amount"`
}

type wireDemand []wireAmount

func (w wireDemand) demand() Demand {
	d := Demand{}
	for _, a := range w {
		d[a.Pool] += a.Amount
	}
	return d
}

type wireLease struct {
	ID        string     `json:"id"`
	Tier      string     `json:"tier"`
	Held      wireDemand `json:"held"`
	Floor     wireDemand `json:"floor"`
	Seen      wireDemand `json:"seen"`
	Deadline  int64      `json:"deadline"`
	Released  bool       `json:"released"`
	Active    bool       `json:"active"`
	IdleSince int64      `json:"idleSince"`
	Grace     int64      `json:"grace"`
	Yields    bool       `json:"yields"`
	Pinned    bool       `json:"pinned"`
}

func (w wireLease) lease(t *testing.T) Lease {
	return Lease{ID: w.ID, Tier: tier(t, w.Tier), Held: w.Held.demand(), Floor: w.Floor.demand(), Seen: w.Seen.demand(),
		Deadline: at(w.Deadline), Released: w.Released, Active: w.Active, IdleSince: at(w.IdleSince),
		Grace: seconds(w.Grace), Yields: w.Yields, Pinned: w.Pinned}
}

type wirePool struct {
	Pool      Pool   `json:"pool"`
	Total     int64  `json:"total"`
	Reserve   int64  `json:"reserve"`
	Observed  *int64 `json:"observed"`
	Pressured bool   `json:"pressured"`
}

type wireRequest struct {
	Tier      string       `json:"tier"`
	Rungs     []wireDemand `json:"rungs"`
	NoReclaim bool         `json:"noReclaim"`
}

type wireJob struct {
	Tier      string     `json:"tier"`
	Demand    wireDemand `json:"demand"`
	Seconds   int64      `json:"seconds"`
	NotBefore int64      `json:"notBefore"`
	Deadline  *int64     `json:"deadline"`
	NoReclaim bool       `json:"noReclaim"`
}

type wireSample struct {
	Time int64 `json:"time"`
	Used int64 `json:"used"`
	Soft int64 `json:"soft"`
}

type vectors struct {
	Now       int64             `json:"now"`
	Hosts     [][]wirePool      `json:"hosts"`
	Ledgers   [][]wireLease     `json:"ledgers"`
	Requests  []wireRequest     `json:"requests"`
	Jobs      []wireJob         `json:"jobs"`
	Forecasts []wireDemand      `json:"forecasts"`
	Samples   []wireSample      `json:"samples"`
	Decide    [][]any           `json:"decide"`
	Start     [][]any           `json:"start"`
	Renew     []json.RawMessage `json:"renew"`
	Sized     []json.RawMessage `json:"sized"`
	Slot      []json.RawMessage `json:"slot"`
	Expect    []json.RawMessage `json:"expect"`
}

func at(unix int64) time.Time       { return time.Unix(unix, 0).UTC() }
func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }

func tier(t *testing.T, name string) Tier {
	t.Helper()
	got, ok := ParseTier(name)
	if !ok {
		t.Fatalf("unknown tier %q in vectors", name)
	}
	return got
}

func load(t *testing.T) vectors {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "tools", "capacity-model", "vectors.json"))
	if err != nil {
		t.Fatalf("read model vectors: %v", err)
	}
	var v vectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("parse model vectors: %v", err)
	}
	if len(v.Decide) == 0 || len(v.Start) == 0 || len(v.Sized) == 0 || len(v.Expect) == 0 || len(v.Renew) == 0 || len(v.Slot) == 0 {
		t.Fatalf("model vectors are missing a table")
	}
	return v
}

func (v vectors) host(i int) Host {
	h := Host{}
	for _, p := range v.Hosts[i] {
		state := PoolState{Total: p.Total, Reserve: p.Reserve, Pressured: p.Pressured}
		if p.Observed != nil {
			state.Observed, state.Sensed = *p.Observed, true
		}
		h[p.Pool] = state
	}
	return h
}

func (v vectors) ledger(t *testing.T, i int) []Lease {
	out := make([]Lease, len(v.Ledgers[i]))
	for j, l := range v.Ledgers[i] {
		out[j] = l.lease(t)
	}
	return out
}

func verdictText(v Verdict) string {
	switch v.Kind {
	case Grant:
		return "grant:" + itoa(v.Rung) + ":" + strings.Join(v.Reclaim, ",")
	case Queue:
		return "queue"
	default:
		return "deny:" + string(v.Why)
	}
}

func itoa(n int) string {
	data, _ := json.Marshal(n)
	return string(data)
}

func index(t *testing.T, cell any) int {
	t.Helper()
	number, ok := cell.(float64)
	if !ok {
		t.Fatalf("vector cell %v is not an index", cell)
	}
	return int(number)
}

func TestDecideMatchesModel(t *testing.T) {
	v := load(t)
	now := at(v.Now)
	for _, row := range v.Decide {
		floor, host, ledger, request, want := tier(t, row[0].(string)), index(t, row[1]), index(t, row[2]), index(t, row[3]), row[4].(string)
		wire := v.Requests[request]
		req := Request{Tier: tier(t, wire.Tier), NoReclaim: wire.NoReclaim}
		for _, rung := range wire.Rungs {
			req.Rungs = append(req.Rungs, rung.demand())
		}
		got := verdictText(Decide(Policy{YieldFloor: floor}, v.host(host), v.ledger(t, ledger), now, req))
		if got != want {
			t.Errorf("decide floor=%s host=%d ledger=%d request=%d: kernel %q, model %q", floor, host, ledger, request, got, want)
		}
	}
}

func TestStartMatchesModel(t *testing.T) {
	v := load(t)
	now := at(v.Now)
	for _, row := range v.Start {
		host, ledger, job, forecast := index(t, row[0]), index(t, row[1]), index(t, row[2]), index(t, row[3])
		downtime, quietHours, want := row[4].(bool), row[5].(bool), row[6].(string)
		wire := v.Jobs[job]
		j := Job{Tier: tier(t, wire.Tier), Demand: wire.Demand.demand(), Run: seconds(wire.Seconds), NotBefore: at(wire.NotBefore), NoReclaim: wire.NoReclaim}
		if wire.Deadline != nil {
			j.Deadline = at(*wire.Deadline)
		}
		outlook := Outlook{Downtime: downtime, Expected: v.Forecasts[forecast].demand(), QuietHours: quietHours}
		decision := Start(Policy{YieldFloor: Batch}, v.host(host), v.ledger(t, ledger), now, outlook, j)
		got := "hold:" + string(decision.Hold)
		if decision.Run {
			got = "run:" + strings.Join(decision.Reclaim, ",")
		}
		if got != want {
			t.Errorf("start host=%d ledger=%d job=%d forecast=%d downtime=%t quietHours=%t: kernel %q, model %q", host, ledger, job, forecast, downtime, quietHours, got, want)
		}
	}
}

func TestRenewMatchesModel(t *testing.T) {
	for _, raw := range load(t).Renew {
		var row struct {
			Lease    wireLease `json:"lease"`
			Now      int64     `json:"now"`
			TTL      int64     `json:"ttl"`
			Deadline *int64    `json:"deadline"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		renewed, ok := row.Lease.lease(t).Renew(at(row.Now), seconds(row.TTL))
		if ok != (row.Deadline != nil) || (ok && !renewed.Deadline.Equal(at(*row.Deadline))) {
			t.Errorf("renew %s at %d: kernel (%v, %t), model %v", row.Lease.ID, row.Now, renewed.Deadline.Unix(), ok, row.Deadline)
		}
	}
}

func TestSizedMatchesModel(t *testing.T) {
	absent := func(n *int64) int64 {
		if n == nil {
			return Absent
		}
		return *n
	}
	for _, raw := range load(t).Sized {
		var row struct {
			HeadroomPct int64   `json:"headroomPct"`
			Declared    *int64  `json:"declared"`
			Peak        *int64  `json:"peak"`
			Settled     bool    `json:"settled"`
			Amount      *int64  `json:"amount"`
			Basis       *string `json:"basis"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		amount, basis, ok := Sized(row.HeadroomPct, Evidence{Declared: absent(row.Declared), Peak: absent(row.Peak), Settled: row.Settled})
		if ok != (row.Amount != nil) || (ok && (amount != *row.Amount || string(basis) != *row.Basis)) {
			t.Errorf("sized %s: kernel (%d, %s, %t)", raw, amount, basis, ok)
		}
	}
}

func TestSlotMatchesModel(t *testing.T) {
	for _, raw := range load(t).Slot {
		var row struct {
			Time int64 `json:"time"`
			Slot int   `json:"slot"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if got := Slot(at(row.Time)); got != row.Slot {
			t.Errorf("slot of %d: kernel %d, model %d", row.Time, got, row.Slot)
		}
	}
}

func TestExpectMatchesModel(t *testing.T) {
	v := load(t)
	var samples []Sample
	for _, s := range v.Samples {
		samples = append(samples, Sample{Time: at(s.Time), Used: s.Used, Soft: s.Soft})
	}
	profile := ProfileOf(samples)
	for _, raw := range v.Expect {
		var row struct {
			Now      int64  `json:"now"`
			Seconds  int64  `json:"seconds"`
			Slots    []int  `json:"slots"`
			Expected *int64 `json:"expected"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		slots := SlotsOf(at(row.Now), seconds(row.Seconds))
		if len(slots) != len(row.Slots) || (len(slots) > 0 && !reflect.DeepEqual(slots, row.Slots)) {
			t.Errorf("slots of %d+%ds: kernel %v, model %v", row.Now, row.Seconds, slots, row.Slots)
			continue
		}
		expected, ok := profile.Expect(slots)
		if ok != (row.Expected != nil) || (ok && expected != *row.Expected) {
			t.Errorf("expect over %d+%ds: kernel (%d, %t), model %v", row.Now, row.Seconds, expected, ok, row.Expected)
		}
	}
}
