# Agent Manager → BAS browser permission ownership — 2026-12-07

## Corrected boundary finding

The earlier catalog recommendation in this receipt was based on a false equivalence: an Agent Manager run-scoped permission profile is not a BAS saved session profile. The proposal to add `SessionProfilesService.List` as a permission-profile catalog is withdrawn.

Agent Manager owns the run grant and its permission policy. `browsercapability.PermissionProfileSpec` carries allowed origins, observe/act level, view/control flags, credential references, extension grants, and budgets. `Agent Manager.ResolveBrowserProfile` verifies the active run identity and grant receipt, checks the supplied reference against that run's persisted capability, and returns the policy to BAS. BAS maps that response into its session-permission enforcement. The displayed `profileId` is an opaque reference bound to the Agent Manager grant; it is not a BAS session-profile ID.

BAS `SessionProfilesService` owns persisted browser-session configuration and session-associated data. Its List RPC returns the saved session profiles used by recording/session flows. That service is a different domain and does not define or enumerate the run-scoped Agent Manager permission policies. Agent Manager should not query or proxy this catalog to configure run permissions.

The right UX boundary is therefore the current Agent Manager profile editor: edit the policy where it is owned, persist it on the agent profile, and let BAS enforce it for each authorized run. A generated opaque reference avoids requiring an operator to copy an identifier between scenarios. The run-specific limits and access summary should be visible before launch. No new BAS catalog endpoint is warranted by this use case.

## Evidence inspected

- `scenarios/agent-manager/api/internal/browsercapability/types.go`: canonical run-scoped permission and budget fields.
- `scenarios/agent-manager/api/internal/handlers/browser_capability.go`: `ResolveBrowserProfile` checks active identity, run state, grant receipt, and exact profile reference before returning the policy.
- `scenarios/agent-manager/ui/src/pages/ProfilesPage.tsx`: editor generates and stores the opaque permission reference and lets the operator configure level, origins, and budgets.
- `scenarios/browser-automation-studio/api/automation/agentaccess/agentmanager.go`: BAS resolves the permission profile from the authenticated Agent Manager run context and converts it to BAS-owned session-permission fields.
- `packages/proto/schemas/browser-automation-studio/v1/session_profiles/session_profiles.proto` and `scenarios/browser-automation-studio/api/handlers/session_profiles/service.go`: distinct BAS saved-session-profile CRUD contract.

## Verification and limits

This is an architecture correction based on source tracing, not a live-browser qualification. Existing focused Agent Manager UI suites passed in the current shared checkout, including profile editing, Quick Run policy summaries, and run details. The BAS browser path still requires live qualification for the complete grant-to-session behavior. No BAS saved-session profile catalog was added and no Secrets Manager files were changed.

The prior report's catalog proposal was the wrong next action. This correction prevents building a new cross-scenario catalog and avoids exposing saved browser-session records for a policy the BAS broker already resolves from the authenticated run grant.

## Fresh-owner browser budget usability transfer

A fresh lower-powered agent received the browser-permission UX outcome and normal DR9 entry point, with a write boundary limited to Agent Manager UI. It independently changed the data-budget editor from raw bytes to MiB, supports fractional MiB values, converts the value to bytes for the existing capability contract, and labels the 1 GiB ceiling. The focused test verifies an 8 MiB saved value edited to 12.5 MiB becomes 13,107,200 bytes. It also extended the profile test to cover the browser policy already exposed by this editor.

- Reviewed files: `scenarios/agent-manager/ui/src/pages/ProfilesPage.tsx` and `ProfilesPage.test.ts`.
- `pnpm exec vitest run src/pages/ProfilesPage.test.ts` — PASS, 11 tests; `pnpm run type-check` — PASS; `git diff --check` — PASS.
- The pair currently measures 778 authored lines at pinned HEAD `72c37288bd6cf4cb89df61dd4b4cc4a406258767` and 964 in the worktree (+186; −23.91% reduction). This is the cumulative browser-profile editor/test boundary, including changes predating the fresh-owner increment, not an attribution to that increment. No before/after operator time or compute comparison was captured.
- This is a small independent usability transfer, not a whole-scenario reduction or live BAS qualification. No backend grant semantics or BAS enforcement changed.
