# Full-length novel acceptance

This directory holds the opt-in acceptance harness for `prose-studio write
manuscript` on a complete original adult novel. It is disposable test material:
nothing here belongs in the production writing library or a user library.

The live test lives at
`api/handlers/studio/novel_acceptance_test.go` (`TestNovelAcceptanceLive`). It
runs the real built CLI against the production HTTP handlers, isolated SQLite
store, background writing queue and production desk/project/request/apply/handback
paths. Generation goes through `prose.HTTPGateway` to a **local loopback AI
Gateway** with a GPU model supplied by the operator. No stub text, fixture
gateway, private library or external service is used.

## Files

- `plan.json` — original 24-chapter novel plan, *The Load Rating*. Planned body
  minimum is 46,800 words (hard acceptance floor 45,000). It contains a full
  consistency ledger, per-chapter scene constraints, outcomes, exact closing
  lines, anchors and a non-formulaic ending.
- `RUBRIC.md` — editorial quality review rubric for adult readers. This is a
  human gate; the harness never completes or auto-approves it.
- `run.sh` — convenience runner that validates/initializes the explicit
  sandbox, builds the CLI into it (unless `PROSE_MANUSCRIPT_CLI` is supplied)
  and executes the opt-in Go test.
- `sandbox.py` — shared guard rules for the disposable sandbox (ownership,
  private permissions, guard marker and symlink refusal). `run.sh` and
  `orchestrate.py` use `ensure`; read-only `monitor.sh` uses `verify`.
- `orchestrate.py` — opt-in bounded retry wrapper over `run.sh` for a guarded
  sandbox.
- `monitor.sh` — read-only progress view for a guarded sandbox.

Passing `TestNovelAcceptancePlan` validates the checked-in plan without a model.

## Quick start against a local GPU gateway

```sh
export AI_GATEWAY_URL="http://127.0.0.1:$(vrooli scenario port ai-gateway API_PORT)"
export PROSE_NOVEL_SANDBOX="$(mktemp -d /tmp/prose-novel-acceptance-XXXXXX)"

# Smoke: checkpoint after the first 2 chapters and stop.
PROSE_NOVEL_LIMIT=2 scripts/novel-acceptance/run.sh

# Resume the same persistent sandbox and finish all 24 chapters + export.
scripts/novel-acceptance/run.sh

# A paused or failed request can be discarded and regenerated without
# replacing the existing project:
PROSE_NOVEL_RETRY=<request-id> scripts/novel-acceptance/run.sh
```

`PROSE_NOVEL_SANDBOX` is always explicit: there is no host-specific default
path. Name a private directory owned by you (mode `0700`), outside this
repository, the production scenario tree and live home/library data, with no
symlinks in its path or contents. `run.sh` creates the guard marker
`.prose-novel-acceptance-sandbox.json` in a new or empty directory. It refuses a
non-empty unmarked directory (unrecognized prior state), a differently owned or
group/world-accessible directory, and any symlink; it never migrates an old
sandbox. The Go test itself uses `t.TempDir()` when `PROSE_NOVEL_SANDBOX` is
unset and still refuses a sandbox inside the production scenario.

