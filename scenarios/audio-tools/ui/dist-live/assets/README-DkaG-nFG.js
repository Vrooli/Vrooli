const e=`# Pan (audio-tools scenario)

> **Research and architecture plan:** owned by the research topic \`audio-tools\` on this host at
> \`~/.vrooli/research/topics/audio-tools/README.md\`. That topic is the single home for audio and
> voice architecture, capability and quality plans; this README describes the product as it is.

Shared speech-to-text, text-to-speech, summarization, audio processing, and
provider routing for Vrooli applications. The Go API, Go CLI, React UI, and
shared browser capture package expose different surfaces of the same capability.

For existing-scenario work, read the [product targets](PRD.md),
[architecture](docs/concepts/ARCHITECTURE.md), and
[known limitations](docs/internal/PROBLEMS.md). Use
[START-HERE](docs/START-HERE.md) for initialization work, not as evidence that
existing product domains are placeholders.

## Capability and development status

Local and BYOK adapters, streaming transports, Dictation Studio, experiments,
and shared consumer integration exist. Their presence does not qualify every
provider, device, or recovery path. The
[integration inventory](docs/concepts/INTEGRATIONS.md) identifies current wiring;
the [testing contract](docs/internal/TESTING.md) defines the evidence needed.

The owned subscription/credits route is an implementation target, not a working
fallback for users without local models or keys. See
[monetization](docs/business/MONETIZATION.md) for its gaps and owner boundaries.

Audio Tools pilots [contract-driven scenario development](../../docs/agent-system/SCENARIO_DEVELOPMENT.md).
Read the [portable voice target](docs/concepts/ARCHITECTURE.md#development-target-portable-streaming-voice)
and [pilot decision sheet](docs/internal/TESTING.md#pilot-decision-sheet-and-safe-first-slice).
The \`portable-voice-v2\` PRD now covers the full intended voice capability. Its
scope is documented; numeric SLOs, release cohorts, billing policy details, and
execution allowances still need the decisions listed in the testing contract.
The historical local-only proposal is a subset, not authority or full completion.
Use \`prompt-manager skill read audio-tools\` for operation selection and
\`prompt-manager skill read audio-tools-improve\` for authorized development.
Run \`program-runtime library run audio-tools.setpoint-read\` without inputs to
read the live automatic dictation choice, eligible route IDs, fallback status
and engine and health inventory. Compare \`signals.route_evidence\` with
\`audio-tools stt route-evidence --json\` on the same host. Inspect
\`signals.software_checks\` for the commercial English model policy checks,
artifact freshness and running build identity. All 20 product targets
remain visible. Collection success leaves acceptance unknown.
See the [measurement contract](.vrooli/program-runtime/setpoint-read.json).

For the full development goal, start with the
[mandate and completion contract](docs/internal/TESTING.md#full-mandate-and-completion-contract).
One approved engagement can perform successive in-scope repairs; it does not need
a new backlog item for each experiment. This documentation is not a launched
engagement, a spending grant, or proof that Swarm execution is qualified.

## Running The Scenario

\`\`\`bash
# Start API + UI in the background
make start   # wraps \`vrooli scenario start\`
\`\`\`

See [\`docs/QUICKSTART.md\`](docs/QUICKSTART.md) for the full clone-to-running flow.

Select validation scope under [the testing policy](../../docs/TESTING.md):

\`\`\`bash
vrooli scenario test audio-tools --phases unit
\`\`\`

Use the runner's returned wait command once. A broad suite is not the default
for a focused change. Dependency installation follows
[package governance](../../docs/package-governance.md), not raw package-manager commands.

## Evidence store and selection loop

Start with [local dictation trials](docs/reference/dictation-trials.md) to
compare versions, resume at a recording boundary, reuse offline captures or
exercise qualification and rollback without changing a live route.

The SQLite store in \`api/internal/evidence\` owns measurements, software qualifications,
vetoes, operator picks and fallback history. \`sensors.json\` sets defect thresholds and
\`rule.json\` ranks eligible routes in order. Run \`make rule-check\` to validate the rule.

An ingest or canary adds diagnostics. To admit an automatic local dictation route,
run the fixed-reference check on a standalone source database and supply the trusted
lock separately. Use a disposable destination when testing. Each invocation reads
the latest committed state.

\`\`\`bash
cd scenarios/audio-tools/api
go run ./cmd/evidence qualify --db "$TARGET" --lock "$LOCK" --result "$RESULT"
go run ./cmd/evidence explain --db "$TARGET" --job dictate --platform linux/amd64 --condition cpu
go run ./cmd/evidence rollback --db "$TARGET" --result-sha256 "$RESULT_SHA256" --reason "withdraw candidate"
go run ./cmd/evidence snapshot --db "$TARGET"
\`\`\`

- Freeze a \`software_regression\` case file with at least four distinct \`first_party_control\`
  inputs. Each case supplies \`case_key\`, \`reference\`, \`audio_path\`, \`audio_sha256\` and
  \`source_kind\`. Pin the file, reference tier, source database, raw local captures and
  any required dictionary in the lock. Each candidate must pass every case. Matched
  candidates share the same frozen file, tier and per-case cold or warm phase.
- Captures must identify the managed model, runtime, placement, generation and
  inference sequence. Cold latency measures the first inference, excluding startup.
  A probe can consume that sample. Missing phase evidence keeps the run diagnostic.
  The rule currently expires measurements after 30 days.
- The selector reports total edits over reference words, normalized exact matches
  over positive attempts, target-absent controls separately and p95 by phase.
  Fixed-reference results grant no formal product, corpus or commercial acceptance.
- Rollback preserves the evidence. A mismatched worker loses its qualification
  before retry on a permitted local route. A local draft without a measurement is
  marked degraded. The operation reports unavailable if no safe worker remains.

See the topic's \`knowledge/LOOP.md\` for the full loop contract and AU4 host proof.

## Documentation Map

| Need | Start Here |
|---|---|
| Initialize after generation | [\`docs/START-HERE.md\`](docs/START-HERE.md) |
| Establish UI design language | \`DESIGN.md\` at this scenario's root |
| Run the scenario | [\`docs/QUICKSTART.md\`](docs/QUICKSTART.md) |
| Understand the architecture | [\`docs/concepts/ARCHITECTURE.md\`](docs/concepts/ARCHITECTURE.md) |
| Map product domains | [\`docs/concepts/DOMAINS.md\`](docs/concepts/DOMAINS.md) |
| Track workflows, data, and integrations | [\`docs/concepts/FLOWS.md\`](docs/concepts/FLOWS.md), [\`docs/concepts/DATA.md\`](docs/concepts/DATA.md), [\`docs/concepts/INTEGRATIONS.md\`](docs/concepts/INTEGRATIONS.md) |
| Capture monetization and launch strategy | [\`docs/business/MONETIZATION.md\`](docs/business/MONETIZATION.md), [\`docs/business/GO-TO-MARKET.md\`](docs/business/GO-TO-MARKET.md) |
| Prepare deployment and operations | [\`docs/operations/DEPLOYMENT.md\`](docs/operations/DEPLOYMENT.md), [\`docs/operations/RUNBOOK.md\`](docs/operations/RUNBOOK.md), [\`docs/operations/OBSERVABILITY.md\`](docs/operations/OBSERVABILITY.md) |
| Write tests | [\`docs/internal/TESTING.md\`](docs/internal/TESTING.md) |
| Plan debt removal, catalog consolidation, and model upgrades | [\`docs/internal/MATURATION-PROGRAM.md\`](docs/internal/MATURATION-PROGRAM.md) |
| Choose or qualify a model/voice | [\`docs/reference/models.md\`](docs/reference/models.md) |
| Add or update seams/fakes | [\`docs/internal/SEAMS.md\`](docs/internal/SEAMS.md) |
| Configure env vars, ports, CLI config | [\`docs/reference/configuration.md\`](docs/reference/configuration.md) |
| Add API endpoints | [\`docs/reference/api-endpoints.md\`](docs/reference/api-endpoints.md) |
| Add CLI commands | [\`docs/reference/cli-commands.md\`](docs/reference/cli-commands.md) |

## Working Rules

1. **Identify the active contract and authority.** A development mandate permits successive in-scope repairs; a review request does not.
2. **Use \`make orient\` for initialization status.** It does not establish product readiness or reset completed product work.
3. **Preserve approved targets.** Route PRD/requirement changes through their owners; do not rewrite targets to match current code.
4. **Read root \`DESIGN.md\` before UI work.** Tokens, motion, and status semantics are binding; specific component lists in the design are illustrative — implement everything your scenario actually needs.
5. **Update the owning design documents** when an authorized change affects their contracts.
6. **Keep \`docs/manifest.json\` accurate.** Durable docs should be registered there with a truthful maturity value.
7. **Record work in its existing engagement or progress log.** Follow shared Memory's learning contract; do not create a second per-repair ledger.
8. **Read declared dependencies** in \`.vrooli/service.json\`; optional resources do not guarantee an available provider.
9. **Repair at the owning boundary.** Shared capture, resource, proto, or billing changes require the active grant; do not copy them into this scenario to evade scope.
`;export{e as default};
