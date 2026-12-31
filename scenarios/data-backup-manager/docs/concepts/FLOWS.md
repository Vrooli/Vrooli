# Flows — Data Backup Manager

This document is the canonical workflow and state-transition map for
the scenario. Use it when behavior depends on ordered states, retries,
cancellation, stale completion, background jobs, polling, or mutually
exclusive UI modes.


Use this document to answer:

- Which user/system workflows matter?
- Which workflows have explicit states and events?
- Which transitions are illegal?
- Which tests prove workflow correctness?
- Which flows are known but not modeled yet?

Plain CRUD with no meaningful ordering constraints does not need a
workflow model.

## Flow Inventory

These are the product workflows and their current validation evidence.
The validation column distinguishes implemented enforcement from remaining
formal-model work.

| Flow | Domain | Trigger | Outcome | Statefulness | Validation |
|---|---|---|---|---|---|
| Target self-registration | targets | A scenario calls register at its lifecycle. | Target upserted (owner+name), or no-op if unchanged. | Idempotent upsert; create-vs-update branch. | Implemented: service-level idempotency and reconstruction tests. |
| Default coverage acceptance | coverage | Operator runs `coverage accept-defaults` (or the UI "Register recommended"). | All non-sensitive discovered durable targets registered; sensitive ones skipped unless opted in. | Idempotent bulk upsert; per-item success/skip/fail. | Coverage service tests (split, dry-run, idempotency, partial failure). |
| Scheduled backup run | runs | In-process scheduler fires a plan, or operator/scenario triggers on-demand. | One snapshot per target per destination, run + per-target outcomes recorded. | Stateful job with per-target fan-out and partial failure. | Implemented: typed transition owner, SQLite compare-and-swap status updates, outcome-aware terminal invariant checks and event matrix tests; declarative Level 4 contract remains open. |
| Verified restore | restores | Operator/scenario requests restore or verify of a target. | Target restored to a location, or test-restored to scratch + checksummed (last-verified recorded). | Stateful job with verify gate. | Implemented: domain transition owner, persisted compare-and-swap enforcement, invalid-transition regressions; declarative Level 4 contract remains open. |
| Keeping a folder | kept | An app asks to keep a folder. | A copy that was read back, until its last day. | copying → checking → kept → gone; failed. Continues after a restart. | `api/internal/kept/kept_test.go`, against a real Kopia repository. |
| Scheduled recovery drill | drills | Operator requests a drill, or a configured plan schedule becomes due. | A successful snapshot is restored through the verify path and terminal drill evidence records the result. | Stateful queued job linked to a verified restore; startup reconciliation fails orphaned active drills. | Implemented: typed start/verify/fail events, SQLite compare-and-swap transitions, restore-link guard, invalid-state matrix and persistence regressions. |
| Destination volume recovery | destinationreadiness | Operator confirms or resumes recovery after a volume becomes unavailable. | An identity-bound sequence is completed, paused for inspection, or left pending after a successful dry run. | Crash-resumable journal and ordered host-remediation steps; an ambiguous in-flight repair is never replayed automatically. | Implemented: journal/step transition owners, persisted-state validation, invalid-event matrix and resume/refusal regressions. |
| Backup-failure recovery | destinations (`repohealth`) | An enabled plan's latest run is stopped by a destination-level reason (blocked preflight or failed run) on a mounted volume. | Read-only diagnosis, safe steps, ONE plain Notification Hub question per destination (subject key `backup-failure:<destination-id>`) kept outstanding until answered, updated in place while the problem changes and withdrawn when it clears; a verified-human answer is applied (record exceptions, repair, or request an agent); a result notice follows. | Durable incident journal per condition and generation; ask ledger; exception records. | Implemented: `backup_failure_test.go`, `decision_subjects_test.go`, `repohealth_test.go`. Live operator answer and live withdrawal unverified. |
| Generic snapshot audit | audits | Operator/scenario requests an audit of a snapshot. | Snapshot restored to scratch (recoverability), live target captured to scratch (read-only), both walked and compared by generic inventory; proof persisted. | Stateful async job; pass/diff/drift/failed terminal. | Implemented: typed transition owner, SQLite compare-and-swap writes, terminal event/status validation, and exhaustive event-matrix tests; service, reconciliation and repository callers migrated. |
| Storage-limit block | destinations / runs | A run would write past a destination's cap. | Run is blocked, an alert is raised, no bytes are written; never silent eviction. | Branch on cap-check before write. | Implemented: destination service cap-policy and usage tests. |

