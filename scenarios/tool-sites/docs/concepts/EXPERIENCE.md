# Experience Design

This is the prose companion to `experience/`; where they disagree, `experience/` wins.

## The Comparison

Operators and agents will compare the release review surface to evidence-oriented release desks and artifact registries: calm, dense enough to inspect exact hashes/state/owner references, with explicit loading, empty, error, unavailable and rollback states. Motion is restrained and all evidence is inspectable.

## The Primary Surface

The **Release review** workspace is the primary surface. On desktop it shows a release queue beside detail panels for manifest, proof/evidence, state history and rollback target; on phone width the queue becomes a focused list and detail panels stack with clear back navigation. States: loading, empty (no releases), partial (some proof/link data unavailable), error (storage/read failure), unavailable (Offer Desk/LPBS peer unavailable), built/previewed/deployed/failed/rolled-back/retired.

## Shell Configuration

| Setting | Value | Why |
|---|---|---|
| Kit | `vrooli-default` | Matches the generated calm evidence-tool visual language and installed design tokens. |
| `density` | `sidebar` | Release operators benefit from persistent navigation to releases, rollback and review detail. |
| `mobileNav` | `tabs` | Phone-width review keeps top-level destinations reachable with minimal chrome. |
| `mainMode` | `scroll` | Evidence detail and release history read best as a scannable scrolling workspace. |

## What The Design Is Accountable For

1. Make the exact release identity, state, hash/proof references and last-good rollback target visible without guessing.
2. Distinguish private synthetic evidence from public sites, real buyer action and qualified client handoff in every relevant state.
3. Expose unavailable Offer Desk/LPBS and failed launch/rollback states with clear next action and no false success.

## Information Architecture

| Surface | Route | The question it answers |
|---|---|---|
| Releases | `/` | What releases exist, what state are they in, and which exact one should I inspect? |
| Release review | `/releases/:id` | What is this release's manifest, proof, history and last-good rollback target? |
| Settings | `/settings` | What preferences change behavior for the workspace? |

## Cross-References

- `path:templates/scenarios/react-vite/docs/START-HERE.md` — Gate 5
- `path:templates/scenarios/react-vite/docs/guides/choosing-ui.md` — design reasoning
- `experience/README.md` — typed experience contract
- `path:templates/design/vrooli-default/DESIGN.md` — installed token contract
