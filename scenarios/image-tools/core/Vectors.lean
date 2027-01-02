import Steps
open Steps

/-! Cases for every implementation to replay. The hash here is only Lean's; states do not depend on which hash is used,
as long as it mixes. A sum-like hash fails "two steps swapped": it cannot tell a sky then a coat from a coat then a sky. -/
def hash (l : List Nat) : Nat := l.foldl (fun a x => ((a ^^^ (x + 1)) * 1099511628211 + a / 8191) % 18446744073709551629) 14695981039346656037

def q (s : String) : String := "\"" ++ s ++ "\""
def arr (l : List String) : String := "[" ++ ",".intercalate l ++ "]"
def srcJ : Src → String | .blob n => arr [q "blob", toString n] | .step i => arr [q "step", toString i]
def nameOf : State → String | .off => "off" | .quick => "quick" | .waiting => "waiting" | .good => "good" | .old => "old"
def whyOf : Why → String
  | .ok => "ok" | .clash => "clash" | .tooBig => "tooBig" | .staysHome => "staysHome" | .notAllowed => "notAllowed" | .askFirst => "askFirst" | .getIt => "getIt"

def st (tool conf maker : Nat) (slow := false) (uses : List Src := []) (off := false) : Step := ⟨tool, conf, maker, uses, off, slow, none⟩
def stepJ (s : Step) : String :=
  "{" ++ s!"\"tool\":{s.tool},\"conf\":{s.conf},\"maker\":{s.maker},\"uses\":{arr (s.uses.map srcJ)},\"off\":{s.off},\"slow\":{s.slow}" ++ "}"

/-- Make everything in `before`, change it into `after` (each step says which old step it came from), and read the states. -/
def change (before : List Step) (after : List (Step × Option Nat)) : List State :=
  let done := remake hash 1 [] before
  let l := after.map fun (s, f) => { s with made := (f.bind (done[·]?)).bind (·.made) }
  states hash 1 l

structure Case where
  name : String
  before : List Step
  after : List (Step × Option Nat)

def light := st 1 10 0
def sky := st 2 20 7 (slow := true)
def coat := st 3 30 7 (slow := true)
def dots := st 4 40 0
def print := st 5 50 7 (slow := true) (uses := [.blob 90])
def paste := st 6 60 7 (slow := true) (uses := [.step 1])
def five := [light, sky, coat, dots, print]
def same (l : List Step) := (List.range l.length).filterMap fun i => l[i]?.map (·, some i)

def cases : List Case := [
  ⟨"nothing changed", five, same five⟩,
  ⟨"never made", [], [(light, none), (sky, none)]⟩,
  ⟨"a slider moved on the first step makes every slow step after it old", five, (({ light with conf := 11 }, some 0) :: (same five).drop 1)⟩,
  ⟨"a slider moved on a later quick step leaves earlier results alone", five, [(light, some 0), (sky, some 1), (coat, some 2), ({ dots with conf := 41 }, some 3), (print, some 4)]⟩,
  ⟨"the last step changed", five, (same five).take 4 ++ [({ print with conf := 51 }, some 4)]⟩,
  ⟨"a step turned off", five, [(light, some 0), ({ sky with off := true }, some 1), (coat, some 2), (dots, some 3), (print, some 4)]⟩,
  ⟨"the last step turned off costs nothing", five, (same five).take 4 ++ [({ print with off := true }, some 4)]⟩,
  ⟨"a new step slipped in at the end", five, same five ++ [(coat, none)]⟩,
  ⟨"a new quick step slipped in first", five, (dots, none) :: same five⟩,
  ⟨"a step taken out of the middle", five, [(light, some 0), (sky, some 1), (dots, some 3), (print, some 4)]⟩,
  ⟨"two steps swapped", five, [(light, some 0), (coat, some 2), (sky, some 1), (dots, some 3), (print, some 4)]⟩,
  ⟨"another model chosen", five, [(light, some 0), ({ sky with maker := 8 }, some 1), (coat, some 2), (dots, some 3), (print, some 4)]⟩,
  ⟨"what was brought in changed", five, (same five).take 4 ++ [({ print with uses := [.blob 91] }, some 4)]⟩,
  ⟨"a later step uses an earlier step's result", [light, sky, dots, paste], [(light, some 0), ({ sky with conf := 21 }, some 1), (dots, some 2), (paste, some 3)]⟩]