## Flow Details

### Target self-registration

- Owner domain: targets.
- Trigger: an owning scenario calls the register operation at its
  lifecycle (via the CLI), mirroring agent-manager's `EnsureProfile`.
- Inputs: owner, name, source kind, locator, optional quiesce-hook
  references (P1).
- Steps:
  1. Validate owner + name + source kind + locator.
  2. Look up the existing target by `owner + name`.
  3. Upsert: create if absent, update locator/kind if changed, no-op if
     identical.
  4. Return the (idempotent) target record.
- Outputs: the target record, or a typed validation error.
- Idempotency: re-registration on boot is the normal path. The catalog
  is a cache; the registration model is reconstructable.
- Requirements: OT-P0-001.

### Keeping a folder

- Owner domain: kept.
- Steps:
  1. Choose a destination with room for the folder, and room here to read it
     back. Without either, nothing starts and the answer says what is short.
  2. Read the folder, copy it, restore the copy to scratch, and compare file by
     file. Only then is it `kept`.
  3. On its last day its snapshot is deleted. A destination that is unplugged
     that day is cleared when it is back.
- A restore goes to a folder that does not exist yet, or is empty. It is
  compared before it is in place.
- Idempotency: the same key returns the first copy.

### Default coverage acceptance

- Owner domain: coverage (composes discovery + targets + plans + runs +
  restores; owns no scanner logic of its own).
- Trigger: operator runs `coverage accept-defaults`, or requests the separate
  `coverage review-sensitive` decision for sensitive suggestions.
- Inputs: `dry_run` (default false); legacy `include_sensitive=true` is rejected.
- Steps:
  1. List discovery target suggestions (already filtered to unregistered +
     non-dismissed).
  2. Partition into non-sensitive (default recommendations) and sensitive
     (review-only).
  3. For each non-sensitive suggestion, register it via the targets service (idempotent
     upsert, locators only, no content read). Under `dry_run`, register nothing
     and report what would be registered.
  4. Sensitive suggestions remain review-only until the verified callback
     revalidates the batch and applies explicit per-target decisions.
  5. Return per-item `accepted` / `skipped_sensitive` / `failed`.
- Outputs: the accept result and, separately, a recorded sensitive decision plus
  one result notification.
- Guard: `plans create` / `plans update` block with `failed_precondition` while
  non-sensitive recommendations remain unregistered, unless
  `allow_incomplete_coverage` is set.
- Idempotency: discovery excludes registered targets, so re-running accepts
  nothing new.

### Live data becomes part of the backups

- Owner domain: `api/internal/livedata`, with the targets it registers.
- Trigger: the start of this app, then every 15 minutes.
- Why: an app's data can be in the folder of its storage class or in the one it is
  started with (`scenarios/<app>/data`). Discovery proposes the first of them that
  has anything in it, which can be a folder the app left long ago.
- Steps:
  1. Look through the folder each app is started with, and at the databases that
     running programs have open (Linux; elsewhere the `-shm` file beside a database
     says that it is in use).
  2. Each SQLite database becomes a target of its own, and the other files of the
     folder one more (`live-files`, staged without the databases). They are parts
     (`targets.part_of`) of the target whose storage entry covers them.
  3. Plans take a part wherever they take its target, and leave it out where they
     exclude that. So the data goes only where its owner agreed to. What an entry
     calls regenerable is left out.
  4. The other files of a folder are divided by entry. `live-files` has those of one
     entry only: what belongs to an entry without a target, such as a sensitive one
     nobody agreed to, isn't copied with the folder around it.
  5. The data of an app without a registered target is proposed as sensitive. The
     standing rule, where the operator has turned it on, registers it within 6
     hours; otherwise it waits for a person. Step 2 then adds its databases.
- Saying no: a part somebody deregisters stays out (`refused_parts`) until somebody
  registers it by hand. Taking a target out of a plan takes its parts out too.
- Existing targets and their snapshots stay as they are.
- Guard: health's `live_databases`, also shown on the overview, compares the databases
  the running apps have open with what a scheduled plan has saved. An app whose
  database is not saved is not backed up, whatever else of it is.
- When it can't look: health is degraded if the first look hasn't ended after 10
  minutes, and names a folder that couldn't be read. The other apps are still handled.
- Limits: programs of other users don't show their files. A database outside both
  folders isn't found.

### Postgres databases become part of the backups

