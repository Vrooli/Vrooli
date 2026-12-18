import Lean

private partial def copyExport (src : IO.FS.Handle) (dst : IO.FS.Handle) (n : Nat) : IO Unit := do
  let data ← src.read 65536
  if data.isEmpty then return
  let total := n + data.size
  if total > 268435456 then throw (IO.userError "export exceeds 256 MiB")
  dst.write data
  copyExport src dst total

-- Match Lake.Check.compareIt's export roots in the pinned Lean release, including
-- the kernel primitives whose definitions the comparator checks on both sides.
private def exportRoots : Array String := #[
  "MathResearchProof.result", "propext", "Classical.choice", "Quot.sound",
  "Quot", "Quot.mk", "Quot.lift", "Quot.ind",
  "Nat.add", "Nat.sub", "Nat.mul", "Nat.pow", "Nat.gcd", "Nat.div", "Nat.mod",
  "Nat.beq", "Nat.ble", "Nat.land", "Nat.lor", "Nat.xor", "Nat.shiftLeft",
  "Nat.shiftRight", "String.ofList", "Char.ofNat", "List", "eagerReduce",
  "Nat", "String", "String.mk", "Char", "optParam", "autoParam", "semiOutParam", "outParam"
]

def main (args : List String) : IO UInt32 := do
  match args with
  | [moduleName, fileName] =>
    let child ← IO.Process.spawn {
      cmd := "leanexport"
      args := #[moduleName, "--"] ++ exportRoots
      stdout := .piped
    }
    IO.FS.withFile fileName .write fun file => copyExport child.stdout file 0
    child.wait
  | _ => throw (IO.userError "expected module and output file")
