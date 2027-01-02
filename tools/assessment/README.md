# Assessment

One derived view over `tools/deliverable-records` that answers, without waiting on the operator:

- **What is each version's number**, per aspect and overall, and who decided it?
- **Which critics have earned the authority** to decide?
- **What should be improved next, and who owns it?**

The deliverable records own every judgement (operator verdicts and critic/check critiques). This tool reads them,
applies the rules proved in [`Assessment.lean`](Assessment.lean), and routes each open finding to the owner that can
change it. It writes no judgements of its own and keeps no second ledger: a rating you give in a studio is recorded
once, in the owner's `.deliverables` record, and every studio and research climb reads it from there.

## Why it exists

A studio review surface records *what the operator and the critics said*. The research model reads those records to
drive a climb. Neither answers the agent's question: *given all this, what do I do next, and what do I change?* This
tool is that answer. It is the sensor the improve skills run, so an agent can hillclimb a deliverable without the
operator in the loop.

## The model (and what is proved)

Scores are `0..10`. Each aspect of a version is judged by three kinds of sensor, strongest first:

| Sensor | Source | Effect |
|---|---|---|
| `operator` | the operator's verdict | final say; outranks every critic and check |
| `critic` | a scored blind brief (`judge: critic:<id>`) | the number, when its earned trust is at or above the floor |
| `check` | a mechanical conformance reading (`score`, `pass_at`) | a failing check caps the critic's number |

The number for an aspect is the operator's, else a critic's capped by any failing check, else — when only checks ran — the
weakest conformance they measured. A number is **confident** (able to close work or raise a bar) only when the operator
gave it or a calibrated critic gave it with no failing cap. A provisional number (a low-trust critic, a failed check, or
a check-only floor) may steer the next attempt but can never close. `Assessment.lean` proves, and `check.py` audits:

- the operator's number outranks any critic or check;
- a failing check caps a critic's number, and a capped number is never confident;
- an untrusted critic's number is never confident;
- when only checks ran, the number is their weakest conformance and is never confident;
- a confident number is the operator's or a calibrated critic's uncapped number;
- an unknown aspect means no sensor ran, so the next move is sensor work — the loop never waits on the operator;
- critic trust never rises over a run of calibration steps, and enough disagreements bring any start below the floor;
- a maker's own judgement is never admissible;
- while a sensor needs work, at least one move of a window is reserved for sensor work, and the two allocations fill the
  window exactly (the sensor reserve);
- a critic calibrated on planted defects found at least four fifths of at least three of them;
- a finding closes only when verified by someone other than its fixer, and a process finding also names an owner;
- a related-work flag stays open until the owner dismisses it or the target's own aspect number is confident — a
  provisional number never closes a flag — and a flag carries no score, so it never enters the number;
- an operator finding stays open through `opened` and `revising` and closes only on `applied` or `declined`.

The Python engine (`assessment.py`) is held to the model by replaying [`vectors.json`](vectors.json), which
[`Vectors.lean`](Vectors.lean) prints. A rule changed in one place without the other fails `test_assessment.py`.

## The declared registry

Every sensor and every improvable owner is data, so the pipeline is extended by adding a record, never by editing the
engine.

- [`sensors.json`](sensors.json) declares each `critic:` and `check:` (its class, the kinds it serves, a check's
  `pass_at` and its `builtin`), the trust rule (`floor`, `min_orders`, `prior`), the sensor `reserve` (`share`, `slots`),
  and the default owner per deliverable kind. A skill or tool default is more specific than a studio and is kept; a
  scenario default yields to the studio that *owns* the version's home when the two differ, so a video-studio recording
  registered as `walkthrough` routes to `video-studio`, not the page studio the kind names. A kind with no declared
  default falls to `fallback_owner` (the `assessment` tool), so a finding is never unrouted: a kind that declares no
  sensor or owner is a registry gap owned by the tool that holds the registry. Proved in
  [`Assessment.lean`](Assessment.lean) (`routedHasOwner`).
- [`owners.json`](owners.json) declares each improvable owner: a `skill`, a `tool`, a `scenario`, or a `process`, with
  the path to change.
- [`checks.py`](checks.py) implements the built-in mechanical checks (`bytes`, `tokens`, `substance`, `detect`).
  A `bytes` floor is `512` for a binary artifact and `40` for a text one (a good cold email is short by design); a
  sensor may override it with a declared `floor_bytes`. Deeper, studio-owned checks are declared with a `command` and
  run by that studio.