- Owner domain: `api/internal/livedata/postgres.go`, with the targets it registers.
- Trigger: the start of this app, then every 15 minutes.
- Steps:
  1. Ask the server for its databases (`resource-postgres content list`).
  2. Propose one target for the whole server, `postgres/databases`, as sensitive. The
     standing rule registers it within 6 hours; otherwise it waits for a person. By
     itself it saves the server's users without their passwords.
  3. Each database becomes a part of it, leftovers of tests included. The one of a
     scenario (`vrooli_<scenario>`) is `<scenario>/postgres`, any other
     `postgres/<database>`. As with live data, plans take or leave them together with
     the whole, and one of them can be excluded from a plan by itself.
- A plan by rule (`--target-selector registered`) takes the server and its databases only
  if it writes to `baseline-safety` and nowhere else. A plan that names the target may
  take it anywhere.
- Saying no: `coverage exclude-sensitive` with the owner and name, or deregistering it.
- A database that no longer exists counts as a missing source. Its backups stay.
- A server that doesn't answer fails only its own targets, and nothing older is
  removed. Only a computer where somebody agreed to step 2 has to have a server.
- Guard: health's `live_databases` names the databases that no scheduled plan has saved.
- Neither the users' passwords nor their hashes are saved. Whether the hashes should
  be is an open question for the owner of this computer. Until then every restored
  user needs a new password (docs/operations/RUNBOOK.md, "A Postgres database").
- A safety backup of one scenario has its database in it, but not the whole server.
- The raw folders of the server stay excluded: a copy of a running server's files is no
  sound backup.

### Scheduled backup run

- Owner domain: runs (capture via sources, artifacts via kopia).
- Trigger: in-process scheduler fires a due plan, or an operator/
  scenario triggers a run on demand.
- Inputs: plan (its member targets and destinations, schedule,
  retention).
- Steps:
  1. Open the run; record plan, trigger source, start time. From its trigger to
     its end, verifications, drills, audits, measurements and diagnoses on the same
     disk end or don't begin (`api/internal/makeway`).
  2. Establish what must be known before writing: the right drive, mounted and
     writable; the right repository; its key; room for the backup. One listing of
     the snapshots proves the repository. How long that takes doesn't matter while
     the engine still gets on. It is ended when it does nothing for 10 minutes, as
     when it waits for a lock, or when the disk answers nothing for an hour
     (`api/internal/engine/attention.go`). Nothing here
     measures the repository.
  3. For each member target × destination:
     a. (P1) run the pre-quiesce hook if declared.
     b. Capture the source via its source-kind handler (filesystem tar,
        SQLite `VACUUM INTO`, `pg_dump`, Redis prefix dump, Qdrant
        snapshot, or object-storage mirror), while source resource CLIs own
        their credential resolution.
     c. Check the destination cap; if the write would exceed it, block
        (see Storage-limit block) and mark the target failed.
     d. `resource-kopia snapshot create` into the destination
        repository; record the snapshot reference.
     e. Apply the plan's newest-count floor and GFS time buckets via kopia policy, then expire according to that explicit policy.
     f. (P1) run the post-quiesce hook.
  4. Record per-target outcomes and update last-success-per-target.
  5. Close the run (success / partial-failure / failure) and emit a
     backup-outcome event for platform monitoring.
- Outputs: a run record with per-target outcomes; events.
- Failure modes: source resource unreachable, credential authority unavailable
  (fail closed — never run unencrypted), kopia unreachable, cap
  exceeded. A single target's failure does not abort the others; the
  run is partial-failed.
- A slow disk is no failure mode of its own. A command is given up only when it
  has read nothing for ten minutes; the run then ends with `destination_busy`,
  is retried, and nothing is said about the repository.
- A source that has become empty gets no snapshot (`source_empty`), because that
  would push out the last one with something in it. One that suddenly has less than a
  tenth of its last size is backed up, and nothing older of it is removed until its
  size is back (`shrunk_units`, `api/internal/runs/shrink.go`). Health names it.
- A database is copied to the staging folder on the backup disk first, in one piece
  while its app writes. Without room for it there, only that target fails.
- A source that is not there blocks its own target only (`source_missing`). A
  target that never had a backup is then not overdue: the app has no such file.
  One that had a backup stays visible with the age of that backup.
- Requirements: OT-P0-002, OT-P0-005, OT-P0-009, OT-P0-010.

### Verified restore

- Owner domain: restores.
- Trigger: operator/scenario requests `restore` (to a chosen location)
  or `verify` (test-restore to scratch).
