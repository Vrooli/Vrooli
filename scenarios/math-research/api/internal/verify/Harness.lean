import Lean
import MathResearchTarget

open Lean Elab Command

/-- Parse the draft as one term. It cannot supply new top-level commands. -/
elab "#math_research_proof" : command => do
  let body ← liftIO (IO.FS.readFile "/candidate-input/Proof.lean")
  let parsed ← ofExcept (Parser.runParserCategory (← getEnv) `term body "Proof.lean")
  let term : TSyntax `term := ⟨parsed⟩
  let name := mkIdent `MathResearchProof.result
  elabCommand (← `(theorem $name : MathResearchTarget.Goal := $term))