- [`critics.json`](critics.json) declares each critic's *runnable brief*: the `command` to run over a version's file and
  the `fixtures` to calibrate it on. A fixture is either `text` or a `generate` command (with `{out}`) that produces a
  media file — the film fixtures are generated with ffmpeg. A critic with no entry cannot be calibrated automatically.
  A brief **abstains** (exits non-zero) on an artifact it cannot read — a video with no `ffprobe`, a non-HTML file for
  the web critic — so a missing tool or a wrong format never records a zero for something the critic never saw. Four
  critics ship calibrated: `prose-reader-v1` (7/7), `book-reader-v1` (4/4), `film-viewer-v1` (3/3) and
  `web-reviewer-v1` (7/7).
- [`calibration.json`](calibration.json) is the planted-defect calibration the engine loads, so a critic earns authority
  without the operator.
- [`aspects.json`](aspects.json) declares the aspect vocabulary by deliverable kind, so a finding names the same aspect
  everywhere; an undeclared kind falls back to the default.

The `detect` check scores how human a prose draft reads with the local
[`packages/prosedetect`](../../packages/prosedetect) detector: it flips the
detector's AI-likelihood into a `0..10` humanlike score, and it **abstains**
(returns nothing) below the detector's minimum length so a too-short draft is
never graded as passing. It skips cleanly on a host with no `prosedetect` binary
(set `PROSEDETECT_BIN`, or build `packages/prosedetect/prosedetect`); set
`PROSEDETECT_CALIBRATION` to use a fitted calibration instead of the shipped
prior. The declared sensor is `critic:check-detect`, owned by `prose-studio`.

A critic earns authority from operator orderings; with too few, it earns it from planted defects instead, so calibration
never waits on the operator. [`calibrate.py`](calibrate.py) runs a critic's declared brief over its fixtures, counts the
planted defects it finds, and writes [`calibration.json`](calibration.json), which the engine loads — a critic that finds
at least four fifths of at least three planted defects is trusted with no operator. `assessment.py critique` then runs the
brief over the real versions and records its score, so a draft's number becomes confident on its own. A judge that is not
declared is a critic that can never decide anything, so a new sensor must be added before it can close work. A finding
that names an unknown owner is surfaced as a data gap, never silently dropped.

A **failed check is a gate on the whole version**: the engine injects each failed check into every aspect, so a defect in
one aspect caps a critic's number for any other. A passing check is not a cap.

## Commands

```sh
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> trust --json
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli index --json            # the portfolio, by owner
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli run --dry-run           # the declared checks, no writes
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli run                     # run them and record readings
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli critique                # run the declared critic briefs
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli loop                    # run checks + critics, then show what is open
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli critics                 # each critic's authority and disagreements with the operator
python3 tools/assessment/calibrate.py --critic critic:prose-reader-v1                   # calibrate a critic on planted defects
python3 tools/assessment/assessment.py sensors | owners
python3 tools/assessment/check.py                       # prove the model, audit axioms, compare vectors
python3 -m pytest tools/assessment                      # replay the model against the engine
```

`index` groups every open finding by improvable owner, separates operator-review deliverables from process records, and,
for an owner with sensor work, gives the window split the reserve rule requires (`sensor_moves` / `deliverable_moves`).
`run` executes each declared `builtin` check (a `command`-based check is run by its owning studio), writes the raw
reading beside the version under `.deliverables/<id>/<v>/checks/`, and records it as a `critic:` verdict — so a version
with a recorded reading moves off *unassessed* with no operator and no model. It is idempotent: re-running an
unchanged reading changes nothing. A *corrected* reading — a fixed check, or a changed file — is a new ref
(the scorecard name carries a digest of the reading), so it is recorded as the latest reading and supersedes the
stale one instead of being skipped as already recorded.

`worklist` rows carry `severity`, `finding`, `owner`, `owner_kind`, `action`, `deliverable`, `version` and `evidence`.
Run [`book-studio-improve`](../../scenarios/book-studio/skills/book-studio-improve/SKILL.md) or a sibling improve skill
to act on them.

## The loop, end to end

1. A studio records an operator verdict or a critic critique in the owner `.deliverables` record (per `aspect`, and an
   `owner` for process feedback).
2. `assessment.py worklist` reads those records and routes each open finding to its owner.
3. The improve skill changes that owner (a skill, a tool, a style) or produces a new version, then records the owner
   disposition.
4. The research climb reads the same records through
   [`model_collectors/deliverables.py`](../../scenarios/research-desk/skills/research-coordination/scripts/model_collectors/deliverables.py);
   no second ledger exists, so the studio number and the climb number cannot drift.

## Boundaries

- Whether a judgement is true is outside the proof; the records carry the source and the time.
- The engine never records a judgement, approves a version, or decides editorial content.
- The maker of a version never judges it; a critic's source is a filled scorecard, not the maker's own tool.