- Inputs: target, snapshot selection, destination, restore mode
  (restore | verify), restore location (restore mode) or scratch
  (verify mode).
- Steps:
  1. Resolve the snapshot in the destination repository.
  2. `resource-kopia snapshot restore` to the location (restore) or to
     a scratch directory (verify).
  3. In verify mode, checksum the restored artifact and compare against
     the expected manifest.
  4. Record the restore/verify outcome; in verify mode update
     last-verified-per-target.
- Outputs: a restore record; in verify mode, a pass/fail with checksum
  evidence.
- Limits: a verification may run for its size / measured speed x 1.5, plus 30
  minutes, never under 1 hour or over 24, counted from its turn. The speed is
  that of the slowest of the last three finished verifications of at least 1 GB
  at that destination, or 10 MB/s without any. A copy of unknown size gets 24
  hours. While the copy is restored, and while the restored files are hashed, at
  least 1 GB must be read in every 30 minutes, unless less than that is left.
  Kopia's own check in between has the time limit only. **The 1.5, 10 MB/s, 1 GB, 30 minutes and 24 hours are
  estimates, not measurements**; they are the constants in
  `api/internal/restores/patience.go`.
- Without a result: a copy that would need more than 24 hours is refused with
  `ErrTooBigToTest` and nothing starts. One that is stopped by a limit, or by a
  restart of this app, ends `failed` with `cut_off` set. Neither says anything about whether the backup
  is good, and neither is recorded as a failed platform receipt.
- Turns: a destination has one verification at a time. A restore a person asked
  for has no limit and waits for no verification.
- Stopping: `CancelVerify` returns when the repository processes have ended,
  the scratch folder is gone and the record is final. A caller that stops
  waiting for a verification calls it. A recovery drill does, and waits for the
  verification's limit plus one hour.
- Making way: a backup ends the verification on its disk at once, with `cut_off`
  set to `gave_way`. No process is paused. Its scratch files are removed between
  backups, and until they are gone no other verification starts there. The drill
  counts as not tested and is due again as soon as the disk is free, as is one that
  a restart of this app interrupted. When the third verification of a copy in a row
  gives way, `cut_off` is `no_room_between_backups`: the overview says that the copy
  is too big to be tested between backups, and the drill waits for its next date.
- Order: scheduled drills wait while a backup runs or is due at the
  destination, or a restore, kept copy or snapshot audit uses it. They also wait
  while the copy of a verification that gave way is removed. A restart doesn't:
  the next server removes the rest.
- Restarts: a restart of this app waits for backups and restores, never for reading
  that is repeated by itself. Verifications, audits and measurements of a store end
  at once (`workgate.Gate.Pause`, `makeway.Disks.Pause`).
- Gate property: a verified restore is the precondition for removing a
  target's committed runtime data from git. No verify, no git removal.
- Requirements: OT-P0-006; OT-P1-004 (granularity) extends step 1.

### Destination volume recovery

- Owner domain: destinationreadiness. Control-plane handlers own host
  inspection and remediation; this journal owns ordered work and reports
  outcomes.
- Trigger: the operator reviews and confirms an identity-bound recovery plan,
  or resumes a paused journal after inspecting its volume.
- States: journal `pending`, `running`, `paused`, `completed`, or legacy
  `failed`; steps `pending`, `in_flight`, `blocked`, `validated`, or `completed`.
- Rules: journal and step events pass through typed transition owners. A
  resumed `in_flight` step pauses before any host operation because its prior
  outcome is ambiguous. Dry runs validate every step and return the journal
  to `pending` without advancing the durable cursor. The file store validates
  known states before atomically persisting the journal.
- Existing preparation API remains the owner of device identity, explicit
  confirmation, and data-loss acknowledgement constraints.

### Backup-failure recovery

- Owner: `api/handlers/destinations` (`BackupFailureWorker`, `BackupFailureFlow`) over
  `api/internal/repohealth`. It reuses the volume-recovery machinery: the ask
  ledger and Raiser, the signed Notification Hub callback, the control-plane
  volume owner for repair, and the retryable result notice.
- Trigger: an enabled plan's newest run failed with a destination-level code
  (`repository_invalid`, `destination_inaccessible`, `destination_dirty`,
  `destination_read_only`, `destination_unmounted`).
- A run that ended with `destination_busy` got no answer in time. It says nothing
  about the backups, so it is retried with growing gaps, without a diagnosis or
  a question. The gaps grow as well when a retry helped only a part of the plan.
