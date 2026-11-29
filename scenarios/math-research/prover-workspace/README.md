# Prover workspace

Agent Manager grants the prover write access to this directory in its protected sandbox. Use it for Lean drafts and small experiments. The workflow returns proof text and checkpoint text to `math-research`, which records the attempt and checks any candidate in an independent worker. See [agent rule R6](../../../docs/agent-system/RULES.md#the-ten-rules).

The outer workspace sandbox lets the Codex process reach its subscription provider. Codex denies network access to its command tools and disables external tool transports. Workspace Sandbox enforces the draft directory's write grant.

Copy the registered target into `Draft.lean` in this directory. Append an `example : MathResearchTarget.Goal :=` followed by the candidate term. Use the installed pinned profile for local diagnostics.

```bash
profile=$(resource-mathlib profile inspect --json) &&
lean_bin=$(jq -er 'select(.ready) | .lean' <<< "$profile") &&
lean_path=$(jq -er '.lean_path | join(":")' <<< "$profile") &&
LEAN_PATH="$lean_path" "$lean_bin" Draft.lean
```
