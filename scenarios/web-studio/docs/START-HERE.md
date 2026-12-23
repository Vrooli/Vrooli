# Web Studio — start here

1. Read [`PRD.md`](../PRD.md) for the outcome contract and owner boundaries.
2. Start it: `cd scenarios/web-studio && make start` (first start seeds real workspace works automatically from `api/internal/studio/seed.json`).
3. Open the UI: `make open` or use the ports printed by `vrooli scenario start web-studio`.
4. Query it: `web-studio works list`, `web-studio metrics <work>`, `web-studio review-queue`.
5. Use the [managed folder workflow](managed-folders.md) and [revision feedback](REVISION-FEEDBACK.md) for new work. Compose the actual brief before generation and sync each independent option.
6. Capture evidence on an exact version: `web-studio capture <work-id> <label>`.
7. Review: add findings, record feedback, annotate markups/attachments in the UI, or request a decision (`web-studio decisions request ...`). Sync an answered Hub ask with `web-studio decisions sync <id>`; inspect [confirmed resource use and assessments](folio.md) with `web-studio evidence list`.
8. Run tests: `cd api && GOWORK=off go test ./...` and `cd cli && GOWORK=off go test ./...`.

Ownership reminder: Web Studio owns the work/version/decision record and the entry templates (including `ux-decision`); Notification Hub owns notification delivery; the `present-ux-decisions` skill (now in the Prompt Manager skill store) owns UX decision presentation guidance; target scenarios own production pages.