- A retry backs up only what the last scheduled or manual run, and the retries
  since, left without a backup (`retry_scope.go`). A second snapshot of the rest
  would push one of an earlier day out of the plan's retention. Where an earlier
  try may have written a snapshot unseen, the retry keeps one more for each; the
  next planned run applies the plan's own numbers again. The retry sets the
  wider numbers before its snapshot, because kopia removes old snapshots while
  it makes a new one.
- The last safety copy of an app is the last scheduled or manual run together
  with the retries since, as a retry alone holds only a part.
- Diagnosis (read-only, at most once per new failed run and every 30 minutes):
  volume mounted/writable, snapshots list (if not: whether the repository opens),
  usage measurable;
  if usage fails, a bounded walk of the repository directory classifies each
  unreadable entry as a leftover temporary upload (`<blob>.f.tmp` with an
  optional hexadecimal suffix) or
  repository content; days since the last success (run log or newest repository
  snapshot); stable device identity; items that no other enabled, recently
  successful plan protects. It waits for a running backup, and one that starts
  meanwhile ends it.
- Safe steps without asking: re-read, retry the plan when every check passes, and
  hand an unmounted drive to the existing clean-check remount.
- The question: one lettered repair-decision class with each bounded action's
  risk, a recommendation, and `Other`. A: record exceptions for only the exact
  unreadable leftover temp paths and resume (offered only when all unreadable
  entries are leftovers). B: quarantine the complete set of exact orphan EIO
  session temps only when the destination has stable device identity. The
  callback revalidates identity, root, and typed paths, asks resource-kopia to
  move each path into same-volume quarantine without deleting its bytes or
  writing final blobs, persists progress, then rescans before retrying plans.
  C: take the drive offline and repair it (unmount, offline repair, remount
  through the control plane; refused while a backup runs). D: request a fresh
  backup set (an agent sets it up; nothing is changed automatically). E: leave
  backups blocked. Decline, dismissal, `Other`, or no answer does not run a
  repair. The daily stalled notice names the open question, once for all plans it
  holds up. The question is held
  for a week; if the hub expires it unanswered, nothing is changed and the
  monitor asks again at once, so one question is outstanding while backups are
  blocked.
- One decision per situation ("Decision subjects" in Notification Hub's
  `INTEGRATIONS.md`). Every question carries the subject key
  `backup-failure:<destination-id>` (the volume-repair question carries
  `volume-repair:<recovery-id>`), whatever the incident, generation or cause, so
  the hub keeps at most one open decision per destination. A changed diagnosis of
  the same condition, a changed condition (new incident), and the renewal after an
  expiry are all new revisions under that key: the hub updates the open decision
  in place or replaces it, never adds a second. DBM re-sends a still-needed
  question every 2 hours with a fresh `asserted_at` and `reassert_within` of 6
  hours, so the hub also closes it ("No longer confirmed by data-backup-manager")
  if DBM stops confirming it. `Settle` runs on every sweep and withdraws, with a
  plain reason, any question that is no longer the awaiting incident's current
  one: backups succeeded again or every check passes, the problem changed to one
  with nothing to offer or to an unmounted drive (drive recovery then owns it),
  the destination was removed, or no plan is switched on for it. A volume-repair
  question is withdrawn when the drive is mounted writable again, the journal
  moved on or finished (including by the operator in DBM), the record is gone, or
  its destination was removed. The "working again" notice is still sent, but the
  decision itself is closed too.
- Answers. A resolution with `state: withdrawn` is never an answer: it is a no-op,
  and a decision the hub closed by itself is raised again on the next sweep if the
  situation still exists (a replacement, `superseded_by_ask_id` set, is left
  alone). An answer naming a question DBM had already withdrawn, or an older
  generation of the condition, is never carried out (it could be a replay of an
  approval already used); the operator is told once that nothing was changed.
- Adoption. A question published before subject keys existed has no key and its
  event id is the hub's `requester_ref`. When the keyed question is delivered,
  DBM withdraws that keyless copy by `requester_ref`; when the situation has
  already cleared it is withdrawn the same way. The reference is stored with the
  ask until the withdrawal is published, so a failed publish is retried on the
  next sweep.
- Exceptions: option A records one exception per exact path (path, failure kind,
  approver, identity source, time) under `state/backup-exceptions`. The usage
  engine (`repohealth.UsageEngine`) honours an exception only when the engine's
  failure names that exact path, every unreadable entry is covered, and the path
  is still an unreadable leftover temporary file of the recorded kind. Any other
  unreadable entry, or an excepted path that changes shape, blocks again and asks
  again. Nothing is deleted, renamed, or written in the repository.
