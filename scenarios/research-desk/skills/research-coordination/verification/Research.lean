import Kernel
import Generated
import Readings
import Climb
import Shapes
import Pace
import Money
import Plan
import Tiers
import Moves
import Items
import Operator
import Closure
import Interventions
import Workstream
import Supervisor
import Certificate
import ItemStates

/-
The research model's rules (docs/concepts/MODEL.md), proved once and checked on every status.

The rules live in the modules of `Research/`, one per concern; this root imports them all. `model_verify.py` compiles
the plan kernel (tools/plan-kernel/Kernel.lean) and every module from source, in import order, then appends one frozen
summary of a `STATUS.json` (or of a window plan) to this file as a `Snapshot`: every workstream's facts with the rung,
move, finish state, calibration and bar verdict the evaluator claimed, every recipe currency total with its parts, the
reference tiers and the recorded moves. `certificateValid` (Research/Certificate.lean) re-derives each claim from the
facts and the kernel decides it. The rules every plan shares (unknowns propagate, currencies never add, stale is
unknown, projections, behind and at risk, the order of work, what a level needs) are the plan kernel's, imported,
never restated here. The vocabulary and constants are generated from references/research-rules.json
(Research/Generated.lean).
-/
