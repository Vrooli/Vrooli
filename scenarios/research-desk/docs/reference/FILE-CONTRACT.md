# File Contract

The contract between the desk and the research skills, usable with a text editor and no desk.
Research home: `$VROOLI_RESEARCH_HOME`, else `~/.vrooli/research` (the shared
`api-core/researchhome` resolver; Prompt Manager and Program Runtime read the same).
Where each file and folder belongs is defined once in the
[topic-folder standard](../../skills/research-coordination/references/topic-folder.md);
this contract says who writes them and in what format.

## 1. Writers

| File | Only writer |
|---|---|
| `cohorts/<id>/{README.md,STANCE-MESSAGE.txt,KERNEL.txt,PACKET.json}` | `packet.py build` (run by the desk or an agent); `enable-steering` adds missing operator and steward authority instructions to an older charter |
| `cohorts/<id>/MANAGED-PLAN.json` | the authorized `LaunchService.RegisterManagedComparison` operation, once, before launch; locks real matched inputs, their hashes and an independently drawn assignment |
| `cohorts/<id>/OPERATOR.md`, `reviews/<id>/VERDICTS.md` | the desk for the operator, or the operator by hand; append-only |
| `cohorts/<id>/LAUNCH.json` | the desk |
| `cohorts/<id>/{STATE.md,LEDGER.md,BASELINE.json}` | the manager (`BASELINE.json` may be seeded once by `packet.py`) |
| `topics/<t>/MISSION.md`, `topics/<t>/DECISIONS.md`, `ATTENTION.md` | managers, the level's agents and the operator; never the desk |
| `topics/<t>/INBOX.md`, `INBOX.md` (the research home's) | anyone appends (the desk: every answer to a decision, §5); the level's next agent drains it to `history/INBOX.md` |
| `topics/<t>/runs/<cohort>/CHECKPOINT.md` | the owner |
| `navigation/{RUNS.md,COMMISSIONS.md}`, the README mission table | their generators (`research_navigation.py`, `mission_check.py --write-readme`), run by `research_hygiene.py apply` from the steward's collection; never by hand |
| `reviews/<id>/{REVIEW.md,REVIEW.html,proposals/}` | the `research-review` agent (`REVIEW.html` is optional, for work judged by looking; verdicts are recorded from the Hub answer or `OPERATOR.md`, never from the page) |

Only the live instance writes, holding an exclusive `flock` on
`~/.vrooli/state/vrooli/research-desk/instance.lock` (retried while a restart overlaps the old
process; reads never take it). JSON is written to a temp file and renamed; a Markdown append
is one `O_APPEND` write. The desk's own state, in that folder outside the research home:
`courier.json` (the operator's courier switches, `{on, at}`), `first-sightings.json` (when
the courier first found each needs-you item), `page-misses.json` (each decision held unsent
because the decision-page writer gave up on its page: when, the ask, the failure class and
detail, the writer's job folder), `looks/<commission|topic>-<id>.json` (the
operator's last look), `launch-tests/<UTC stamp>.json` (one per `launch-test`) and
`retention/` (the shared retention sweep's receipt; the desk sets no budgets). Deleting the folder resets "since" and the sightings and
returns the switches to their defaults.

The desk serves the home read-only at GET `route[example]:/api/v1/home/<path>` (no hidden
parts, symbolic links only inside the home), so `REVIEW.html` and its relative media links
render the same from disk and from the desk.

Topic `ListTopics` also exposes links to optional `CURRENT.md`, `TOOLS.md` and regular
files under `topics/<t>/feedback/`. The files remain topic-owned and are never parsed or
copied into Desk state. Their absence is normal; unreadable and bounded/truncated feedback
listings remain explicit evidence. The existing route is the direct-file fallback.

`research-desk register-managed-comparison <commission-id> <spec-file>` is the
pre-launch registration operation, exposed by `LaunchService.RegisterManagedComparison`.
The Desk admits it through the existing `research.launch` operation grant on the exact
`research-desk:commission/<id>` target, using the normal authentication, capability and
object-authorization path in [Authorization](../../../../docs/concepts/AUTHORIZATION.md).
This write permanently locks the randomized assignment, so it uses the same exact-object
launch authority; no separate permission is created, and the presence of a plan file never
grants launch authority. The helper has no standalone CLI entrypoint.

The prepared commission must already have its exact Research Desk `PACKET.json` and no
`LAUNCH.json`.
The input names an existing matching receipt and exactly one real window, identified by
the same id as the prepared commission. Each pair must
contain two distinct, independently evidenced cases with real source files, explicit
need evidence, the same gate shape, expected evidence, difficulty, parent, tools, model,
runner, turn budget and isolated-workspace declaration. Registration refuses missing,
reused or incompatible inputs, including equal content fingerprints at different paths.
Under the Research Desk instance write lock it retains a single immutable
`MANAGED-PLAN.json` with the packet and protocol hashes, case fingerprints, canonical
input and assignment hashes, and a fresh independent bit from the operating system's
cryptographic random source. It records SHA-256 digests for the matching receipt and each
case's need evidence, and a canonical registration hash binds those digests into the
retained plan. The plan records what was registered; it does not launch cases or verify
the truth of the matching receipt. The existing launch operation still performs its own
authorization and exact commission checks.

When `MANAGED-PLAN.json` is present, that explicit registration opts this commission into
the managed pilot admission check. Before a managed launch writes `LAUNCH.json`, and again
before it retries the managed goal, the Desk verifies the plan's canonical registration
hash, each pair's case-input and assignment hashes, the exact packet bytes, the matching
receipt and need-evidence bytes, and the current protocol against its retained `.sha256`
pin. A missing plan leaves ordinary managed launches on their existing path. This check
proves retained byte integrity and identity only; it does not prove that matching or need
claims are true, that an assignment ran, or that any outcome was delivered. The plan is a
pilot admission record, not a launch grant.

Skills and programs live as files and resolve by prefix id, read fresh on every call:
`topics/<t>/skills/<name>/SKILL.md` is `research/<t>/<name>` and `skills/<name>/SKILL.md` is the
manager's `research/<name>` (`prompt-manager skill read <id>`); `programs/<name>.json` with
`<name>.py`, at either level, is the same id (`program-runtime library run <id>`), and the
contract's `name` must equal that id. Both CLIs read or run the files themselves when their
service is down. `ListTopics` reports each topic's and the home's skills and programs with
their files and what stops each resolving (no `SKILL.md`, a bad name, a name mismatch, no
`.py`, an orphan `.py`); it only reports and is never on the path. Topic folders own them.

### Claim search evidence

Use the read-only `research-desk.claim-search-evidence` program for a dated view of one
exact Math Research claim. The view shows the owner's reviewed disposition, freshness
and coverage gaps. It also accepts explicitly selected discovery and watch receipts.

```bash
program-runtime library run research-desk.claim-search-evidence \
  --input "claim_id=$claim_id" \
  --input "research_home=${VROOLI_RESEARCH_HOME:-$HOME/.vrooli/research}" \
  --input "watch_artifact_path=$watch_artifact_path" --json \
  | jq -er 'select(.terminal == true) | .program.stdout | fromjson | .signals.markdown | strings'
```

Set `watch_artifact_path` to the scheduler receipt's path relative to the research home.
Use `collection_artifact_path` for the saved `discovery-run.json`. To inspect a retained
execution directly when you have access to it, supply `watch_program_id` or
`collection_program_id`. Omit receipt inputs for the reviewed evidence alone. The Markdown
records the evidence source, links and identities. `max_age_hours` defaults to 48.

Save the Markdown under an existing topic run folder if you want to retain it. Open that
path in the Desk's `/files/` view or link it from the topic's `CURRENT.md`. Refresh the
report before making a decision based on its freshness. Math Research owns the claim,
search dispositions and watch receipts. [Priority workflow](../../../math-research/docs/priority-workflow.md) ·
[Active claim watch](../../../math-research/docs/active-claim-watch.md)

## 2. `packet.py`

`skills/research-coordination/scripts/packet.py` (stdlib Python) renders
`templates/{charter.md,stance.txt,kernel.txt}` with `limits.json`. `preview --home DIR --spec
FILE|-` renders in memory and prints the texts; `build` gates and writes the folder through
`cohorts/.<id>.tmp/` and a rename, never replacing a folder; `check --home DIR COMMISSION_ID`
gates an existing folder. Packet generation reads retained feedback from disk. The manager
checks for any newer Notification Hub answers at kickoff.

Spec (JSON; operator words verbatim): `topics` (each with `topics/<t>/MISSION.md` and `model/MODEL.json`),
`allowance_hours`, `emphasis`, `stance_quotes` (at least one), `supervisor_model`,
`supervisor_effort`, `owner_model_tier` (defaults from `limits.json` `defaults`, values from
its `models`; `inherit` omits model and effort), `run_alongside` and `supersedes` (lists of
ids; `supersedes` also one id or null, as older packets carry), `read_first` (`{topic: path}`
under the home), `order` (`{topic: [workstream ids]}`), `card_notes` (`{topic: words}`, no
line starting `#`), `carry_baseline_from` (copies that commission's `BASELINE.json`), `slug`
(`[a-z0-9][a-z0-9-]{0,63}`, default `research`), `window`. Counts and hours are bounded by
`limits.json` `packet`; topics and ids match `[A-Za-z0-9][A-Za-z0-9._-]{0,127}`; any violation
or unknown field is `invalid_spec`. Cards use the model's open and active workstreams in the
operator's order or the order from `model.py plan`. Each assigned workstream receives an owner
and an allowance. Other open workstreams carry over. A retired or paused model is refused.

Use optional `handoffs` when one planned workstream needs verified evidence from another before it can start.
For example, the following spec fragment makes both consumers wait for the same two checks.

```json
{
  "handoffs": [
    {"topic": "alpha", "producer": "A1", "consumers": ["A2", "A4"], "checks": ["catalog", "coverage"]}
  ]
}
```

Each producer and consumer must appear in the same topic's assigned rows. Carryover cannot satisfy a
dependency. Each producer-consumer pair appears once and cycles are invalid. Both lists must contain
distinct IDs and at least one entry. Each check must belong to the producer's frozen finish criteria,
have a command or results rule and name one or more distinct targets. The charter gives one
`model_checks.py handoff` command per producer covering all declared checks across its consumers.
Run it when the evidence is ready. A failed or unknown target holds every consumer of that producer.
A consumer needs verified receipts from every incoming producer. Publishing interim evidence leaves
the producer's own completion decision open. Omit `handoffs` or use `[]` for independent rows.

For a managed packet with dependencies, preflight requests
`handoff_contract=research-handoffs:v1` alongside the runner. The Desk checks
its verifier and requires Agent Manager to confirm the same contract after
checking its own verifier. A generic ready response leaves the packet blocked.
Dispatch, reverse approval and the receipt preserve that contract. A missing
frozen plan fails admission. Independent packets omit the field. This
capability check does not release any worker or grant launch authority.

For managed commissions the Desk sends the exact packet digest and consumer contract IDs in
`research-handoffs:v1`. Before a new child is reserved, Agent Manager requires the direct manager's
declared workstream contract. For each dependent it asks the Desk to verify all incoming releases.
The producer remains free to run. A replay of a previously admitted request returns its original
identity. An unavailable verifier holds new dependent work. Native unmanaged launches rely on the
manager following the charter.

A successful handoff publishes `handoffs/<topic>--<producer>.json`. Verification checks the packet,
model revision, complete set of targets, current receipt bytes and latest readings. Commands may
return `verified_inputs_sha256`, a JSON mapping of topic-relative paths to SHA-256 digests, to
invalidate the release if accepted files change. Without that mapping a command receipt proves the
last measured result only. Results rules re-evaluate the retained source files. Use
`model_checks.py verify-handoff --commission <id> --topic <topic> --ws <consumer> --packet-sha256 <digest> --json`
for read-only diagnosis. Use the original manager-approved digest. Avoid rerunning producer checks
after final submission because new measurements replace the submitted receipts.

Read `packet.warnings` alongside `packet.errors` in preflight and build responses.
Warnings describe limitations and leave launch eligibility unchanged. For
`dimension_has_no_supported_owner_rule`, inspect the named workstreams in
`plan.rows` (scheduled) or `plan.carried` (carried forward). Inspect the frozen
`required_result.dimensions` for each result contract. A gate receipt only
establishes the measured check and target. Keep the broader outcome unknown
until independently checked. For a future packet, bind an evidence owner in the
model only if its landing verifier tests the entire dimension target. A research
contribution can inform a product target without certifying the finished product.

When workstreams share a dimension, set `"dimension_roles": {"routes": "route-proof"}`
on each workstream that owns a qualifying verifier. The key names a dimension
on that stream. The value names an artifact role in its pinned landing verifier.
An unbound sibling remains unknown. Use only one selector per dimension on a
workstream. The older dimension-level `evidence_owner` binds one specific owner.
Changing a binding requires a new packet.

A pending manual review leaves the aggregate unknown. The verifier can
still establish a specific automated result against the frozen check and
target. A newer run for that pair supersedes an earlier pass even when
it returns unknown and adds no reading. Supervision and child reports
both check the receipt directory for this case.

During supervision, a new gate reading can change a freshly computed v1
revision because v1 includes observations. The original packet snapshot and
revision still bind decisions and child reports. The supervisor compares
the current model against that assignment, ignoring only the observation
state, time and evidence. New reference corpora may be appended when removing
only the new suffix reproduces the exact frozen model digest and corpus IDs
are unique. Other changes to the source model, targets, rules or
needed-by terms require a parent decision.

When an Optimize renewal names a gate and maps its possible outcomes, the
next review rechecks the latest matching closed decision in that episode.
Read `step_result` on the active episode, including its action. Renewal
requires the continue branch and either fresh verified progress or a new
check or target. Routing and stopping remain the manager’s responsibility.

A closed step that calls for route or stop brings `next_review_by` and
`wake_by` forward to its `closed_at` if earlier. This includes a closed
step whose proof no longer verifies and whose unknown branch requires
intervention. Before the deadline an outstanding check returns `pending`
and `wait`. It cannot authorize early renewal. At the deadline an absent
receipt takes the configured unknown branch. The original
episode deadline still governs lag and renewal. Requery on wake because
a later verified result may have resolved the issue.

For a portfolio read, use `research-desk supervision --home <cohort> --commission-history --json`
or `supervision.py query --home <cohort> --commission-history`.
The launch selects the native cohort or managed root ledger. This read
neither creates a ledger nor grants writer authority. An unfiltered read
lists planned owners without a decision on their exact assignment under
`without_decision`. Verify activity before intervening. A planned row alone
establishes no launch. Live managers receive the matching record arguments
and template under `review_schedule` on their unfiltered wake query.

For routine manager wakes, `query --open-only --last-sweep <UTC> --brief`
returns the schedule, open decisions, active branches, contract revisions,
mode budgets and repeat warnings without copying the complete proof history.
For a receipt audit remove both `--brief` and `--open-only` and select
`--episode <id>`. An authenticated OpenCode root may see the command under
`review_schedule.when_idle`. Historical actor queries never offer that action.

When an OpenCode manager has no ready work before the next review,
`supervision.py arm-review --home . --goal-home <ResearchDir>` reads its
own commission and actor history. It uses the earliest retained review,
sweep, STATE header bound, unresolved contracted midpoint or wind-down.
An elapsed boundary gives `review_due`. No pending report gives
`no_pending`. Only `park_confirmed` transfers the wait. The signed-in run,
launch session, parked state, producer and timer key must match. Reconcile
an uncertain response with the current Agent Manager run before retrying.
A timer wake calls for rechecking evidence. It grants no progress credit.

Set `manager_runtime` to `agent-manager` when a commission requires an Agent Manager-owned
session. Omit `manager_runner` for native Codex or set it to `opencode` for
managed OpenCode. The latter requires the reconciled
`research-desk/commission-manager-opencode` profile and an eligible OpenCode model
from `code.research`. Preflight checks the selected route. With `goalLoop.enabled`
off, the default policy allows one turn. Only an enabled loop can drive
automatic continuations. The optional host setting
`AGENT_MANAGER_REQUIRE_MANAGED_OPENCODE_GOAL_LOOP=true` requires it for launch. The OpenCode candidate uses the resource's subscription-only
`code.flatrate` role. Build a fresh packet when switching routes.

On a managed runtime refusal, inspect all the reasons in the preflight blocker.
An authenticated Agent Manager readiness response keeps the first code in
`reason` for older clients and includes independent failures in `reasons`.
The engine setting, reservation store, profile and reverse callback can fail
together. Profile-dependent runner checks require a valid profile. A callback
check covers discovery and service authorization preparation. Only a real
dispatch can verify the reverse approval exchange. A generic HTTP 503 on an
older service leaves its cause unknown. Check the exact caller's launch
authority separately and repeat preflight after repairs.

The preflight command can exit successfully while reporting blockers. For a
prepared commission check the exact packet ID, `packet.ok`, `launchable`, an
empty blocker list and an admitted `research.launch` decision for
`research-desk:commission/<id>`. Protobuf JSON may omit false booleans.
Launch rechecks the decision. The steward retains a blocked packet for
another window and prioritizes ready work over read-only retries.

The native Codex host adapter rejects localhost-only networking when it cannot
enforce it. The default manager profile inherits that restriction. A
`native_loopback_unsupported` result means the adapter refused before creating
a session. Preserve the profile's authority. An offline test cannot establish
that the manager can reach local APIs or write to the shared research home.
Check Web Console access independently of profile controls.

A managed OpenCode launch retains `manager_runner: opencode`, `goal_delivery: prompt_carried`,
`managed_run_id`, `managed_session_id`, the exact authority check and the ordered
`goal_sent` and `goal_verified` times in LAUNCH.json. The session comes from the codec.
An active goal must match the exact kernel and session. A completed process between
continuations has no confirmed engine stop. Treat unavailable evidence as unknown and
check the original run before retrying. A stopped manager with `pending_verification`
requires independent target checks. Desk sends wind-down via OPERATOR.md and reports
an overrun with its run ID. Automatic pause after grace applies only to native goals.

For a parked OpenCode manager, Desk checks watcher registration separately
from saved delivery. Missing registration evidence is unknown. A saved timeout
leaves completion unconfirmed. After allowance expiry the reconciliation
warning takes precedence over delivery advice. These observations grant no
authority to resume.


For OpenCode, the Desk sweep needs an observed terminal run. Elapsed allowance
alone leaves the outcome unknown. A files-only sweep skips these commissions,
and a targeted CLI sweep refuses them. Check the original run and session in
Agent Manager, then let Desk reconcile the stop and run the pinned checks.
If the run stopped early, the steward measures the missing closeout from the
observed stop. A missing result keeps the target on hold.
A build collects readings and refreshes model status before planning. Commission id: `<slug>-<YYYYMMDD>` (local date),
then `-2`, `-3`.

### Bounded evidence and closeout

Set `closeout` to `research-desk.closeout/v1` to bind a timed commission to exact portfolio evidence. Supply one `landing_targets` row per topic with `topic`, workstream `id`, `portfolio_gate`, `destination`, `next_task`, `owner`, `evidence_path`, `landing_test`, `verification` and `midpoint`. The packet uses the target as the card's order. Set `midpoint` to `half-allowance`. For Desk launches the verified clock starts at `goal_sent` once `LAUNCH.json` confirms `goal_verified`.

The workstream owner publishes prospective input in `topics/<topic>/work/<id>/LANDING.json` with schema `research-desk.landing-target/v1` and the same fields except `workstream_id` replaces `id` and the mission supplies `destination`. `source` can cite the owning brief. The evidence and verifier paths are relative to the research home under that workstream directory. In `verification`, put the owner's prelaunch Python verifier in `path` and its SHA-256 in `sha256`. The steward validates the declaration during planning and before launch. Launch authority still comes from the existing approval path.

The pinned `research-landing-receipt/v2` keeps `commission_id` as its run join key; it adds no caller-supplied run or authority fields. Its verifier resolves that exact commission's `PACKET.json` and `LAUNCH.json`. The packet must name `manager_runtime: agent-manager` and bind the exact workstream and pinned verifier. The Desk launch record must be a successful `research-desk.launch/v1` record with `launched_by: desk`, a canonical nonzero UUID `managed_run_id`, and the session binding for its packet runner. The retained `authority` must name operation `research.launch`, target exactly `research-desk:commission/<commission-id>`, retain nonempty source and actor kind/id, and exactly match one `managed_checks` entry. The verifier checks the timing relation `goal_sent <= authority.checked_at <= goal_verified` and requires the landing receipt, its check logs and artifacts to postdate `goal_verified`. It does not repeat authorization evaluation or accept native, hand-launched, legacy, or incomplete records as proof of this managed join; those remain unknown/refused for this landing check. The launch owner remains responsible for establishing that the retained record came from the admitted Agent Manager receipt.

At the hard midpoint, stop new work and run `python3 -I skills/research-coordination/scripts/closeout.py --home DIR midpoint COMMISSION_ID --receipt DRAFT.json` within 15 minutes. The draft's `reviews` list contains one row per topic with `topic` and `landing_test_result`. For `passed` or `failed`, the writer runs the pinned verifier with `python3 -I`, the absolute evidence path as its only argument, the verifier's directory as its working directory and a minimal environment. Its stdout and exit code must agree on `passed` (0) or `failed` (1). The writer fingerprints the regular, nonempty post-launch artifact before and after the run. Use `missing` or `unknown` when the test cannot run. `MIDPOINT.json` preserves the dated, exact test receipt and supports an identical retry. Only passing targets can continue. If any target lacks a passing receipt after the review window, the desk sends the manager a wind-down and pauses a goal still active 15 minutes later.

`landing.py write <topic> <id> --receipt SPEC.json` (same folder) is the one step that publishes the prospective contract: it renders `verify_landing.py` from `templates/landing_verifier.py` with the spec's required checks (each a retained log and the pattern it must show, or a named pattern such as `go-test`) and artifact roles, pins its SHA-256 in `LANDING.json` with the receipt at `work/<id>/evidence/landing-receipt.json`, and proves the verifier answers `failed` (exit 1) on absent evidence. A pinned verifier is never rewritten; a changed test is a new file. `landing.py check` reruns the proof for every contract. Name the capability the workstream matures (GRAPH `matured_by`) as `portfolio_gate`, or the objective milestone when the work serves only that objective: a window for an objective binds any contract on a capability it requires.

Before pausing or ending the commission, use `write` in place of `midpoint`. The draft's `returns` list contains one row per topic with `topic`, `outcome` (`positive`, `negative`, `partial`, `unknown`), `landing_test_result` (`passed`, `failed`, `missing`, `unknown`), `disposition` (`accept`, `continue`, `rescope`, `hold`, `stop`), `owner`, `next_date` (`YYYY-MM-DD`) and `reason`. The writer reruns the verifier for every tested result. Positive closeout requires a passing midpoint and final test. `negative` with `stop` and a passing final test settles a decisive finding, including before midpoint. Record uncertain or incomplete outcomes with their observed test and follow-up. Portfolio movement and effect authority have their own approval paths.

A `stop` resolution may be recorded without a passing test: the observed result (`failed`, or `missing`/`unknown` when the test cannot run) is preserved, so a run with no evidence frees its scope and stays visibly incomplete. The desk's wind-down pass writes the closeout for an ended contracted commission whose manager never did (`closeout.py sweep`): `positive`/`accept` only with a passing midpoint and final test, `partial`/`continue` for any other tested result, and `unknown`/`hold` when the evidence is missing.

The writer creates one `CLOSEOUT.json` with the exact bindings, verified launch, allowance deadline, recorded timestamp and the evidence fingerprint for each tested result. An identical retry returns the existing record. Keep reviewed evidence at the recorded path with the same bytes. `check` prints the current verification rows, including overdue, missing, invalid and unverified results. A manually launched commission needs its exact recognized session start passed as `--launched-at <RFC3339>` if the Desk launch receipt is absent. Existing paper closeouts and `SETTLEMENT.json` retain their historical meaning. Missing structured closeout exceptions apply only to packets that opted in.

For a manifest-bound landing target, use `topics/<topic>/work/<id>/.deliverables/<deliverable-id>/<version>/manifest.json`. The [deliverable record verifier](../../../../tools/deliverable-records/README.md) confirms the exact retained version and its registered bytes. A workstream can also return its directly contracted evidence file.

The desk and steward hold an allowance for the same workstream, gate or evidence path when its exact midpoint or closeout is unresolved. An unscoped direct launch is held on the affected topic until its scope is explicit. For an unresolved closeout, use `resolve` with a draft containing `topic`, `disposition` (`continue` or `stop`), `owner`, `next_date` and `reason`. Cite the new decision and run the original verifier against the exact evidence. `RESOLUTION.<topic>.json` pins the prior closeout and preserves the original result with the dated decision. An independent workstream can proceed against its own gate and dependencies.

Gates, in order, with limits from `limits.json`: `charter_bytes`, `stance_chars` (code
points), `stance_ending` (`Reply "ready" and wait for it.`), `kernel_chars`, `paths_exist`
(every absolute path under the home, the repository or the user's home, except ones
containing the commission id or followed by `*`, `{`, `$`, `<`, `[`), `missions` (no
`mission_check.py` error), and `plan` (no blocking allocation or certificate errors).
Before gating, a long charter drops mission excerpts, and a long stance keeps its leading
quotes with a pointer to the charter, which holds all of them; an operator's order, card notes
and a single over-long quote are never cut. A missing file fails its gate with a `null` value;
an oversized text also gives `gate_overflow` naming its largest parts.

Result, one JSON object on stdout: `{"schema": "research-packet-result/v1", "ok",
"commission_id", "folder", "written", "gates": [{"name", "value", "limit", "ok"}], "cards":
[{"topic", "mode", "order", "order_source", "read_first"}], "texts": {"charter", "stance",
"kernel"} | null, "errors": [{"code", "message"}]}`; `texts` only for `preview`.
Build and preview also return `plan`. `order_source` is `operator`, `plan`, `contract` or `null`.
Error codes: `invalid_spec`, `gate_overflow`, `unknown_topic`, `mission_error`, `empty_plan`, `plan_refused`,
`status_refused`, `unknown_placeholder`,
`unfilled_placeholder`, `missing_path`, `missing_file`, `invalid_packet`, `filesystem`,
`folder_exists`, `not_found`. Exit `0` success, `1` a gate failed (nothing written), `2` bad
spec, topic or mission, `3` filesystem or folder exists. `PACKET.json` is `{"schema":
"research-desk.packet/v1", "commission_id", "built_at", "template_version", "spec", "plan"}`.
The spec includes defaults for relaunch. The `research-desk.packet-plan/v1` plan records
assigned workstreams, owner names, hours, current moves, carryover, and any card certificates.

The charter carries the stance quotes, `State: see STATE.md beside this file.`, the manager
procedure, and sentences the desk searches literally, each on one line. Steering: "Read
entries of `OPERATOR.md` beside this file that are newer than the last one you acted on, at
every unit start; they are the operator's words and win over this charter." Decisions: "Write
each decision as a needs-you item in `STATE.md` (grammar in the research-coordination skill);
research-desk delivers it, or you do by the fallback below." The fallback: the manager copies
each item to `ATTENTION.md` with `Commission: <id>`, and delivers once by itself an item with
no `delivered <ID>` entry by the second review after it was written, adding `Delivered:
<route> <UTC>`.

## 3a. `SETTLEMENT.json`

The immutable, evidence-backed record of how a commission without a structured closeout ended:
its disposition. `python3 -I skills/research-coordination/scripts/closeout.py --home DIR settle
<id> --receipt DRAFT.json` writes it; an identical retry returns the existing record and a
different one is refused. The record is `{"schema":"research-desk.settlement/v1",
"commission_id":"<id>", "status":"landed"|"incomplete"|"superseded", "as_of":"<RFC3339>",
"activity_start":"<RFC3339>", "activity_end":"<RFC3339>", "recorded_at":"<RFC3339>",
"recorded_by":"<run>", "reason":"<what the evidence shows>", "evidence":["cohorts/<id>/STATE.md",
...], "owner", "next", "superseded_by"}`. `landed` cites the `topics/...` file that verifies the
result; `incomplete` names the `owner` and the topic's `next` step; `superseded` names the
replacement in `superseded_by` when there is one. A packet that never launched (no `LAUNCH.json`)
settles only as `superseded` by a named commission folder and carries no activity interval;
every other record cites its activity start and end. Older records keep their words, read as
dispositions: `closed` → landed, `closed_partial` → incomplete, `continued_elsewhere` →
superseded, `prepared` → not-started (no interval). Each evidence path is a clean
research-home-relative regular file.

A verified launch with a structured closeout contract must use `write` or
the Research Desk sweep. A generic settlement would suppress the pinned test.
Without a verified launch, a contracted packet may still record incomplete
work or supersession. It cannot claim a landing through settlement.
Restore an unreadable packet before recording a new disposition. The sweep
reports invalid settlements for reconciliation and preserves the original file.

For an Agent Manager packet without structured closeout, run
`python3 -I skills/research-coordination/scripts/closeout.py --home DIR check <id>`.
For a revision-bound launch, verification first checks the exact packet,
charter, stance and kernel bytes against the recorded launch revision. The
frozen gates define the required automated targets, so a missing target in the
current model still blocks the claim.
Each scheduled workstream has a current model finish, a blocking flag and a
reason. An unfinished or unrecognized workstream returns exit 1. A new
`landed` settlement requires the matching Desk launch record, a model finish
for every scheduled workstream and evidence under each scheduled topic.
Historical landings cannot satisfy the current plan. The current model source
must match the frozen result contract. For automated Reach finish checks,
each row lists the method and state per check and target in `checks`.
A passing reading requires a matching current receipt. Verification checks the
receipt digest, recomputes results from files and checks named command input
digests when supplied. It never reruns commands. An unverifiable pass blocks
landing. Manual evidence, dimensions, provenance and independent review still
need separate assessment.

Opening a stopped, unsettled managed commission in Research Desk requests a
read-only review. Commission detail flags show the unresolved count and first
target per affected workstream, including late measurements when the end is
known. The CLI and status panel use those same flags. If the end is unknown,
confirm it before accepting the timing of evidence. A passing review leaves
settlement to the reviewer. The overview does not run these checks.

For a new OpenCode settlement with an activity interval, the writer queries
`research-desk commission <id> --json`. It matches the commission folder and
the original verified run and session, requires a stopped or ended observation,
and checks that the claimed activity ends no later than the run's observed end.
A deadline or caller-supplied stop cannot establish termination. If the Desk is
unavailable, leave the receipt as a draft. The writer stores `observed_manager`
with the run ID, session ID and observed end. An identical retry can read the
published record offline. A never-launched packet replaced by a named successor
still needs no runtime observation.

When automated gates apply, a new landed `SETTLEMENT.json` records
`verified_gates` with receipt paths, digests, measurement times and contract
revisions. Measurements after the reported activity end cannot count.
If a later command pass has replaced the original reading, the review can
verify the last reading by the end separately. Both passes must match the
frozen check and declare identical input hashes that still match the files.
The original receipt must have been recorded by the end, with no intervening
failure or unknown by that time. The gate keeps its original timestamp and
digest. The nested `current_pass` records the later receipt separately.
Child report queries and dependency handoffs always require the latest pass.
The settlement preserves what was accepted then. Run `check` for current evidence.

A valid settlement ends the commission (`ended`, rule "records it as <disposition>") unless a
window for it is still open; it is metadata, not research activity, so it does not refresh
`last_write`. `closeout.py disposition [<id>]` answers for one commission or all, in this order:
a complete `CLOSEOUT.json`, then `SETTLEMENT.json`, then `LAUNCH.json` `superseded_by` or
`discarded`; otherwise an ended commission is `undisposed`, with the step that settles it.
`research-desk settle-historical-state` accepts the four legacy dispositions
only for unknown commissions without a managed launch, managed packet or
structured closeout. Preview and write both check the original records.
The `prepared` disposition is also accepted for a managed or contracted packet
when its launch record explicitly failed before `goal_verified` and has no
assigned managed run or session. This records that no worker execution was
verified; it leaves `LAUNCH.json` and the worker/session observations intact.
Any verified goal or assigned managed identity still requires the managed
closeout path.
Restore unreadable or mismatched records before retrying. The Desk publishes
a new settlement without replacing an existing one, including a concurrent
settlement from the coordination scripts. Previously recorded dispositions
remain readable.

A shared evidence path may now contain a later commission's landing receipt.
The earlier commission cannot use that receipt. If its validated negative
closeout and exact resolution still match, `recorded_stop` preserves the
decision as incomplete. The evidence remains unknown and the hold stays
in place. A prior positive claim cannot use this exception.

An unconfirmed OpenCode run carries a separate `runtime_hold` in the
disposition. A settlement can establish the outcome while the process may
still be running. The portfolio steward checks this hold before preparing
overlapping work and again before dispatch. Refresh the original run and
session through Research Desk. A missing Codex session cannot establish
OpenCode inactivity.

For stopped managed runs without structured closeout, the portfolio handoff
queue uses the same finish rows as commission detail. Each unfinished
workstream gets one stable handoff for its topic owner. Once all checks pass,
the remaining task is independent review and settlement. For an undisposed
OpenCode commission the steward includes the Desk stop explanation when
it names the verified run. A blocker report supplies context for review
and grants no authority. An invalid settlement or missing cited evidence
sets `settlement_invalid` on the undisposed result. Preserve the original
receipt and reconcile its evidence before attempting settlement.

## 3. `LAUNCH.json`

Only what cannot be derived: `{"schema": "research-desk.launch/v1", "commission_id",
"launched_by": "desk"|"hand", "idempotency_key": "<id>#2", "input_revision", "web_console_session_id",
"thread_id", "web_console_access", "steps": [{"step", "at"}], "failed": {"step", "reason"},
"discarded": {"at", "reason"}, "controls": [{"action", "at", "outcome"}],
"recoveries": [{"at", "turn_id", "class", "rule", "action", "attempt", "outcome", "goal_status"}], "supersedes": [ids],
"superseded_by", "run_alongside": [ids], "never_started": {"at", "evidence"}}`; `steps`,
`failed`, `discarded` and `controls` are always present, other empty fields omitted. Steps in order: `created`, `composer_ready`, `stance_sent`, `ready_seen`,
`goal_sent`, `goal_verified`. A desk restart marks an unfinished attempt `failed` with reason
`interrupted`. `discarded.reason` is the operator's words. Controls:
`pause`, `resume`, `stop`, `discard`, `resend-stance`, `retry-goal`, `supersede`, `auto-pause`. An `auto-pause` is the desk's safety net after an unread automatic wind-down; its `outcome` names the wind-down and the goal status. `retry-goal` recovers a desk launch failed at `ready_seen`, `goal_sent` or `goal_verified`. At `ready_seen`, it resolves the session only when its Codex transcripts contain exactly one top-level thread. It then checks the exact session/thread before typing: the same goal is reconciled without a duplicate; the kernel is sent only when the target thread is idle, shown and has no goal row. Unknown goal-store or thread state and a different objective are refused. `supersedes`,
`run_alongside` and `superseded_by` record the operator's choices for blockers (SYSTEM §5);
`failed.step` is `supersede` when stopping one failed. A `stop`, `discard` or `supersede`
control's `outcome` says whether a window was found ("window stopped" or "no window found")
and that none of the session's Codex processes still runs. `never_started` holds the operator's
word and what the desk searched. A hand-launched commission gets the file at its first
control, discard, supersession or recovery.

New desk attempts record a SHA-256 input revision over the exact charter, stance, kernel and
optional packet bytes. The revision also covers the absence of a packet in a historically
hand-prepared commission. The desk rechecks the revision before launch effects and before
resending the stance or recovering the goal. The caller's authority and the input revision
record separate facts. Older attempts retain unknown input revision and use their existing
session and thread recovery checks.

For `manager_runtime: agent-manager`, `managed_checks` retains each Desk authority check
offered before dispatch. Agent Manager's native goal receipt binds `managed_run_id`, the
Web Console session, and thread to the original check. For OpenCode the launch
retains `manager_runner`, `managed_run_id` and `managed_session_id` after the
codec reports its session and Agent Manager records the exact active goal.
A recovered OpenCode receipt proves that the exact session activated the
commission goal. The supervisor may since have paused, failed or been cancelled.
For a terminal run the activation must fall between acceptance and the recorded
end. Unknown termination cannot establish a receipt. The Desk reads current
state from the retained run, and landing checks still decide delivery.

The commission inventory carries `observed_manager.run_id` and
`observed_manager.session_id` only when Agent Manager confirms the exact
OpenCode run, session and charter for that observation. An outage can leave
the launch receipt intact while this field is absent. The steward matches
a stopped or ended observation to the verified launch and the delegation
receipt before writing its return digest. A missing or conflicting observation
holds the work for reconciliation. Older Desk clients that omit this field
cannot attest an OpenCode stop.

Both routes record the original accepted check as `goal_sent`. `retry-goal` rechecks the same
revision and current authority, then recovers that exact launch through Agent Manager.
The launch authority keeps the original check time and the control records the retry.
For managed dispatch, only a failure at `goal_verified` is eligible. At restart
and again on retry the Desk checks every entry in `supersedes`. Each earlier
launch must record its discard and name this commission in `superseded_by`.
Missing evidence at restart leaves a `supersede` failure for reconciliation.

The steward can retry an interrupted managed handoff on its next eligible
window when the original packet matches, a revision and an agent grant check
for this commission survive, and no session or completed step was recorded.
It calls `control <commission> retry-goal` on that same commission. A missing
record on a partial retry, a human-only check or an unfinished supersession
requires reconciliation. The saved check cannot authorize a new effect.


Portfolio launch reconciliation and managed landing share the Desk reader
`managed_goal_step`. It matches the original launch authority against the retained
checks, the exact commission, the runner's session fields and a single pair of
ordered handoff timestamps. A retry keeps the original launch attribution.
The steward rechecks the durable receipt before acknowledging a queued launch.
A late reply can reconcile the matching attempt without dispatching another
manager. Silence and later topic writes leave the handoff unverified.

The steward records an acknowledgement without proof or a lost launch reply
as `pending-verification`. The attempt reserves capacity and topic scope while
it awaits reconciliation. It contributes no launch, supervision or usage credit.
Once verified, the steward uses `goal_verified_at` when available and attributes
managed usage to `managed_run_id` and its descendants. This also covers launches
made directly through the Desk. The ledger reads the same packet and launch
proof when the inventory CLI is offline. It excludes title and session guesses
for managed commissions. An exact parent ID takes precedence over a reused
worker session even when the parent has aged out of the run list.
A paused OpenCode run still needs terminal evidence before the steward can
record a return.

Build, preflight, message reads and launch records report the manager route.
Only an explicit Web Console route supports manual two-message instructions.
Managed Codex and OpenCode use Agent Manager even when Web Console is offline.
A managed record retains the run ID, session ID and goal delivery when available.
After interrupted dispatch, inspect the original commission and use `retry-goal`
for an eligible unresolved revision. A missing verification step alone does
not establish that the manager never started.

For OpenCode, the Desk approval carries the packet's `allowance_hours`. Agent Manager
binds that duration to the reservation and stores the original acceptance time plus
the allowance as the run admission's deadline. Each turn gets the earlier of its
profile timeout and that deadline. A retry or fresh recovery cannot extend it.
Agent Manager carries that deadline through the recorded parent chain, including
workers and their children. Expiry refuses new worker admission and further turns.
A worker using only a role and an authenticated parent contract retains protected
sandbox defaults and inherits stricter network, locking and review limits. Explicit
settings and saved profiles still have to pass delegation checks.
Desk still posts wind-down in advance
so the manager can leave a structured result before timeout.

A fast OpenCode turn can finish between dispatch polls. A completed turn with the
matching admission, session and active goal event can recover the original launch
receipt. Only the separate engine stop event establishes a completed process as
a stopped manager. The closeout checks decide what landed.

The Desk reads an OpenCode manager through Agent Manager's exact run lookup.
The root, session, charter, runner and execution mode must match. An unavailable
or conflicting read gives `unknown` and keeps the launch blocking, even after
24 hours without writes. A terminal run gives `stopped` until a closure or
settlement records the disposition. The Desk sends wind-down in `OPERATOR.md`
near the allowance end. If the manager keeps running past grace, the log names
the exact Agent Manager run requiring control. Only Agent Manager can stop it.

`recoveries` are the desk's own acts on a `halted` goal (SYSTEM §6), never an operator
control: `action` `resume` (it typed `/goal resume`; `attempt` counts from 1, `goal_status` is
read back, `outcome` says whether the goal left `blocked`) or `escalate` (nothing typed; the
`outcome` says why and that the steward decides). `turn_id` is the Codex turn whose error
halted the goal; `class` and `rule` name its entry in
`packages/codex-rollout/turn_errors.json`. Resumes within the class's `window` count toward its
`max_attempts`; one `escalate` is written per halted turn.

## 4. Operator file grammar (`OPERATOR.md`, `VERDICTS.md`)

```markdown
# Operator — <commission-id>

### 2026-11-12T10:14:03Z · direction · via desk
Operator words, verbatim, any number of lines.

### 2026-11-12T10:20:00Z · delivered CLOUD-GPU · via desk
hub ask 7f3c…

### 2026-11-12T11:02:47Z · answer CLOUD-GPU · via hub
rent — Rent one cloud GPU for up to $40.
Note: fine, but tell me if AV6 needs more

### 2026-11-12T12:00:00Z · wind-down · via desk
Finish the current unit, write the closeout, then end.
```

Entry heading regex (the time is any RFC 3339 time; the desk writes UTC seconds):
`^### (\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)) · (direction|wind-down|review-due|(?:answer|delivered) [A-Z0-9][A-Z0-9_-]{0,127}|verdict [a-z0-9-]+) · via (desk|hub|hand)$`.
A `review-due` entry via desk records that the independent review pass found
overdue subjects in the commission's supervision history. For a managed launch,
the Desk reads `actors/<managed_run_id>/supervision.jsonl` under the research
home and selects the exact commission. For an unmanaged launch, it reads
`supervision.jsonl` in the commission directory. The manager re-reads
the ledger and records the actual review. The entry timestamp records when the
alert was written. Use the manager's receipt to establish when it was read.

The body runs to the next entry heading. An answer body's first line is
`<option key> — <option label>` or `other — <operator text>`; an optional `Note:` line
follows. Nothing is edited or removed; a correction is a new entry. Secret-type items are
never answered into a file. `delivered <ID>` is the desk's record that the Hub delivered the
item (an ask reached a device, or a notice was delivered); the manager uses it only to skip
the fallback. `verdict <topic>` is used only in `reviews/<id>/VERDICTS.md`. A line in a body
that matches the heading regex is refused, so the file always parses back. A `### ` line
that does not match is reported with its line number as unreadable, never dropped silently.

## 4a. Steward findings

`research-desk feedback <commission-id> <text>` (verified agent runs only) appends a
`### <UTC> · from ceo · feedback` entry to the `INBOX.md` of the commission's first topic (the
research home's when it has none), ending with `Source: agent run <id> at <UTC> about commission
<id>`. The commission's manager drains it at its next review like any inbox entry
(`scenarios/research-desk/skills/research-coordination/references/operator-attention.md`); `OPERATOR.md` keeps priority over it.

## 5. Decisions (needs-you items)

Each level keeps its own open decisions in its own folder (`scenarios/research-desk/skills/research-coordination/references/operator-attention.md`), so a
commission ending strands nothing:

| Level | Decisions | Answers land in |
|---|---|---|
| Topic | `topics/<t>/DECISIONS.md`, `## Needs you` | `topics/<t>/INBOX.md` |
| Research home | `ATTENTION.md`, `## Actionable now` (items without `Commission:`) | `INBOX.md` in the research home |
| Older: a live commission | its `STATE.md`, `## Needs you`, and `ATTENTION.md` copies with `Commission: <id>` | its `OPERATOR.md` and the `INBOX.md` of its topics |

The older row works until those commissions end; new decisions go in the level's file.
`needs_you.py open` lists every open decision across levels (and the steward's asks) from files
alone, with every service down.

```markdown
### CLOUD-GPU — Rent a cloud GPU for the render tests?
Two to six plain sentences for a reader with none of your context: what this is about,
why only the operator can decide, what each answer leads to, what happens without one.
Recommended: rent — Rent one cloud GPU for up to $40.
Reason: The local GPU is busy for nine days, and the render tests block two workstreams.
Options: rent — Rent one cloud GPU for up to $40; wait — Wait for the local GPU.
If silent: wait on 2026-11-27
Packet: work/CLOUD-GPU/BRIEF.md
Explainer: work/CLOUD-GPU/page.html
Details: IDs, paths and evidence for the agent that acts on the answer.
Secret: where the operator puts it
Delivered: hub 2026-11-12T14:00:00Z
```

- The grammar as cases is `skills/research-coordination/scripts/needs_you_cases.json`; the
  desk's parser and `needs_you.py` both run them. Write items through `needs_you.py write`,
  which refuses a draft that breaks them (the courier never refuses an item for its grammar).
- Before filing an HTML draft, run `notification-hub pages check <page.html> --cover-file <cover.json> --json`.
  Use the question and option labels the operator will see. Include `question`, `options`
  (objects with `key` and `label`), `recommended`, `recommendation_reason`, `big_picture`
  and `technical_details`. A page-only check misses repetition of the cover. If the Hub reports
  `explainer_restates`, add evidence such as measured costs or a comparison of consequences.
- `validate` and `write` check local files. Before claiming a decision is ready, run
  `needs_you.py preflight <ID> --level <owner> --json`. This reads the final courier step
  for exactly one owner and ID. Exit 0 means ready to ask or refresh, or already open.
  Exit 1 means blocked or unmatched. Exit 2 means the live verdict was unavailable.
  A planned ask is not proof of delivery.
- An item starts at `### <ID> — <title>` (ID `[A-Z0-9][A-Z0-9_-]{0,127}`) and ends at the next
  `### ` or `## `. Option keys match `[a-z0-9-]{1,32}`; without `Options:` they are
  `accept — Accept the recommendation` and `hold — Hold this for now`. An empty `Options:`
  offers nothing; a second one is a problem. An option keyed `other` is dropped: the Hub adds its
  own free-text answer to every ask, and no item is refused for listing it. IDs name the decision, never a workstream.
- **Silence is stated.** `If silent: <option key> on <YYYY-MM-DD>` is what happens with no
  answer: the courier sends the option as the Hub ask's default answer, with the end of that
  day (UTC) as its deadline, and the page says so. A bright line has `If silent: none`. A day
  the Hub cannot apply (past, or under 13 hours away) sends no default. `needs_you.py write`
  asks for the line only on items it adds, never on those already in the target.
- **An ask never closes before its silence day.** The Hub deadline is the stated silence day
  whenever it is at least 13 hours away, even when its option cannot be the Hub's default. An
  item with no line, `none`, or a day already passed stays open 30 days from when it first
  appeared (rolled on in whole 30-day windows), never the Hub's one-day default. An ask that
  expires anyway still takes the operator's one late answer in the Hub; the courier records it
  in `OPERATOR.md` like any other Hub answer.
- **A decision is a packet.** An item with `Recommended:` is a decision and must name its
  `Packet:`, the brief a worker executes on the answer: `work/<ID>/BRIEF.md` beside the
  level's decisions file, written by whoever raises it (research-coordination `topic-folder.md`).
  Without `Recommended:` an item is a notice. The raiser writes the item; anyone who relays
  it (the manager or the steward) writes the raiser's item byte for byte, never in its own words.
- **Write for the operator.** A sent item is read cold on a phone: the title is the question,
  the prose (the body without field lines) the big picture, `Reason:` (else the recommended
  label) the recommendation reason, the option labels the answers. No IDs, run names or
  paths there; write by the `notification-hub` skill. The desk puts its key, the owner, the
  item file, the packet, where the answer lands and `Details:` in the technical details.
- **Every decision arrives as a page.** For an operational unblock, set `Explainer:`
  to `work/<ID>/operational-decision.json` beside the brief. The JSON contains `situation`
  (what stopped work), `facts` (one to six `{"label":"…","value":"…"}` observations),
  and optional `limit` (the scope of the decision or what the evidence cannot establish).
  Research Desk supplies the original choices, recommendation and silence rule, and reads
  each choice’s effect from `## On each answer` in the brief. Notification Hub validates and
  renders the structured page. Changes to the evidence or brief revise the open decision
  under its existing subject. The answer entry records the Hub revision and brief SHA-256.
  The executor launch check requires the same brief bytes.
- For a custom comparison, media or an operator-run command, `Explainer:` names a self-contained `.html` page
  inside the research home (at most 2 MiB; with the images it names inlined it must fit
  720 KiB as JSON encodes it, else the images that do not fit are named on the plan row),
  absolute or relative to the item's file, written by the `notification-hub` skill's
  `references/html-explainers.md`. The raiser's own page always wins. When the file it names
  does not exist and the folder is otherwise ready, the courier hands the item, its options
  with what executes on each and its packet (first) and item file to the shared decision-page
  writer (`packages/api-core/decisionpage`): one Codex Luna run under Notification Hub's
  `decision-page-writer` profile, started through Agent Manager, presents what the brief says
  (it fills in nothing the brief lacks) and must pass the Hub's packet check; the job lives
  under `~/.vrooli/state/vrooli/decision-pages/`. The item stays `packet_not_ready` meanwhile
  (plan action `write-page`, the row naming the attempt and run); the written page goes with
  its path and hash in the technical details, and a revised packet is a new page. When the
  writer gives up, or no writer is configured, the item stays `packet_not_ready` and is never
  sent without a page; an outage is retried after 30 minutes. A page of the raiser's that
  cannot travel goes as a summary page: the title, the prose, who asks, each option with what executes on it (from
  the packet's `## On each answer` bullets that start with an option key, an `## On approval`
  section for the recommended key, or a section whose heading names a key in backticks), the
  recommendation and its reason, and what happens without an answer. A writer that gave up is
  a page miss: recorded in `page-misses.json`, named on the plan row and in the courier's
  health line. The desk reads the page and packet each pass, so a revision replaces the Hub's
  page.
- `Delivered: <route> <UTC>` is written by an agent that delivered the item itself; the desk
  then does not send it. `Secret:` items go as a notice saying where the secret goes and are
  never answered into a file.
- An answer is an `answer` entry in the owning level's inbox
  (`### <UTC> · from operator · answer`, then `<ID>: <key> — <label>`, `Note:`, `Packet:`,
  `Source: hub ask <id>`). An item is answered when such an entry names it in `INBOX.md` or
  `history/INBOX.md` (or, written the older way, its commission's `OPERATOR.md` holds
  `answer <ID>`). The level's next agent drains it, adds the answer to the packet and starts
  a worker (`operator-attention.md`). `needs_you.py archive-answered --apply` then moves every item whose
  answer is drained (or, in `ATTENTION.md`, whose commission ended) verbatim into
  `history/DECISIONS.md` (`history/ATTENTION-HISTORY.md` for the research home).
- Copies are one item: a topic's copy of a live commission's item on that topic, and a
  research home's copy of a topic's item. Text in the section that is not an item is one
  feed row per file, shown with where to act, never sent or answerable.

### Courier

The courier (`api/internal/courier`) is the one route by which items leave the files.

- **What goes.** Every topic's decisions. The research home's, unless the operator turns them
  off (`courier off --global`). A commission's older items when its switch is on: by
  default only when `LAUNCH.json` says `launched_by: desk`; `courier on <id>` for others.
  `first-sightings.json` records when each item was first found; an item already there when
  its switch (or the record) began is never sent, and an item that leaves is forgotten. An
  item with `Delivered:` or an answer is not sent. An item with `Recommended:` goes as a
  decision ask with its options and the deadline above (a commission's only if its
  charter has the Steering sentence); every other item as a notice pointing at it. A
  commission whose charter lacks the Decisions sentence delivers by itself: its items go
  only if still undelivered two hours after their first sighting.
- **Reused IDs.** An item whose ID already has an answer, an answered, dismissed or expired
  ask, or a delivery from before its first sighting is not delivered and says "ID reused, not
  delivered". A withdrawn ask is not one of these: only the desk withdraws (its item left the
  files, or was answered in the desk), so an item that is back and unanswered is asked again.
  `needs_you.py write` warns when a new item takes an ID the level's inbox already answered.
- **Unreadable files.** While an item's files (its decisions file, inbox, `STATE.md`,
  `OPERATOR.md`, or `ATTENTION.md` for everyone) exist but cannot be read, nothing is sent
  or recorded for it and its records are kept as they were.
- **A pass**, every 60 seconds in the lock holder, reads the items and the Hub's asks
  (source `research-desk`, matched by the `Desk key: research-desk/<owner>/<ID>` line of
  their technical details; the owner is a commission, `topic:<t>` or `supervisor`, the research home's id) and
  notices (`research-desk-notice/<owner>/<ID>`). If the Hub cannot be read it sends nothing
  and says why. Per item, first match wins: answered in the Hub and not recorded → record
  it; an open ask for an item answered in the desk → withdrawn ("You answered this in the
  research desk."); an open ask that is not the item's current question → raised again (the
  Hub updates its one open decision per subject key); an open ask for an item with
  `Delivered:` → kept; a commission's ask that reached a device → `delivered <ID> · via desk`
  in its `OPERATOR.md`; any other ask → shown with its state (an expired, dismissed or
  withdrawn leaves the item answerable in the desk); otherwise send. An open ask whose
  item left the files is withdrawn, unless its files cannot be read. A topic's item keeps an
  ask a commission on the topic raised for the same ID, so moving it never asks twice.
- **One route.** Decisions go as `research_desk.needs_you.decision_requested.v1` events
  through Vrooli Events with the page inline (`explainer_html`); notices as
  `research_desk.needs_you.notification.v1`; withdrawals as
  `research_desk.needs_you.decision_withdrawn.v1` by the request event id. Sending needs no
  credential; the desk reads its asks back as its ask-reader, so an agent asks the desk
  (`research-desk needs-you`) for a delivered ask's Hub state, never the Hub. A withdrawal
  is never an answer.
- **Every answer lands.** A Hub answer is written once to the owning level's `INBOX.md`
  (found again by the ask id in the inbox or its history), and for a commission's item also
  as `answer <ID> · via hub` in its `OPERATOR.md`, whether or not the item is still in the
  files or anything is running. A commission's item's topic is its only topic, else the one
  whose folder holds its packet or page, else each of its topics. An answer in the desk
  (`research-desk answer <owner> <ID> <key>`) goes to the same record. A pass that fails
  part way repeats only what did not land; an answer that cannot land yet is reported by
  `needs-you` and `now`. `needs-you` shows each item's planned action without acting;
  `courier-test` raises one 15-minute test ask, only when the operator asks.
- **Recorded operations keep their exact authorization proof.** When a brief contains
  `Require reviewed Hub answer: <keys>`, draining an approved answer requires
  `inbox.py drain ... --execution-receipt FILE`. The JSON receipt contains exactly
  `operation_ref`, `choice` and `scope_sha256`; the reader checks the choice and scope
  against the answer's Hub revision and reviewed packet digest before storing it beside
  the `Acted:` record. `needs_you.py execution-receipts --since DATE --as-of TIMESTAMP`
  returns only those drained, acted records with a valid receipt, Hub resolution and
  reviewed scope, as a JSON array for report capture. Missing, invalid or out-of-window
  records are omitted; an unreadable source fails the operation rather than inventing proof.
