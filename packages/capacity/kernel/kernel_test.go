package kernel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests replay tools/capacity-model/vectors.json with the model's own
// answers. accounting_test.go checks fixed-width arithmetic and regressions
// independently of the model.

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

func (w wirePool) state() PoolState {
	s := PoolState{Total: w.Total, Reserve: w.Reserve, Pressured: w.Pressured}
	if w.Observed != nil {
		s.Observed, s.Sensed = *w.Observed, true
	}
	return s
}

type wireBudget struct {
	Name       string      `json:"name"`
	State      wirePool    `json:"state"`
	Ledger     []wireLease `json:"ledger"`
	Tier       string      `json:"tier"`
	YieldFloor string      `json:"yieldFloor"`
	NoReclaim  bool        `json:"noReclaim"`
	Amount     int64       `json:"amount"`
	Free       int64       `json:"free"`
	Deficit    int64       `json:"deficit"`
	Required   int64       `json:"required"`
	Available  int64       `json:"available"`
	Eventual   int64       `json:"eventual"`
	Verdict    string      `json:"verdict"`
	Wait       bool        `json:"wait"`
	Burst      *struct {
		Pct     int64 `json:"pct"`
		Current int64 `json:"current"`
		Seen    int64 `json:"seen"`
		Fenced  bool  `json:"fenced"`
		Target  int64 `json:"target"`
	} `json:"burst"`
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
	Prompt    bool       `json:"prompt"`
}

func (w wireJob) job(t *testing.T) Job {
	j := Job{Tier: tier(t, w.Tier), Demand: w.Demand.demand(), Run: seconds(w.Seconds), NotBefore: at(w.NotBefore), NoReclaim: w.NoReclaim, Prompt: w.Prompt}
	if w.Deadline != nil {
		j.Deadline = at(*w.Deadline)
	}
	return j
}

type wireWaiting struct {
	Tier  string `json:"tier"`
	Since int64  `json:"since"`
	Short []Pool `json:"short"`
}

type wireSample struct {
	Time int64 `json:"time"`
	Used int64 `json:"used"`
	Soft int64 `json:"soft"`
}

type vectors struct {
	Now         int64             `json:"now"`
	Hosts       [][]wirePool      `json:"hosts"`
	Ledgers     [][]wireLease     `json:"ledgers"`
	Requests    []wireRequest     `json:"requests"`
	Jobs        []wireJob         `json:"jobs"`
	Forecasts   []wireDemand      `json:"forecasts"`
	Samples     []wireSample      `json:"samples"`
	Decide      [][]any           `json:"decide"`
	Budget      []wireBudget      `json:"budget"`
	Start       [][]any           `json:"start"`
	QueuedSets  [][]string        `json:"queuedSets"`
	WaitDemands []wireDemand      `json:"waitDemands"`
	Wait        [][]any           `json:"wait"`
	Patience    int64             `json:"patience"`
	Waiting     []wireWaiting     `json:"waiting"`
	PassJobs    []wireJob         `json:"passJobs"`
	Pass        [][]any           `json:"pass"`
	Renew       []json.RawMessage `json:"renew"`
	Sized       []json.RawMessage `json:"sized"`
	Slot        []json.RawMessage `json:"slot"`
	Expect      []json.RawMessage `json:"expect"`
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
	if len(v.Decide) == 0 || len(v.Budget) == 0 || len(v.Start) == 0 || len(v.Sized) == 0 || len(v.Expect) == 0 ||
		len(v.Renew) == 0 || len(v.Slot) == 0 || len(v.Wait) == 0 || len(v.Pass) == 0 {
		t.Fatalf("model vectors are missing a table")
	}
	return v
}

