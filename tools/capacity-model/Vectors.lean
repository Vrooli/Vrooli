/-
Conformance vectors: the model evaluated on a grid of cases, printed as one JSON document.

`check.py` runs this file and writes `vectors.json`; the Go kernel (`packages/capacity/kernel`) replays every vector.
A case is data, not a test of taste: the grid crosses hosts, ledgers and requests so each rule of the model meets the
others. Add a case here when a rule gains an input.
-/
import Lean.Data.Json
import Capacity

open Lean Capacity
open PlanKernel (Basis)

namespace CapacityVectors

def gpu : Pool := .vram "GPU-a"
def scratch : Pool := .disk "fs-root"

def poolName : Pool → String
  | .ram => "ram"
  | .cpu => "cpu"
  | .vram g => "vram:" ++ g
  | .disk f => "disk:" ++ f

def tierName : Tier → String
  | .batch => "batch"
  | .service => "service"
  | .interactive => "interactive"

def optNat : Option Nat → Json
  | some n => toJson n
  | none => Json.null

def demandJson (d : Demand) : Json :=
  Json.arr (d.map fun (p, n) => Json.mkObj [("pool", poolName p), ("amount", toJson n)]).toArray

def leaseJson (l : Lease) : Json := Json.mkObj [
  ("id", l.id), ("tier", tierName l.tier), ("held", demandJson l.held), ("floor", demandJson l.floor),
  ("seen", demandJson l.seen), ("deadline", toJson l.deadline), ("released", toJson l.released),
  ("active", toJson l.active), ("idleSince", toJson l.idleSince), ("grace", toJson l.grace),
  ("yields", toJson l.yields), ("pinned", toJson l.pinned)]

def poolJson (s : PoolState) : Json :=
  Json.mkObj [("pool", poolName s.pool), ("total", toJson s.total), ("reserve", toJson s.reserve),
    ("observed", optNat s.observed), ("pressured", toJson s.pressured)]

def hostJson (h : Host) : Json := Json.arr (h.map poolJson).toArray

def requestJson (r : Request) : Json := Json.mkObj [
  ("tier", tierName r.tier), ("rungs", Json.arr (r.rungs.map demandJson).toArray), ("noReclaim", toJson r.noReclaim)]

def refusalName : Refusal → String
  | .unsized => "unsized"
  | .unsensed => "unsensed"
  | .pressured => "pressured"
  | .insufficient => "insufficient"

/-- A verdict in one word: `grant:<rung>:<reclaimed ids, comma separated>`, `queue`, or `deny:<why>`. -/
def verdictText : Verdict → String
  | .grant rung reclaim => s!"grant:{rung}:{",".intercalate reclaim}"
  | .queue => "queue"
  | .deny why => "deny:" ++ refusalName why

def basisName : Basis → String
  | .measured => "measured"
  | .sourced => "sourced"
  | .assumed => "assumed"
  | .unknown => "unknown"

/-! ## Admission -/

def now : Nat := 1000

def lease (id : String) (tier : Tier) (held floor seen : Demand) : Lease :=
  { id, tier, held, floor, seen, deadline := now + 60, released := false, active := false, idleSince := 0, grace := 60,
    yields := false, pinned := false }

/-- The lease archetypes a ledger is built from. -/
def archetypes : List Lease := [
  -- a resident model server, loaded, idle past its grace, consenting to yield, with a CPU rung to fall to
  { lease "resident-idle" .service [(gpu, 12)] [(gpu, 2)] [(gpu, 11)] with yields := true },
  -- the same shape but busy: never reclaimed
  { lease "resident-busy" .service [(gpu, 6)] [] [(gpu, 6)] with yields := true, active := true },
  -- admitted but not yet loaded: invisible to sensing, charged in full
  lease "resident-unloaded" .service [(gpu, 5)] [] [],
  -- idle, yielding, but still inside its grace
  { lease "resident-warm" .service [(gpu, 4)] [] [(gpu, 4)] with yields := true, idleSince := now - 10 },
  -- a short operation with no attribution
  { lease "op-ram" .batch [(.ram, 8), (.cpu, 2000)] [] [] with active := true },
  -- idle batch work: yields to any higher tier without opting in
  lease "batch-idle" .batch [(gpu, 3), (.ram, 4)] [] [(gpu, 3)],
  -- pinned: never reclaimed even when idle
  { lease "pinned-idle" .batch [(gpu, 2)] [] [(gpu, 2)] with pinned := true },
  -- a stale reading that attributes more than its grant, and more than the host may now show
  { lease "stale-seen" .service [(gpu, 6)] [] [(gpu, 9)] with active := true },
  -- lapsed and released leases hold nothing
  { lease "lapsed" .interactive [(gpu, 20), (.ram, 40)] [] [] with deadline := now - 1 },
  { lease "released" .interactive [(gpu, 20), (.ram, 40)] [] [] with released := true }]

