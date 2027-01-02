# Flows

## Read

`GET /api/report` -> `resource-model-forge studio report --json` -> dashboard.

## Compare and promote

`POST /api/actions/experiments/compare` -> forge compare -> comparison receipt.
`POST /api/actions/experiments/promote` -> forge promote -> variant + serving
projection. The studio refreshes the report after a successful action.

## Adapter materialization

`POST /api/actions/adapters/materialize` -> forge verifies the safetensors/GGUF
bytes -> writes `adapter-recipe.json` and, for Ollama, a `Modelfile`. The owner
runs the command later.

## Watch a job

`model-studio watch JOB` or the dashboard opens
`GET /api/jobs/{id}/events`, which proxies `resource-model-forge jobs watch
--follow --json`. State events and progress notes are durable in the ledger, so
a reconnect starts from the current record rather than losing history.

## Drill into a comparison

`model-studio drilldown EXP` or the dashboard fetches
`GET /api/experiments/{id}/drilldown`. The resource re-ranks the arms and aligns
each held-out case across arms; the base output is shown once and each arm's
candidate output beside it.

## Resume an interrupted run

`jobs resume` (or `jobs run --resume`) discovers the newest checkpoint, starts a
new attempt, and passes the checkpoint to the trainer. The studio shows the
attempt and resume path through the progress stream and run receipt.

## Pin and verify a toolchain

`plans/pin-tools` writes a new plan whose tool pins carry executable digests and
a host receipt. `jobs run` re-hashes those tools and refuses drift;
`--require-pinned-tools` makes an unpinned plan an error.

## Place a job on a worker

`workers/register` creates a lease, `workers/dispatch` binds a job to it, and
`jobs run --worker` must claim the assignment. Release the assignment when the
run finishes or the placement changes.

## Hand off an image adapter

`variants adapter-manifest` writes a Model Forge handoff; the studio projects
it with the exact `image-tools adapters import-bundle` command. image-tools
verifies the handoff, imports it, and writes its own receipt. The studio shows
whether that receipt exists and keeps `ready: false` until the owner proves the
adapter with an attended run.

## Verify a serving plan

`serving/verify` runs `variants serve-verify --plan ...` and checks the exact
preconditions an apply relies on: the policy still matches its before digest,
the candidate bytes and binding are valid, the artifact pin still matches, and
a backup directory exists for rollback. It never writes, restarts, or routes.

## Qualification and verification

`engines/qualify` returns typed preflight issues. `datasets/verify` re-hashes
split files and the rights receipt. Neither starts a job.