def caseJ (c : Case) : String :=
  "{" ++ s!"\"name\":{q c.name},\"before\":{arr (c.before.map stepJ)},\"after\":{arr (c.after.map fun (s, f) => "{\"step\":" ++ stepJ s ++ ",\"from\":" ++ (match f with | none => "null" | some i => toString i) ++ "}")},\"states\":{arr ((change c.before c.after).map (q ∘ nameOf))}" ++ "}"

def mk (id : Nat) (can : List Nat) (wins tries : Nat) (here := true) (room := true) (online := false) (cents := 0) : Maker := ⟨id, can, here, room, online, cents, wins, tries⟩
def asks : List (String × Ask × List Maker) :=
  let home := [mk 1 [1, 2] 3 10, mk 2 [1] 9 10, mk 3 [1, 2, 3] 0 0, mk 4 [1, 2, 3] 10 10 (here := false), mk 5 [1, 2, 3] 5 6 (room := false), mk 6 [1, 2, 3] 9 9 (online := true) (cents := 4)]
  [("the best record wins", ⟨[1], false, false, 0⟩, home),
   ("what you brought rules some out", ⟨[2], false, false, 0⟩, home),
   ("only one here can use it", ⟨[3], false, false, 0⟩, home),
   ("online, switched on and paid for", ⟨[3], false, true, 10⟩, home),
   ("online, but over the limit", ⟨[3], false, true, 2⟩, home),
   ("private stays home whatever is switched on", ⟨[3], true, true, 100⟩, home),
   ("nothing can use it", ⟨[9], false, true, 100⟩, home),
   ("one lucky pick is not a record", ⟨[1], false, false, 0⟩, [mk 1 [1] 1 1, mk 2 [1] 40 50])]
def makerJ (m : Maker) : String :=
  "{" ++ s!"\"id\":{m.id},\"can\":{m.can},\"here\":{m.here},\"room\":{m.room},\"online\":{m.online},\"cents\":{m.cents},\"wins\":{m.wins},\"tries\":{m.tries}" ++ "}"
def askJ (n : String) (a : Ask) (l : List Maker) : String :=
  "{" ++ s!"\"name\":{q n},\"ask\":" ++ "{" ++ s!"\"brings\":{a.brings},\"private\":{a.priv},\"allowed\":{a.allowed},\"limit\":{a.limit}" ++ "}" ++
  s!",\"makers\":{arr (l.map makerJ)},\"why\":{arr (l.map (q ∘ whyOf ∘ may a))},\"chosen\":{match choose a l with | none => "null" | some m => toString m.id}" ++ "}"

def shelf : List Result := [⟨1, 40, false, false⟩, ⟨2, 40, true, false⟩, ⟨3, 40, false, true⟩, ⟨4, 40, false, false⟩, ⟨5, 40, false, false⟩]
def sweepJ (n : Nat) : String :=
  "{" ++ s!"\"need\":{n},\"results\":{arr (shelf.map fun r => "{" ++ s!"\"id\":{r.id},\"size\":{r.size},\"picked\":{r.picked},\"kept\":{r.kept}" ++ "}")},\"left\":{(sweep n shelf).map (·.id)}" ++ "}"

def main : IO Unit := IO.println ("VECTORS {" ++
  s!"\"changes\":{arr (cases.map caseJ)},\"makers\":{arr (asks.map fun (n, a, l) => askJ n a l)},\"sweeps\":{arr ([0, 30, 60, 500].map sweepJ)}" ++ "}")
#eval main
