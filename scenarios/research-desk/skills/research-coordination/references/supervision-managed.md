# Managed supervision contracts

### Supervision episode identity

New `supervision.py record` receipts made inside `cohorts/<id>/` snapshot the commission ID from the matching `PACKET.json` and the exact runtime selector from `LAUNCH.json`. A managed launch binds its `managed_run_id`; a native launch binds the session and thread pair. A missing selector is retained as `unknown`. A packet or launch whose schema or commission ID disagrees with its folder is rejected. Follow-up decisions in an episode must preserve its first binding. Existing episodes without this field remain unbound; they are not backfilled from current launch files.

On the first decision, bind a known direct report with `--subject-run-id <canonical-uuid>` (lowercase, hyphenated). Follow-ups inherit it and cannot change it. Missing IDs stay null. For bounded episode effort the runtime root measures the manager. Only an explicit direct child ID identifies the subject. Descendant totals provide context.

### Recover a child

Check `agent-manager run get <id>` and the launch tree. Respect live work and parked waits. Read `research-desk child-result <commission> <child UUID> <contract ID> --json`. A valid report establishes schema and identity. Verified evidence covers submitted pairs only and can include failures. Assign omitted targets, collect missing receipts, recheck unverified or unknown results and repair measured failures. A dimension without an evidence rule remains unknown.

For a reusable settled session use `agent-manager run continue <id> --message <repair> --idempotency-key <stable-repair-key>`. For an authorized fresh retry of a failed or cancelled run use `agent-manager run resume-from-failed <id> --context <repair> --json`. Keep the task and contract. Record the returned run, owner and review time. Register artifacts under the replacement ID and recheck its result against the gap.

### Actor history

Use the exact commission folder as `--home` for packet, launch, state and result-contract checks. Set the Research Desk root with `--goal-home` or `VROOLI_RESEARCH_HOME`. Managed writes require `agent-manager run identity --json`. Any `--actor-run-id` must match. Never infer identity from role, subject, prompt or usage mode.

Each managed writer, including the root, records decisions, outcomes, renewals and exits with the commission ID in `<ResearchDir>/actors/<verified-run-uuid>/supervision.jsonl`. Research Desk derives the path. A nested writer must appear exactly once in a complete `agent-manager run tree <launch-root> --json` with valid parent edges. Reject missing identities, unavailable or truncated trees, duplicate nodes and absent actors.

Read a managed episode with `supervision.py query --home <ResearchDir>/cohorts/<commission> --goal-home <ResearchDir> --history-actor-run-id <uuid> --commission-id <commission> --episode <id>`. Native roots and legacy rows use the original commission ledger without the actor selector. Preserve unbound legacy rows.

Check `checked_at`, `started_at`, `exited_at` (only after exit), `commission_id`, `subject_run_id` and `actor_run_id`. Unknown IDs remain null. Review schedules cover the current commission. The `managed_run:<uuid>` scope keeps cumulative `mode_dwell` across commissions.

Without structured closeout, run `python3 -I closeout.py check <commission> --summary`.
Omit `--summary` for receipts. Assign each gap. Before landing, confirm the
manager stopped and independently verify every topic.

### Review timing

A follow-up can bring the next review forward. Re-read the episode deadline after recording one. Closing the individual decision leaves the earlier episode review in force. To extend it, renew against that exact deadline with fresh evidence. Refresh worker health when it expires, even if the target measurement remains current. An earlier fallback still counts after a measured renewal.

Research Desk reads the root manager’s ledger for the exact commission. Other commissions in that ledger cannot establish that a review is complete. If no matching history exists, the review state remains unknown.

### Optimize renewal

An Optimize episode may renew only when the current Research Model pace is measured and on target, and the renewal carries exactly one of these contracts:

- `--progress-decision <id>` names a closed decision with a fresh, independently rechecked passing Reach receipt. Its exact check and target must appear in the unchanged frozen result contract. A stale, superseded, reused, foreign, or unlisted receipt is refused.
- `--next-step-check <id> --next-step-target <target>` names a gate and target in that same frozen contract. Add `--next-step-on-pass`, `--next-step-on-fail`, and `--next-step-on-unknown`, each with `continue`, `route`, or `stop`; the three observed states must map across all three actions. The episode retains this mapping as its next decision branch. Free-form `--next-observation` text does not satisfy this contract.

After choosing a gate, record a decision in the same episode with `--gate-topic`, `--gate-check`, `--gate-target` and `--research-home`. Run the check and close with `--check-receipt`. Read `step_result` on the active episode. Query and renewal recheck the latest matching receipt. Before review, no `closed_at` means pending. A closed route or stop brings review forward. Recheck on wake. Missing or stale proof at review follows the unknown branch. If the action is route or stop, exit and record the outcome. For continue, supply new progress or a different check or target. A different wording cannot renew the same test.

The first sourced gap or ambition probe has one bounded window. If progress or pace remains unknown, use finite calibration or stop. Updated readings leave the packet’s original result contract in force. A changed model, target, method or needed-by requires a new parent decision. Gate results establish only what each check measures.
