# Prover workspace

Agent Manager grants the prover write access to this directory in its protected sandbox. Use it for Lean drafts and small experiments. The workflow returns proof text and checkpoint text to `math-research`, which records the attempt and checks any candidate in an independent worker. See [agent rule R6](../../../docs/agent-system/RULES.md#the-ten-rules).

The outer workspace sandbox lets the Codex process reach its subscription provider. Codex denies network access to its command tools and disables external tool transports. Workspace Sandbox enforces the draft directory's write grant.

From this directory, prepare a Lake project from the reviewed target file.

```bash
python3 prepare.py /path/to/Target.lean draft
cd draft
lake build MathResearchTarget
lake env lean Draft.lean
```

Replace the placeholder in `Draft.lean` with a candidate term. Open the draft directory in a Lean-enabled editor for goal states and diagnostics. For local lemma search, use `exact?` on an open goal or `#check` for a named lemma. Keep exploratory commands outside the term you return.

Pass `--proof /path/to/Proof.lean` to start with an existing term. Keep the target file intact so draft diagnostics apply to the registered goal.

The generated `lean-toolchain` selects Lean and Lake through Elan. Lake uses the selected profile's prebuilt libraries and source paths for editor navigation. It builds the draft's own modules without writing to the profile cache. Use the default `v4.33.1` profile for a draft you intend to submit to the receipt checker. Pass `--profile v4.36.0` to try the same target under the comparator profile. The workspace records local cache paths, so rerun `prepare.py` with the original target and term if you move to another machine.

Use the scenario's [independent comparator](../README.md#compare-a-candidate-independently) to audit a completed proof. To exercise accepted and rejected verdicts, run `MATH_RESEARCH_TEST_COMPARATOR=resource-mathlib go test -count=1 -v ./internal/verify -run '^TestOfflineComparator$'` from the API directory.