- Notices (`.vrooli/notifications.json`): `backup-stalled` lists each app whose
  last good backup is older than twice the schedule (at least 48 h) with its age,
  never backed up and oldest first. An app is as old as its oldest item, so one
  fresh item hides nothing. Daily for scheduled plans, weekly for plans that only
  run by hand. The ages come from the run record; no repository is opened.
  Others: `backup-plan-disabled`
  (switched-off plan with unprotected items; once per distinct set),
  `backup-exception-active` (daily standing warning), `backup-recovery-completed`,
  `backup-recovery-needs-attention`.

### Generic snapshot audit

- Owner domain: audits.
- Trigger: operator/scenario requests `audits run` for a target +
  destination + snapshot.
- Inputs: target, destination, snapshot, and two cost knobs —
  `include_content_hash` and `include_sqlite_checks` (clients default
  both on; opt out for huge trees).
- Steps (async on a background worker; the request returns a `requested`
  record and the CLI/UI poll to terminal):
  1. Restore the snapshot to a scratch directory (`resource-kopia
     snapshot restore`). Success sets `restorable=true`.
  2. Resolve the snapshot's start time from the engine snapshot list (for
     drift interpretation).
  3. Walk the restored tree with one generic filesystem walker → snapshot
     inventory (counts, bytes, path-list hash, optional content hash,
     SQLite candidates).
  4. Capture the live target to a *second* scratch directory via the
     same `sources.Capturer` used by backup — read-only on live, never
     mutating it.
  5. Walk the captured live tree → live inventory.
  6. For each discovered SQLite file (detected by magic header, not
     extension), run a read-only `PRAGMA integrity_check`, page facts, and
     a normalized schema hash.
  7. Compare the two inventories by generic signals only and persist the
     completed audit. Both scratch directories are always removed.
- Outputs: an audit record with the verdict — `matches`, the specific
  generic `mismatches`, and `live_newer_than_snapshot` (a mismatch
  explained as drift when live changed after the snapshot timestamp).
- Genericity property: DBM never encodes any scenario's domain objects.
  The proof is counts, bytes, hashes, and SQLite integrity — never file
  contents or secrets. Scenario-specific semantic proof, if ever needed,
  belongs to future scenario-owned hooks, not DBM core.
- Requirements: DBM-RST-003 (OT-P0-006).

### Repository upkeep

- Owner domain: destinations (`api/internal/destinations/{upkeep,maintenance}.go`).
- Trigger: every 10 minutes, for each repository whose disk nothing uses and where
  no backup is due.
- Steps:
  1. Full maintenance merges indexes and removes content that no snapshot has
     needed for a day. It defaults to off. For a verified destination, the
     operator can opt in on one host by placing a regular private file (0600)
     named `maintenance-destinations` beside the host's `required-volume-uuid`.
     Each line contains the required filesystem UUID, a single space and the
     destination ID. Both must match the configured destination. Remove a line
     to prevent future scheduling. This does not cancel a running job.
     An explicit `DBM_CLEAN_UP=false` disables all cleanup and
     `DBM_CLEAN_UP=true` enables it for all eligible destinations. Leave the
     variable unset for per-destination control.
  2. Measure the repository, once a day (see Storage-limit block).
- A backup ends either one at any moment. Maintenance goes on where it can the next
  time. After three interruptions in a row it rests for two hours.
- Recovery drills wait while upkeep is at work or due, except while it rests.
- It never runs the first maintenance of a repository: that deletes what has
  gathered since the beginning and can take hours, so a person starts it. It
  deletes nothing from a repository with damage on record. Kopia accepts
  maintenance only from the `user@host` that owns it. Each of these is kept as the
  reason in `destination_measurements.clean_held`.

### Storage-limit block

- Owner domain: destinations (enforced inside a run).
- Trigger: a run's write to a destination would push usage past the
  configured cap.
- Inputs: destination cap, last measured repository size, free space of the
  volume, the pending write.
- Measuring looks up every file of the repository and takes minutes on a slow
  disk. It is done apart from the runs, once a day while nothing else uses the
  disk (`api/internal/destinations/upkeep.go`), and kept with its time in
  `destination_measurements`.
