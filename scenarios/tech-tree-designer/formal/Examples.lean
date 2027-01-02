import Compass
open Compass

namespace LearningSystems

/-! Synthetic annual USD, one market dictionary. Three apps join Seat access.
Calibration is unresolved. A falsified duplicate row cannot raise the total. -/
def ids := ["Equipment", "Seat access", "Calibration", "Maintenance"]
def budget : String → Nat
  | "Equipment" => 1800000
  | "Seat access" => 1600000
  | "Calibration" => 2150000
  | "Maintenance" => 1300000
  | _ => 0
def posted : String → Option Nat
  | "Equipment" => some 6000
  | "Seat access" => some 4000
  | "Maintenance" => some 0
  | _ => none
def seat : Scope := fun k => k == "Seat access"
def equipment : Scope := fun k => k == "Equipment"
def selected := either equipment (either seat (either seat seat))

theorem distinctPools :
    units budget selected ids = 3400000 ∧
    paid budget posted selected ids = some 10000 ∧
    paid budget posted seat ids = some 4000 ∧
    paid budget posted (fun _ => true) ids = none ∧
    paid budget posted (fun k => k == "Maintenance") ids = some 0 ∧
    paid budget posted selected ("Seat access" :: ids) = none ∧
    paid budget (fun _ => some 1600001) seat ids = none := by decide

/-! The selected path is a serial queue starting at week zero.
Both Turn Queue and Handoff Log must be complete before Instructor Desk. -/
def broker : Job := ⟨"Lease Broker", [], 0, 4⟩
def queue : Job := ⟨"Turn Queue", [broker.id], 4, 5⟩
def logEntry : Job := ⟨"Handoff Log", [queue.id], 9, 3⟩
def desk : Job := ⟨"Instructor Desk", [queue.id, logEntry.id], 12, 7⟩
def route := [broker, queue, logEntry, desk]

theorem schedule :
    valid route = true ∧ route.map finish = [4, 9, 12, 19] ∧
    ready [some 9, some 12] = some 12 ∧ ready [some 9, none] = none ∧
    valid [broker, queue, logEntry, {desk with start := 9}] = false ∧
    valid [broker, queue, desk] = false ∧
    valid [{broker with requires := [desk.id]}, queue, logEntry, desk] = false := by decide

/-- Week 19, net mode before direct cost, default stress curve.
Rates come from the browser model, not from a prediction theorem. -/
theorem weeklyGain :
    gains 0 [149065, 262276, 278708] = 278708 ∧
    gains 262276 [278708] = 16432 ∧
    gains 278708 [149065, 278708] = 0 := by decide

def target : Revision := ⟨"Learning systems", 1, "Turn Queue", 2, 1⟩
def evidence := rehearse target 7 true

theorem localReview :
    classify target 5 none = .proposed ∧
    classify target 7 (some evidence) = .validatedMock ∧
    classify target 7 (some (rehearse target 7 false)) = .rejected ∧
    classify target 7 (some {evidence with lost := .passed}) = .incomplete ∧
    classify target 8 (some evidence) = .stale ∧
    classify {target with worldRevision := 2} 7 (some evidence) = .stale ∧
    classify {target with draftRevision := 3} 7 (some evidence) = .stale ∧
    classify {target with contractRevision := 2} 7 (some evidence) = .stale := by decide

end LearningSystems