def pick (names : List String) : List Lease := archetypes.filter fun l => names.contains l.id

def ledgers : List (List Lease) := [
  [],
  pick ["resident-idle"],
  pick ["resident-busy", "resident-unloaded"],
  pick ["resident-idle", "resident-warm", "pinned-idle"],
  pick ["op-ram", "batch-idle"],
  pick ["lapsed", "released"],
  pick ["stale-seen", "resident-unloaded"],
  pick ["stale-seen", "resident-idle"],
  pick ["resident-idle", "resident-busy", "resident-unloaded", "op-ram", "batch-idle", "lapsed"],
  archetypes]

def host (gpuObserved ramObserved : Option Nat) (gpuReserve : Nat) (ramPressured : Bool := false) : Host := [
  ⟨gpu, 24, gpuReserve, gpuObserved, false⟩, ⟨.ram, 64, 4, ramObserved, ramPressured⟩, ⟨.cpu, 16000, 0, some 3000, false⟩]

def hosts : List Host := [
  host (some 0) (some 10) 0,
  host (some 4) (some 10) 0,
  host (some 17) (some 20) 0,
  host (some 23) (some 58) 2,
  host none (some 10) 0,
  -- memory under pressure: plenty shows as free and none of it is granted
  host (some 0) (some 10) 0 true,
  -- a host with no GPU at all
  [⟨.ram, 64, 4, some 10, false⟩, ⟨.cpu, 16000, 0, some 3000, false⟩]]

def shapes : List (List Demand) := [
  [[(gpu, 4)]],
  [[(gpu, 16)], [(gpu, 8)], [(gpu, 1)]],
  [[(gpu, 6), (.ram, 16), (.cpu, 2000)]],
  [[(.ram, 30)], [(.ram, 12)]],
  [[(.cpu, 14000)]],
  [[(gpu, 30)]],
  [],
  [[]]]

def requests : List Request := Id.run do
  let mut out := []
  for rungs in shapes do
    for tier in [Tier.batch, Tier.service, Tier.interactive] do
      for noReclaim in [false, true] do
        out := out ++ [⟨tier, rungs, noReclaim⟩]
  return out

def policies : List Policy := [⟨.batch⟩, ⟨.interactive⟩]

