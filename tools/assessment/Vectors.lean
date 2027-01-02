/-
Conformance vectors: the assessment model evaluated on a grid of cases, printed as one JSON document.

`check.py` runs this file and writes `vectors.json`; the Python engine (`assessment.py`, via `test_assessment.py`)
replays every vector. A case is data, not a test of taste: the grid crosses operators, critics and checks so each rule
of `Assessment.lean` meets the others. Add a case here when a rule gains an input.
-/
import Lean.Data.Json
import Assessment

open Lean Assessment

namespace AssessmentVectors

def sensorName : Sensor → String
  | .operator => "operator"
  | .critic => "critic"
  | .check => "check"

def obsJson (o : Observation) : Json :=
  Json.mkObj [("sensor", sensorName o.sensor), ("score", toJson o.score), ("ok", toJson o.ok),
              ("frozen", toJson o.frozen)]

def outcomeJson : Outcome → Json
  | .number n basis confident =>
    Json.mkObj [("kind", "number"), ("n", toJson n), ("basis", sensorName basis), ("confident", toJson confident)]
  | .unknown => Json.mkObj [("kind", "unknown")]

def op (n : Nat) : Observation := ⟨.operator, n, true, true⟩
def crit (n : Nat) (ok : Bool) : Observation := ⟨.critic, n, ok, true⟩
def chk (n : Nat) (ok : Bool) : Observation := ⟨.check, n, ok, true⟩
/-- A critic not frozen before the attempt: it cannot carry closing authority, whatever its score. -/
def critU (n : Nat) (ok : Bool) : Observation := ⟨.critic, n, ok, false⟩

/-- One case: its observations and the model's outcome for them. -/
def caseJson (obs : List Observation) : Json :=
  Json.mkObj [("observations", Json.arr (obs.map obsJson).toArray), ("outcome", outcomeJson (assess obs))]

def cases : List (List Observation) :=
  [ [op 8],
    [op 8, crit 3 true],
    [crit 7 true],
    [crit 7 false],
    [crit 7 true, chk 4 false],
    [crit 7 true, chk 4 true],
    [crit 9 true, chk 4 false, chk 6 false],
    [],
    [op 9, chk 2 false],
    [op 5, crit 6 true, op 9],
    [crit 6 true, crit 8 true],
    [crit 9 false, chk 5 false],
    [chk 10 true],
    [chk 9 true, chk 6 true],
    [chk 7 true, chk 4 false],
    [crit 8 true, chk 10 true],
    [critU 7 true],
    [critU 7 false],
    [crit 7 true, critU 9 true],
    [op 9, critU 4 true] ]

/-- Reserve cases: `(slots, share, sensorsOpen)` and the moves the model gives to sensor work. -/
def reserveCases : List (Nat × Nat × Nat) :=
  [(8, 25, 1), (8, 25, 0), (8, 25, 3), (4, 25, 1), (1, 25, 1), (100, 25, 2), (8, 0, 1), (0, 25, 1)]

def reserveJson (c : Nat × Nat × Nat) : Json :=
  let (slots, share, sensorsOpen) := c
  Json.mkObj [("slots", toJson slots), ("share", toJson share), ("sensorsOpen", toJson sensorsOpen),
              ("reserve", toJson (sensorReserve slots share sensorsOpen))]

/-- Seeded-calibration cases: `(planted, found)` and whether the model calls the critic trusted. -/
def seededCases : List (Nat × Nat) := [(3, 3), (3, 2), (4, 3), (5, 4), (10, 8), (10, 7), (2, 2), (3, 0)]

def seededJson (c : Nat × Nat) : Json :=
  let (planted, found) := c
  Json.mkObj [("planted", toJson planted), ("found", toJson found), ("trusted", toJson (seededTrusted planted found))]

/-- Review-path cases: `(scope, stage, owner)`. The fixer is "maker"; the independent verifier is "peer". -/
def scopeName : Scope → String
  | .part => "part"
  | .version => "version"
  | .process => "process"

def stageName : Stage → String
  | .opened => "opened"
  | .fixed => "fixed"
  | .verified => "verified"

def mkFinding (s : Scope) (st : Stage) (ow : Option String) : Finding := ⟨s, st, "maker", "", ow⟩

def reviewJson (c : Scope × Stage × Option String) : Json :=
  let (s, st, ow) := c
  let f := mkFinding s st ow
  Json.mkObj [("scope", scopeName s), ("stage", stageName st), ("hasOwner", toJson ow.isSome),
              ("closed", toJson (findingCloseable f)),
              ("selfVerifyStage", stageName (verifyFinding (fixFinding f "maker") "maker").stage),
              ("indepVerifyStage", stageName (verifyFinding (fixFinding f "maker") "peer").stage)]

def reviewCases : List (Scope × Stage × Option String) :=
  [ (.part, .opened, none), (.part, .fixed, none), (.part, .verified, none),
    (.version, .opened, none), (.version, .fixed, none), (.version, .verified, none),
    (.process, .opened, none), (.process, .fixed, some "web-studio"),
    (.process, .verified, none), (.process, .verified, some "design-floors") ]

/-- Flag cases: `(dismissed, targetConfident)` and whether the model leaves the flag open. -/
def flagCases : List (Bool × Bool) := [(false, false), (true, false), (false, true), (true, true)]

def flagJson (c : Bool × Bool) : Json :=
  let (dismissed, targetConfident) := c
  Json.mkObj [("dismissed", toJson dismissed), ("targetConfident", toJson targetConfident),
              ("open", toJson (flagOpen dismissed targetConfident))]

def dispositionName : Disposition → String
  | .opened => "opened"
  | .revising => "revising"
  | .applied => "applied"
  | .declined => "declined"

def dispositionCases : List Disposition := [.opened, .revising, .applied, .declined]

def dispositionJson (d : Disposition) : Json :=
  Json.mkObj [("disposition", dispositionName d), ("open", toJson (dispositionOpen d))]

def document : Json := Json.mkObj [("cases", Json.arr (cases.map caseJson).toArray),
                                   ("reserve", Json.arr (reserveCases.map reserveJson).toArray),
                                   ("seeded", Json.arr (seededCases.map seededJson).toArray),
                                   ("review", Json.arr (reviewCases.map reviewJson).toArray),
                                   ("flags", Json.arr (flagCases.map flagJson).toArray),
                                   ("dispositions", Json.arr (dispositionCases.map dispositionJson).toArray)]

end AssessmentVectors

#eval IO.println ("VECTORS " ++ AssessmentVectors.document.compress)
