# Developing Atlas

Start at [Quick start](QUICKSTART.md). The production route is the scenario UI, built from React and TypeScript in `ui/src/atlas`. The Compass interaction study lives in Web Studio under Atlas — Living Systems. Its examples inform design. The application reads the world and inventory services.

## Initialization Protocol

1. [Architecture](concepts/ARCHITECTURE.md) and [domains](concepts/DOMAINS.md) identify the writer. Check the generated service contract and command binding in [the API reference](reference/api-endpoints.md).
2. Reproduce the decision in the browser and at the owning operation. Preserve a failing case. Keep observed sources, authored plans and verification evidence separately addressable.
3. For a contract change, use the owning schema under `packages/proto/schemas/tech-tree-designer/v1`. Generate with `make -C packages/proto generate SCENARIO=tech-tree-designer` from the repository root. Refresh the UI file dependency and run `make endpoints` inside this scenario.
4. Exercise the affected journeys on a phone and desktop. Recheck an old URL, a failed operation, a conflicting revision and an empty world. Run [the relevant suites](internal/TESTING.md).
5. Record qualification against the exact cohort and source. Keep the limits of that evidence explicit. A working local feature alone does not establish hosted access, cross-owner authority or commercial demand.

## Architecture Rules

The operator commissioned the Compass implementation directly. The transitional Tech Tree Designer ecosystem-design mandate and the separate Swarm development record retain their own approval history. This code does not accept a mandate, authorize an agent or close the development target. Use `program-runtime library run tech-tree-designer.setpoint-read` for the evidence inventory. Treat an unavailable reading as an unresolved measurement. See [decisions](internal/DECISIONS.md), [performance](internal/PERFORMANCE.md) and [limitations](internal/PROBLEMS.md).

## Replacing The Example Domain

Keep the Learning systems reference data stable for replay. Use a fork or new world to model a different question. Changing a bundled example requires updating the corresponding proofs and tests. Existing installations retain their own edits. To investigate the product itself, open Atlas direction → Understanding. For live inventory, inspect the latest [source report](guides/connect.md).
