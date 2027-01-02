# Read-Only Lifecycle Qualification on a Disposable Lab Worker — Vrooli Bridge

This page explains how a controller runs one reviewed, **read-only** Windows
lifecycle qualification on an **explicitly approved disposable operate worker**.
The worker command validates an immutable approved guest case, explicit subject
and completed attended evidence. It never installs, uninstalls, executes an
installer, starts recording/capture, prompts, elevates or changes trust. The
previous synthetic install executor has been removed.

## What Bridge dispatches

The reviewed verb requires all nine flag pairs:

```
scenario-to-desktop lifecycle qualify-windows \
  --installer <Windows drive path to approved installer .exe> \
  --installer-digest sha256:<64 lowercase hex> \
  --scenario <lowercase scenario id> \
  --run-id <lowercase lifecycle run id> \
  --synthetic-profile <lowercase synthetic/disposable/lab/guest profile id> \
  --guest-case <Windows drive path to immutable windows-lifecycle-case/v1 JSON> \
  --guest-case-digest sha256:<64 lowercase hex of exact case bytes> \
  --guest-evidence <Windows drive path to completed attended evidence directory> \
  --guest-subject <explicit lowercase guest subject id>
```

Bridge supplies `--lifecycle-output <worker-owned new file>`. An installer path
and digest alone are refused; the guest case, case digest, completed attended
evidence and subject are required. Scenario-to-Desktop owns this fixed CLI and
rejects missing/wrong case or digest, wrong subject, swapped paths/digests,
personal profile, missing prerequisites, mismatched machine/workspace paths,
incomplete/tampered evidence, invalid media and non-passed phases. Bridge only
validates exact arguments and never runs the CLI itself.

## Explicit disposable approval

A worker is eligible only when:

- it is a native **Windows amd64** agent, not a managed inventory connection;
- its local owner-set limit is **operate** (not look-only, empty/full, or readings-only);
- state contains the owner-only marker `disposable-lab.json`:
  `{"schema_version":"vrooli-bridge-disposable-lab/v1","approved":true}`;
- heartbeat advertises `reviewed_job=1` and `lab_profile=disposable`.

Create the marker locally on the disposable machine only. Removing it, changing
the limit, revocation or expiry refuses new work and queued wake delivery. An
in-flight job is stopped by the existing local limit guard. Managed inventory
and look-only devices cannot run lifecycle qualification.

## Result and receipt

On complete attended validation the worker writes a gzip tar <=256 KiB
containing two strict JSON files (<=64 KiB each):

- `lifecycle-qualification-result.json`: `windows-lifecycle-qualification/v1`
  bound scenario/run/installer digest/clean synthetic profile, `status: passed`,
  `exit_code: 0`, platform and exactly ordered phases `install`, `launch`,
  `update`, `restore`, `removal` (all passed), `authority: disposable_lab_only`,
  `proof_authority: false`.
- `machine-assertion.json`: schema/status/platform, `target_owned: true`,
  `disposable_worker: true`, observation time and SHA-256 of exact result bytes.

Bridge rejects failed/partial bundles, unknown/duplicate JSON, traversal,
oversized members, swapped/swapped-run results, wrong installer digest, capture
fields or a non-disposable assertion. `CaseEvidence` returns only bounded
`lifecycle_qualification` in `evidence-receipt.json`; raw guest evidence stays
private. The receipt asserts completed attended validation, not release,
journey, communication or capture proof.

## Refusal and lifetime

Dispatch, preview and queued delivery require the disposable operate profile.
Missing subject, swapped case/evidence, changed args/digests, workspace/repos
paths, personal profile, wrong platform, expiry, revocation and tampered or
malformed output are refused. A late exit can close a run after expiry but never
restores evidence access. Read the receipt before the reviewed deadline and
check it against the saved job and scope.

## Verification

Isolated controller-worker fixture: `api/handlers/dispatch/lifecycle_integration_test.go`
(disposable SQLite, local test issuer, signed channel, production dispatch,
queue, run and artifact handlers) with negative cases in the same package and
worker checks under `agent/internal/channel` and `agent/internal/lab`.