- Steps:
  1. Take the last measured size, plus what the volume has lost in free space
     since. Measure now only if that would block and others may have used the
     space. A disk too slow for that leaves the last known size in charge. While
     nothing was ever measured, only the free space limits a backup, and the run
     carries a note that says so.
  2. If `usage + pending > cap`: raise an alert, refuse the write, mark
     the target failed for this run. **No eviction occurs.**
  3. Otherwise proceed with the snapshot write.
- Outputs: either a normal write or a blocked-with-alert outcome.
- Locked default: **alert + block**. Reclaiming space is only ever done
  through explicit retention on a plan, never by the cap check.
- Requirements: OT-P0-008.

## State Machines

These state sets describe the current domain models and their enforcement.

| Domain/Flow | States | Illegal Transitions | Enforcement |
|---|---|---|---|
| runs / backup run | pending, capturing, snapshotting, completed, partial_failed, failed | snapshotting before capturing, terminal-state escape, success after a recorded target failure | `Run.TransitionStatus` owns state changes; SQLite updates compare the stored source state, and `CheckInvariants` prevents terminal status from contradicting outcomes, warnings, or persistence errors. `*.flow.json` and generated replay remain future work. |
| restores / verified restore | requested, restoring, verifying, verified, restored, failed | verifying without a completed restore-to-scratch, marking verified after a checksum mismatch, any transition out of a terminal state | `Transition` owns state changes; the SQLite repository applies events with a state compare-and-swap; invalid event/method combinations are rejected without mutating the record. `*.flow.json` and generated replay remain future work. |
| drills / scheduled recovery drill | requested, running, verified, failed, not_tested | verify before running, terminal-state escape, arbitrary status writes | `Drill.TransitionStatus` owns state changes; SQLite repository calls accept events and compare the stored source state. Restore linkage is only accepted while running and once. |
| audits / generic snapshot audit | requested, running, completed, failed | completing before running, terminal-state escape, arbitrary status write | `Audit.TransitionStatus` owns state changes; repository APIs accept events and SQLite compares the stored source state. Invalid event/status pairs fail without mutation. |
| destinationreadiness / recovery journal | pending, running, paused, completed, failed | completing before all steps finish, resuming an ambiguous in-flight step without inspection, concurrent stale-copy replay | `RecoveryJournal.Transition` owns state; `validateJournal` rejects unknown states and cursor mismatches. The shared service serializes resume execution and reloads persisted state before honoring a request. |
| destinationreadiness / recovery step | pending, in_flight, blocked, validated, completed | completion before execution, automatic retry of an in-flight action, non-current blocked or in-flight steps | `RecoveryStep.Transition` owns status; `validateJournal` rejects unknown statuses and illegal cursor placement. |

## Maturity Ladder

Temporal workflows mature in layers. Do not skip the executable layers
to add a standalone formal document.

| Level | Name | What exists |
|---|---|---|
| 0 | Unmodeled risk | Lifecycle behavior exists only inside handlers, components, callbacks, or jobs. |
| 1 | Inventory | The flow is listed here with owner, source links, risk, and next step. |
| 2 | Workflow model | State/status values, event values, `Transition`, and `CheckInvariants` live beside the owning domain or feature. |
| 3 | Matrix + traces | Tests cover every state/event pair and replay representative traces against production transition logic. |
| 4 | Declarative contract | A domain-local `*.flow.json` declares states, events, transitions, invariants, and named traces. |
| 5 | Checked formal model | Quint/TLA+ or an equivalent tool is generated from the contract, checked, and replayed by production tests. |

## Production Shape

Three (Go) or four (UI) files per flow at the top of the feature folder,
plus one `generated/` sibling. Everything in `generated/` is codegen output.

Every flow lives in a `flow/` subdirectory next to its consumer with
conventional file names. API domains that own durable lifecycle state use:

```text
api/internal/<domain>/
  flow/
    flow.json                   # hand: source of truth (schema v6)
    transition.go               # hand: wrapper (package flow)
    flow_test.go                # hand: thin replay delegation (package flow)
    generated/
      model.qnt
      artifact.json
      runtime.go                # package generated
      replay.go
```

UI features that own client-side modes use:

```text
ui/src/features/<domain>/
  flow/
    flow.json                   # hand: source of truth (schema v6)
    transition.ts               # hand: wrapper
    fixtures.ts                 # hand: replay fixtures
    flow.test.ts                # hand: thin replay delegation
    generated/
      model.qnt
      artifact.json
      runtime.ts
      replay.helper.ts
```

Every flow uses the same file names. The `flow/` directory IS the unit;
the contract no longer declares any output paths or module names.