func (v vectors) host(i int) Host {
	h := Host{}
	for _, p := range v.Hosts[i] {
		h[p.Pool] = p.state()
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

func TestBudgetMatchesModel(t *testing.T) {
	v := load(t)
	now := at(v.Now)
	for _, row := range v.Budget {
		t.Run(row.Name, func(t *testing.T) {
			p := row.State.Pool
			h := Host{p: row.State.state()}
			var ledger []Lease
			for _, w := range row.Ledger {
				ledger = append(ledger, w.lease(t))
			}
			if b := row.Burst; b != nil {
				idle := IdleTarget(b.Pct, b.Current, b.Seen, b.Fenced)
				delta := BurstDelta(idle, b.Target)
				if idle != ledger[0].Held[p] || delta != row.Amount || !row.NoReclaim {
					t.Fatalf("idle=%d delta=%d, want idle=%d delta=%d with no reclaim", idle, delta, ledger[0].Held[p], row.Amount)
				}
			}
			d := Demand{p: row.Amount}
			r := Request{Tier: tier(t, row.Tier), Rungs: []Demand{d}, NoReclaim: row.NoReclaim}
			pol := Policy{YieldFloor: tier(t, row.YieldFloor)}
			room, ok := Headroom(h, ledger, now, p)
			if !ok || room.Free != row.Free || room.Deficit != row.Deficit {
				t.Fatalf("balance=(%+v,%t), want free=%d deficit=%d", room, ok, row.Free, row.Deficit)
			}
			required := room.RequiredReclaim(row.Amount)
			available := room.AvailableAfter(Returned(Reclaimable(pol, ledger, now, r), p))
			eventual := room.AvailableAfter(Returned(Yielding(pol, ledger, now, r), p))
			if required != row.Required || available != row.Available || eventual != row.Eventual {
				t.Errorf("required=%d available=%d eventual=%d, want %d %d %d", required, available, eventual, row.Required, row.Available, row.Eventual)
			}
			if got := verdictText(Decide(pol, h, ledger, now, r)); got != row.Verdict {
				t.Errorf("verdict %q, want %q", got, row.Verdict)
			}
			wait := WaitsFor(h, ledger, func(l Lease) bool { return l.ID == "b" }, now, d)
			if (len(wait) != 0) != row.Wait {
				t.Errorf("waits for %v, want wait=%t", wait, row.Wait)
			}
		})
	}
}

func TestStartMatchesModel(t *testing.T) {
	v := load(t)
	now := at(v.Now)
	for _, row := range v.Start {
		host, ledger, job, forecast := index(t, row[0]), index(t, row[1]), index(t, row[2]), index(t, row[3])
		downtime, quietHours, want := row[4].(bool), row[5].(bool), row[6].(string)
		j := v.Jobs[job].job(t)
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

func TestWaitsForMatchesModel(t *testing.T) {
	v := load(t)
	for _, row := range v.Wait {
		host, ledger, set, demand := index(t, row[0]), index(t, row[1]), index(t, row[2]), index(t, row[3])
		queued := func(l Lease) bool { return slices.Contains(v.QueuedSets[set], l.ID) }
		got := WaitsFor(v.host(host), v.ledger(t, ledger), queued, at(v.Now), v.WaitDemands[demand].demand())
		var want []Pool
		for _, cell := range row[4].([]any) {
			want = append(want, Pool(cell.(string)))
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("waits host=%d ledger=%d queued=%d demand=%d: kernel %v, model %v", host, ledger, set, demand, got, want)
		}
	}
}

func TestMayPassMatchesModel(t *testing.T) {
	v := load(t)
	for _, row := range v.Pass {
		waiting, job, want := index(t, row[0]), index(t, row[1]), row[2].(bool)
		w := v.Waiting[waiting]
		got := MayPass(seconds(v.Patience), Waiting{Tier: tier(t, w.Tier), Since: at(w.Since), Short: w.Short}, at(v.Now), v.PassJobs[job].job(t))
		if got != want {
			t.Errorf("pass waiting=%d job=%d: kernel %t, model %t", waiting, job, got, want)
		}
	}
}