Equivalent direct command (after creating a guarded sandbox with `run.sh`, or
using the test's temporary sandbox by omitting `PROSE_NOVEL_SANDBOX`):

```sh
(cd scenarios/prose-studio/cli && go build -o "$PROSE_NOVEL_SANDBOX/bin/prose-studio" .)
(cd scenarios/prose-studio/api && \
  PROSE_NOVEL_ACCEPTANCE=1 \
  PROSE_NOVEL_SANDBOX="$PROSE_NOVEL_SANDBOX" \
  PROSE_MANUSCRIPT_CLI="$PROSE_NOVEL_SANDBOX/bin/prose-studio" \
  AI_GATEWAY_URL="$AI_GATEWAY_URL" \
  PROSE_NOVEL_LIMIT=2 \
  go test -count=1 -v -timeout 12h ./handlers/studio -run '^TestNovelAcceptanceLive$')
```

Then repeat without `PROSE_NOVEL_LIMIT` (same sandbox, same plan, same key).
Each `PROSE_NOVEL_LIMIT=N` invocation passes `--limit N` to the CLI and stops at
a durable checkpoint; an unset or `0` limit finishes the remaining chapters,
assembles via production handback and creates a new exclusive export.

## Environment

| Variable | Purpose |
| --- | --- |
| `PROSE_NOVEL_ACCEPTANCE=1` | Required opt-in flag. Without it the live test skips. |
| `AI_GATEWAY_URL` | Required loopback (`localhost`, `127.0.0.1`, `::1`) local AI Gateway URL. |
| `PROSE_MANUSCRIPT_CLI` | Absolute path to the built `prose-studio` CLI. |
| `PROSE_NOVEL_SANDBOX` | Required explicit private disposable sandbox directory for `run.sh`, `orchestrate.py` and `monitor.sh`; outside the repository/home and guarded by a marker. |
| `PROSE_NOVEL_LIMIT` | Optional `--limit` chapter count for the current invocation (smoke/resume). |
| `PROSE_NOVEL_RETRY` | Optional paused/failed request ID passed as `--retry` to discard and regenerate only that chapter while preserving the existing project. |
| `PROSE_NOVEL_TIMEOUT` | Overall test context duration, default `6h`. |
| `PROSE_NOVEL_CHAPTER_TIMEOUT` | CLI `--timeout` per chapter, default `45m`. |
| `PROSE_NOVEL_GO_TIMEOUT` | `run.sh` Go test timeout, default `12h`. |

The CLI runs with a minimal environment whose `HOME`, XDG directories and
`TMPDIR` are inside the sandbox. No secrets are forwarded.

## What is verified

- The plan is valid for the production manuscript CLI and totals at least 45,000
  planned body words with unique titles, exact endings and anchors.
- A fresh run creates one production desk project from the real outline via the
  built CLI and HTTP handlers.
- A limited run accepts exactly the durable chapters it claims, leaves a
  checkpoint with the next index, does not create an export and preserves the
  project for resume.
- A resumed run in a fresh process (new test invocation) uses the same SQLite
  file and project, finishes the remaining chapters without regenerating
  accepted work, and assembles the ordered handback.
- The export is created exclusively with private permissions, has the expected
  heading and chapter order, meets every chapter's planned word range, contains
  every anchor and exact ending, has at least 45,000 body words, has no leaked
  generation markers and has no repeated 24-word passage across chapters.
- Saved production revisions match the exported chapters; every applied request
  has a completed local model run with non-fixture provider/model provenance;
  there is exactly one project and one applied request per chapter.
- An editorial review sheet and machine summary are written in the sandbox with
  `humanReview: required` and `automaticApproval: false`.

## What is not claimed

Mechanical acceptance is disposable evidence that the workflow works and the
model produced a complete manuscript. It is not editorial approval. A human must
read the full export against `RUBRIC.md` before any publication decision. The
harness never fills in the rubric, never auto-approves a human gate and never
copies test output into the production library.

## Opt-in bounded retry orchestration (isolated sandbox only)

For any explicit guarded disposal sandbox, an opt-in wrapper can resume a failed
run and retry at most two technically failed drafts per piece:

```sh
PROSE_NOVEL_ORCHESTRATE=1 \
AI_GATEWAY_URL="http://127.0.0.1:$(vrooli scenario port ai-gateway API_PORT)" \
PROSE_NOVEL_SANDBOX="$PROSE_NOVEL_SANDBOX" \
PROSE_NOVEL_RETRY=<failed-request-id> \
python3 scripts/novel-acceptance/orchestrate.py
```

The wrapper requires the same explicit `PROSE_NOVEL_SANDBOX`, verifies the
shared guard marker, ownership, private permissions and absence of symlinks,
and refuses unrecognized prior state or a live workspace/database. It calls
`run.sh` without `--limit`, uses the same `novel-acceptance` key, accepts only
a loopback gateway, and never retries applied, available, discarded or
non-technical requests. Before each retry it preserves the failed request and
run payload under `private-retries/` (mode `0600`) and records the retry count
per piece. It writes `orchestration-status.json` and a private log under
`logs/orchestrate-*.log`.

Monitor the same explicit sandbox read-only with:

```sh
PROSE_NOVEL_SANDBOX="$PROSE_NOVEL_SANDBOX" scripts/novel-acceptance/monitor.sh
```

`monitor.sh` verifies the guard marker and uses `sqlite3 -readonly`; it never
creates, repairs or modifies sandbox files.
