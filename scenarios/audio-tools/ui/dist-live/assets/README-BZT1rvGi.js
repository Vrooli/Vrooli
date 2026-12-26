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
The declared \`audio-tools.setpoint-read\` program reads engine/health inventory,
lab-owned qualification receipts, and an optional selected experiment. Run it
through \`program-runtime --instance lab library run audio-tools.setpoint-read\`:
the live product API intentionally does not mount the lab evidence service. Its
\`ok\` result means collection succeeded, not that streaming, device, quality, or
billing targets passed. The v3 board lists all 20 targets in the current
\`portable-voice-v2\` PRD and applies the owner-backed receipt join; unmatched
outcomes remain unknown. See the
[measurement contract](.vrooli/program-runtime/setpoint-read.json).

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

\`api/internal/evidence\` owns the single evidence store (cases, takes, readings, operator picks,
fallbacks, drift canaries, route profiles), data-held sensor thresholds (\`sensors.json\`) and the
checked lexicographic selection rule (\`rule.json\`, no weights or hidden multiplication). The
product schema inventory creates the store tables with the scenario database. Sensors compute
dictation accuracy, the shared speech defect floor (naturalness is a floor only), clone spectral
match and conversation turn-taking. A route with no readings or a failed defect floor can never
become the default silently; degraded replies use a declared fallback marked \`degraded\` with its
reason and are recorded. The rule is checked in CI (\`make rule-check\`) and the command surface is:

\`\`\`bash
cd scenarios/audio-tools/api
go run ./cmd/evidence explain --db ../data/audio-tools.db --job dictate --platform linux/amd64 --condition gpu
go run ./cmd/evidence verify-rule
go run ./cmd/evidence canary --db ... --job dictate --platform linux/amd64 --device-class cpu
\`\`\`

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
