# Watch a training job from the CLI

`prose-studio training watch JOB_ID` follows the same server event stream the
browser uses. It reads events through the canonical CLI API client, preserving
the configured bearer token, identity and invocation headers. The CLI never
opens a separate unauthenticated transport and never prints raw Forge messages,
plans, event reasons or training rows.

## Command behavior

```sh
prose-studio training watch JOB_ID --wait 5m
prose-studio training watch JOB_ID --wait 5m --from-event 12 --from-progress 33
```

The default observation timeout is five minutes. Watch writes newline-delimited
JSON for redacted `snapshot`, `event` and `progress` records as they arrive.
Heartbeats are consumed silently to keep the connection live. When the job is
terminal, Watch fetches `GET /api/v1/models/jobs/JOB_ID` and prints that
authoritative JSON status document; it does not infer success from a dropped
stream. Cancelled, failed, rejected and interrupted jobs return a non-zero
`job <state>` error. Qualified, exported and evaluated jobs print the final
status and exit zero.

A timeout ends observation only and returns:

```text
timeout. Continue with prose-studio training watch JOB_ID --from-event 12 --from-progress 33
```

The job continues on the server. Re-run with the reported cursor; no write or
resubmission is performed.

## Live stream contract

`GET /api/v1/models/jobs/{id}/events` returns `text/event-stream` frames with a
monotonic cursor `id: EVENTS.PROGRESS`. Clients resume with `Last-Event-ID` or
the equivalent `?cursor=EVENTS.PROGRESS` query parameter. A `resnapshot` event
resets the cursor to `0.0` and reconnects; duplicate event or progress indexes
are ignored.

Redacted records may carry:

| Field | Meaning |
| --- | --- |
| `type`, `job_id`, `at`, `state` | Frame and job state |
| `event_index`, `progress_index` | Durable Forge ledger offsets |
| `job.attempt` | Current attempt |
| `progress.kind`, `progress.percent`, `progress.step_id` | Coarse progress |
| `phase`, `step`, `total` | Progress phase and step/total when known |
| `loss`, `checkpoint` | Training measurements or checkpoint id when reported |
| `elapsed_seconds`, `estimate_seconds` | Elapsed time and estimate when available |
| `last_heartbeat` | Timestamp on heartbeat frames |

The server whitelists these fields and sanitizes timestamps, tokens, counts,
durations and numeric loss values. Private progress messages, event reasons,
plan paths and arbitrary Forge fields are discarded. Heartbeats are emitted
every 15 seconds. A dropped connection reports a `disconnected` record, checks
the status endpoint, and either reconnects from the last cursor or falls back to
status polling with backoff until the timeout. After missed heartbeats the CLI
treats the connection as stale, asks the authoritative status endpoint for the
job state, and reconnects or polls from the saved cursor.

## Verification

```sh
cd scenarios/prose-studio/api && go test ./internal/models -run 'TestEventStream|TestStreamLine|TestResumeWatch|TestCursorAndLeakage' -count=1
cd scenarios/prose-studio/cli && go test ./... -run 'TestTrainingWatch|TestWatch|TestTraining|TestCorpusClient' -count=1
```

These tests cover cursor query fallback, cursor reconnection and deduplication,
heartbeat frames, typed fields, redaction, authenticated header preservation,
disconnect fallback, timeout continuation, cancelled jobs and final JSON status.