The workflow owns state/status values, events, `Transition`, and
`CheckInvariants`. It should be pure or nearly pure. Effects live
outside the workflow behind seams: repositories, BlobStore, clocks,
timers, HTTP clients, or UI API modules.

The `*.flow.json` contract is the source of truth. Level 5 generated
Quint models, formal artifacts, and Go/TypeScript declarations are
checked-in source artifacts for reviewability, but they are refreshed
and checked by the `flow-verifier` scenario CLI; the
scenario lifecycle runs `make temporal-models` (which calls
`flow-verifier verify check`) before the normal test
suite. A Quint file by itself is not accepted: the model must typecheck,
test, verify named invariants, emit deterministic artifacts, and those
artifacts must replay against the production Go/TypeScript transition
functions.

The generated declarations keep state/event topology and formal
freshness metadata out of hand-maintained test lists. They also provide
pure status-transition helpers generated from the `*.flow.json`
transition matrix. For TypeScript flows, the same declarations can own
the discriminated state/event union shape and replay fixture contract.
Production workflow wrappers call those helpers for abstract validity
and next-status outcomes, while keeping payload validation, side-effect
orchestration, and rich state construction in hand-authored code. API
replay tests get expected paths, hashes, invariants, and generated checks
from `generated/<folder>/runtime.go`; UI replay tests import the same metadata
from `generated/<folder>/runtime.ts`. The generated `replay.{go,helper.ts}`
files own the assertion calls; the hand-authored top-level test simply binds
the wrapper's transition function and the fixtures and invokes
`RunReplay`/`runFormalReplay` once.

Formal artifacts use schema v6 coverage metadata. Matrix completeness,
terminal transition checks, named trace coverage, and generated MBT trace
coverage are separate fields. Do not treat generated trace
`allPairsCovered` as required proof of correctness; replay tests require
the complete transition matrix and named traces, while generated trace
coverage reports how much the model explorer happened to visit.

Schema v6 `flow.json` files carry no path or module information. The
`replay` block declares only `transition.function` (plus
`transition.statusAccessor` for TS or `transition.stateType` /
`transition.statusField` for Go). Everything else is derived from the
flow directory.

Go flows emit `flow/generated/replay.go` and require a hand-authored
`flow/flow_test.go` (package `flow`) that calls `generated.RunReplay`.
TypeScript flows emit `flow/generated/replay.helper.ts` and require a
hand-authored `flow/flow.test.ts` that calls
`runFormalReplay({ transition, fixtures })` at module top level.
`flow-verifier verify check` byte-compares every generated file and runs an
AST-level lint over the hand-authored test, so a silent bypass — missing
import, stubbed transition, or call buried inside a guarded block —
fails the check.

To scaffold a new flow:

```bash
flow-verifier flows new ui/src/features/<feature> --flow-id <flow-id> --lang ts --root .
flow-verifier flows new api/internal/<domain>     --flow-id <flow-id> --lang go --root .
```

The scaffold writes the hand-authored files and immediately runs
`generate`, so `check` is green from the moment it returns.

To add or rename a state/event:

1. Edit the owning `*.flow.json`.
2. Regenerate that flow with `flow-verifier verify run --flow <flow-id>`.
3. Update only payload-specific wrapper branches that need new runtime
   data; the abstract transition table is generated.
4. Update the UI replay fixture module. The generated formal replay fixture
   interface should make missing state/event fixtures a type error.
5. Run `make temporal-models` and the scenario tests.

## Deferred / Unmodeled Flows

| Flow | Risk | Next Step |
|---|---|---|
| Scheduled backup run | High — partial failures, cap blocks, and per-target fan-out are easy to get subtly wrong; a silently-skipped target undermines the recovery story. | Model at Level 5 (states above, named traces for success / partial-failure / cap-block) once the runs domain has executable transition logic. |
| Verified restore | High — the verify gate is the safety contract for removing data from git; a false "verified" is the worst failure. | Model at Level 5 with a named trace for the checksum-mismatch path. |
| Target self-registration | Low — idempotent upsert with no ordering constraints. | Service-level idempotency tests; promote to a modeled flow only if create-vs-update grows additional states. |
| Storage-limit block | Medium — must never evict; the branch is small but load-bearing. | Cover with cap-enforcement service tests; fold the block branch into the backup-run flow model. |

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — owning domain map
- [`DATA.md`](DATA.md) — persisted state and retention
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — side-effect boundaries
- [`../internal/TESTING.md`](../internal/TESTING.md#temporal-workflow-tests) — matrix and trace testing
