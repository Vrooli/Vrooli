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

Replace the placeholder in `Draft.lean` with a candidate term. Open the draft directory in a Lean-enabled editor for goal states and diagnostics.

Pass `--proof /path/to/Proof.lean` to start with an existing term. Keep the target file intact so draft diagnostics apply to the registered goal.

The generated `lean-toolchain` selects Lean and Lake through Elan. Lake uses the selected profile's prebuilt libraries and source paths for editor navigation. It builds the draft's own modules without writing to the profile cache. Use the default `v4.33.1` profile for a draft you intend to submit to the receipt checker. Pass `--profile v4.36.0` to try the same target under the comparator profile. The workspace records local cache paths, so rerun `prepare.py` with the original target and term if you move to another machine.

## Look up premises locally

Use `exact?` on the concrete open goal in `Draft.lean` to ask Lean for a complete proof in its current context. If the goal needs a lemma with outstanding hypotheses, try `apply?`. Inspect the suggestion, write the explicit term or tactic, and rerun the draft check.

Use `Premises.lean` for `#check` with a qualified name and `#find` with the shape of a conclusion. After building `MathResearchTarget`, run `lake env lean Premises.lean` from the draft. Both commands use the selected profile and the target's imported declarations. `#find` uses `_` for an independent hole and repeated `?name` holes for expressions that must be the same. It returns up to 20 matching declarations with their types. If the query is too broad, add a type, a function name, or a repeated hole. An empty result describes that pattern in the imported environment. An elaboration error usually calls for more type information or a module import in the scratch file.

For a target that already imports `Mathlib.Combinatorics.SimpleGraph.Diam`, search for a bound by radius or eccentricity.

```lean
#find SimpleGraph.radius ?G ≤ SimpleGraph.eccent ?G _
#find SimpleGraph.edist ?G ?u _ ≤ SimpleGraph.eccent ?G ?u
#check SimpleGraph.radius_le_eccent
#check SimpleGraph.edist_le_eccent
```

To find a premise by a name fragment, search the relevant module in the pinned Mathlib source tree. The first entry of the generated Lake project's `LEAN_SRC_PATH` is that tree.

```bash
lean_sources=$(lake env printenv LEAN_SRC_PATH)
rg -n -m 10 '^(theorem|lemma) .*abs_det_fderiv_smul' \
  "${lean_sources%%:*}/Mathlib/MeasureTheory/Function/Jacobian.lean"
```

For a change-of-variables premise, run this in `Premises.lean`. Add the import at the top if the target does not already import the module.

```lean
import Mathlib.MeasureTheory.Function.Jacobian

#check MeasureTheory.integral_image_eq_integral_abs_det_fderiv_smul
```

Check the lemma's hypotheses and conclusion in context before using it. For example, the Jacobian premise requires a measurable set, a within-set derivative, injectivity on the set, and an additive Haar measure. An import added to `Premises.lean` only affects exploration. A submitted term must elaborate with the target's registered imports. Keep `#check`, `#find`, and exploratory imports in the scratch file. The draft checks and premise searches use cached files and work with network access denied.

From `prover-workspace`, run `python3 test_premises.py -v` to exercise the examples in a network-isolated draft. Set `MATH_RESEARCH_TEST_PROVER_PROFILE=v4.36.0` to run the same test against the installed comparator profile.

## Audit a complete proof

Use the scenario's [independent comparator](../README.md#compare-a-candidate-independently) to audit a completed proof. To exercise accepted and rejected verdicts, run `MATH_RESEARCH_TEST_COMPARATOR=resource-mathlib go test -count=1 -v ./internal/verify -run '^TestOfflineComparator$'` from the API directory.