/-- Each vector is `[yield floor, host, ledger, request, verdict]`, the middle three by position in the tables above. -/
def decideVectors : List Json := Id.run do
  let mut out := []
  for pol in policies do
    for (h, hi) in hosts.zipIdx do
      for (ledger, li) in ledgers.zipIdx do
        for (r, ri) in requests.zipIdx do
          -- the stricter yield floor only changes outcomes that could reclaim
          if pol.yieldFloor == .interactive && r.noReclaim then continue
          out := out ++ [Json.arr #[tierName pol.yieldFloor, toJson hi, toJson li, toJson ri,
            verdictText (decide' pol h ledger now r)]]
  return out

/-! ## Budget and transition boundaries

Each row checks the reported balance, both immediate and possible returns,
the admission verdict, and whether finishing owner b alone would make room. -/

def budgetVector (name : String) (ledger : List Lease) (used amount : Nat) (tier : Tier := .interactive)
    (noReclaim : Bool := false) (reserve : Nat := 2) (total : Nat := 24) (burst : Json := .null) : Json :=
  let s : PoolState := ⟨gpu, total, reserve, some used, false⟩
  let pol : Policy := ⟨.service⟩
  let d := [(gpu, amount)]
  let r : Request := ⟨tier, [d], noReclaim⟩
  let b := balance total reserve (occupied used ledger now gpu)
  let back := returned (reclaimableLeases pol ledger now r) gpu
  let eventual := returned (ledger.filter (yielding pol now r)) gpu
  Json.mkObj [
    ("name", name), ("state", poolJson s), ("ledger", Json.arr (ledger.map leaseJson).toArray),
    ("tier", tierName tier), ("yieldFloor", tierName pol.yieldFloor), ("noReclaim", toJson noReclaim),
    ("amount", toJson amount), ("free", toJson b.free), ("deficit", toJson b.deficit),
    ("required", toJson (b.requiredReclaim amount)), ("available", toJson (b.availableAfter back)),
    ("eventual", toJson (b.availableAfter eventual)), ("verdict", verdictText (decide' pol [s] ledger now r)),
    ("wait", toJson (!(waitsFor [s] ledger (fun l => l.id == "b") now d).isEmpty)), ("burst", burst)]

/-- The idle amount stays live alongside another partly loaded grant during re-expansion. -/
def burstVector (name : String) (current seen target used : Nat) (fenced : Bool := true) (pct : Nat := 20) : Json :=
  let idle := idleTarget pct current seen fenced
  let a := lease "a" .service [(gpu, idle)] [] [(gpu, seen)]
  let b := lease "b" .batch [(gpu, 4)] [] [(gpu, 3)]
  let details := Json.mkObj [("pct", toJson pct), ("current", toJson current), ("seen", toJson seen),
    ("fenced", toJson fenced), ("target", toJson target)]
  budgetVector name [a, b] used (burstDelta idle target) .interactive true (burst := details)

def budgetVectors : List Json :=
  let a := lease "a" .service [(gpu, 12)] [(gpu, 7)] [(gpu, 10)]
  let b := lease "b" .batch [(gpu, 10)] [(gpu, 4)] []
  let busy := { b with active := true }
  let volunteer := { a with yields := true }
  [ -- Budget 22, occupied 29, eligible return 11. Only 4 are available.
    budgetVector "two retained floors" [a, b] 17 4,
    budgetVector "one beyond both returns" [a, b] 17 5,
    budgetVector "queue at exact boundary" [a, busy] 17 4,
    budgetVector "permanent shortfall" [a, busy] 17 5,
    budgetVector "wait for b alone" [a, busy] 17 3,
    budgetVector "no authority" [a, b] 17 1 (noReclaim := true),
    budgetVector "same tier without consent" [a, b] 17 4 .service,
    budgetVector "same tier with consent" [volunteer, b] 17 4 .service,
    budgetVector "below yield floor" [volunteer, { b with yields := true }] 17 1 .batch,
    budgetVector "pinned peer" [a, { b with pinned := true }] 17 1,
    budgetVector "inside grace" [a, { b with idleSince := now - 59 }] 17 1,
    budgetVector "at grace" [a, { b with idleSince := now - 60 }] 17 1,
    budgetVector "zero still protects reserve" [a, b] 22 0,
    budgetVector "zero exactly restores reserve" [a, b] 21 0,
    budgetVector "oversized observation" [a, b] 33 1,
    budgetVector "oversized reserve" [a] 10 0 (reserve := 25),
    budgetVector "stale attribution" [{ a with seen := [(gpu, 40)] }, b] 1 11,
    budgetVector "healthy free room" [a] 13 7,
    budgetVector "healthy return" [a] 13 12,
    burstVector "fenced partial load" 16 5 16 10,
    burstVector "one short on wake" 16 5 16 11,
    burstVector "unfenced idle" 16 5 16 10 false,
    burstVector "evidence exceeds grant" 8 12 10 16,
    burstVector "proved zero residency" 16 0 16 3,
    burstVector "round up without widening" 7 6 7 9,
    burstVector "no increase" 15 10 8 13,
    burstVector "wake cannot displace peer" 16 5 19 8,
    burstVector "large sizing product" (2^60) (2^59) (2^60) (2^59)]

/-! ## Leases -/

def renewVectors : List Json :=
  (archetypes.map fun l => (l, now)) ++ [(lease "edge" .batch [] [] [], now + 60), (lease "edge" .batch [] [] [], now + 61)]
  |>.map fun (l, at') => Json.mkObj [("lease", leaseJson l), ("now", toJson at'), ("ttl", toJson (900 : Nat)),
      ("deadline", optNat ((l.renew at' 900).map (·.deadline)))]

/-! ## Sizing -/

def sizedVectors : List Json := Id.run do
  let mut out := []
  for pct in [0, 20] do
    for declared in [none, some 0, some 1000, some 4096] do
      for peak in [none, some 0, some 1, some 999, some 3000, some 5000] do
        for settled in [false, true] do
          let got := sized pct ⟨declared, peak, settled⟩
          out := out ++ [Json.mkObj [("headroomPct", toJson pct), ("declared", optNat declared), ("peak", optNat peak),
            ("settled", toJson settled), ("amount", optNat (got.map (·.1))),
            ("basis", match got with | some (_, b) => toJson (basisName b) | none => Json.null)]]
  return out

/-! ## Usage and forecast -/

def week : Nat := 7 * 24 * 3600

def samples : List Sample := [
  ⟨0, 5, 0⟩, ⟨1800, 9, 4⟩, ⟨3600, 7, 0⟩, ⟨week + 60, 12, 2⟩, ⟨2 * week + 3700, 3, 9⟩, ⟨5 * 3600, 20, 0⟩]

def slotVectors : List Json :=
  [0, 3599, 3600, 86399, week - 1, week, week + 3600, 1765238400].map fun t =>
    Json.mkObj [("time", toJson t), ("slot", toJson (slot t))]

def sampleJson (s : Sample) : Json :=
  Json.mkObj [("time", toJson s.time), ("used", toJson s.used), ("soft", toJson s.soft)]

def expectVectors : List Json := Id.run do
  let mut out := []
  for start in [0, 1800, 3599, 4 * 3600, week - 1] do
    for seconds in [0, 1, 1800, 3600, 7200, 6 * 3600, week, 3 * week] do
      out := out ++ [Json.mkObj [("now", toJson start), ("seconds", toJson seconds), ("slots", toJson (slotsOf start seconds)),
        ("expected", optNat (expect samples (slotsOf start seconds)))]]
  return out

/-! ## Deferred start -/

def holdName : Hold → String
  | .notDue => "notDue"
  | .downtime => "downtime"
  | .busyAhead => "busyAhead"
  | .noRoom => "noRoom"

/-- A start decision in one word: `run:<reclaimed ids>` or `hold:<why>`. -/
def startText : Start → String
  | .run reclaim => "run:" ++ ",".intercalate reclaim
  | .hold why => "hold:" ++ holdName why

def jobJson (j : Job) : Json := Json.mkObj [
  ("tier", tierName j.tier), ("demand", demandJson j.demand), ("seconds", toJson j.seconds),
  ("notBefore", toJson j.notBefore), ("deadline", optNat j.deadline), ("noReclaim", toJson j.noReclaim),
  ("prompt", toJson j.prompt)]

def jobs : List Job := [
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, 0, none, false, false⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, 0, none, true, false⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, now + 1, none, false, false⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, 0, some (now + 7200), false, false⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, 0, some (now + 7201), false, false⟩,
  ⟨.batch, [(.ram, 8)], 600, 0, none, true, false⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, 0, none, false, true⟩,
  ⟨.batch, [(gpu, 14), (.ram, 16)], 7200, now + 1, none, false, true⟩]

/-- Forecasts of expected firm use, by pool; a pool left out has no history. -/
def forecasts : List (List (Pool × Nat)) := [
  [(gpu, 2), (.ram, 20)],
  [(gpu, 12), (.ram, 20)],
  [(.ram, 20)],
  []]

def lookup (f : List (Pool × Nat)) (p : Pool) : Option Nat := (f.find? fun e => e.1 == p).map (·.2)

def startHosts : List Nat := [0, 2]
def startLedgers : List Nat := [0, 1, 2]

/-- Each vector is `[host, ledger, job, forecast, downtime, quiet hours, start]`. -/
def startVectors : List Json := Id.run do
  let mut out := []
  for hi in startHosts do
    for li in startLedgers do
      for (j, ji) in jobs.zipIdx do
        for (f, fi) in forecasts.zipIdx do
          for downtime in [false, true] do
            for quietHours in [false, true] do
              let o : Outlook := ⟨downtime, lookup f, quietHours⟩
              out := out ++ [Json.arr #[toJson hi, toJson li, toJson ji, toJson fi, toJson downtime, toJson quietHours,
                startText (start ⟨.batch⟩ hosts[hi]! ledgers[li]! now o j)]]
  return out

/-! ## Side by side -/

/-- Which leases of a ledger are queued work, by id. -/
def queuedSets : List (List String) := [[], ["op-ram", "batch-idle"], ["resident-idle", "op-ram", "batch-idle"]]

def waitDemands : List Demand := [
  [(gpu, 14), (.ram, 16)],
  [(gpu, 22), (.ram, 56)],
  [(.ram, 52), (.cpu, 12000)],
  [(.ram, 8)]]

/-- Each vector is `[host, ledger, queued set, demand, pools waited for]`. -/
def waitVectors : List Json := Id.run do
  let mut out := []
  for (h, hi) in hosts.zipIdx do
    for (l, li) in ledgers.zipIdx do
      for (q, qi) in queuedSets.zipIdx do
        for (d, di) in waitDemands.zipIdx do
          out := out ++ [Json.arr #[toJson hi, toJson li, toJson qi, toJson di,
            Json.arr ((waitsFor h l (fun x => q.contains x.id) now d).map fun p => toJson (poolName p)).toArray]]
  return out

def patience : Nat := 1800

def waiting : List Waiting := [
  ⟨.batch, now, [gpu]⟩, ⟨.batch, now - 600, [.ram]⟩, ⟨.batch, 0, [gpu, .ram]⟩, ⟨.interactive, now - 900, [.cpu]⟩]

def passJobs : List Job := [
  ⟨.batch, [(gpu, 4)], 1800, 0, none, false, false⟩,
  ⟨.batch, [(gpu, 4)], 1801, 0, none, false, false⟩,
  ⟨.batch, [(.ram, 4), (.cpu, 1000)], 1200, 0, none, false, false⟩,
  ⟨.batch, [(.ram, 4), (.cpu, 1000)], 1201, 0, none, false, true⟩,
  ⟨.interactive, [(gpu, 4), (.ram, 4), (.cpu, 1000)], 90000, 0, none, false, false⟩]

/-- Each vector is `[waiting, job, may pass]`. -/
def passVectors : List Json := Id.run do
  let mut out := []
  for (w, wi) in waiting.zipIdx do
    for (j, ji) in passJobs.zipIdx do
      out := out ++ [Json.arr #[toJson wi, toJson ji, toJson (mayPass patience w now j)]]
  return out

def waitingJson (w : Waiting) : Json := Json.mkObj [
  ("tier", tierName w.tier), ("since", toJson w.since), ("short", Json.arr (w.short.map fun p => toJson (poolName p)).toArray)]

def document : Json := Json.mkObj [
  ("now", toJson now),
  ("hosts", Json.arr (hosts.map hostJson).toArray),
  ("ledgers", Json.arr (ledgers.map fun l => Json.arr (l.map leaseJson).toArray).toArray),
  ("requests", Json.arr (requests.map requestJson).toArray),
  ("jobs", Json.arr (jobs.map jobJson).toArray),
  ("forecasts", Json.arr (forecasts.map demandJson).toArray),
  ("samples", Json.arr (samples.map sampleJson).toArray),
  ("decide", Json.arr decideVectors.toArray), ("budget", Json.arr budgetVectors.toArray),
  ("renew", Json.arr renewVectors.toArray),
  ("sized", Json.arr sizedVectors.toArray), ("slot", Json.arr slotVectors.toArray),
  ("expect", Json.arr expectVectors.toArray), ("start", Json.arr startVectors.toArray),
  ("queuedSets", toJson queuedSets), ("waitDemands", Json.arr (waitDemands.map demandJson).toArray),
  ("wait", Json.arr waitVectors.toArray), ("patience", toJson patience),
  ("waiting", Json.arr (waiting.map waitingJson).toArray), ("passJobs", Json.arr (passJobs.map jobJson).toArray),
  ("pass", Json.arr passVectors.toArray)]

end CapacityVectors

#eval IO.println ("VECTORS " ++ CapacityVectors.document.compress)
