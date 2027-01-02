# Web Studio requirements

The registry imports workspace, workflow and learning modules. Each requirement links to a stable operational target in the PRD through its exact `prd_ref`. Test Genie auto-sync updates validation evidence from suite runs. An implemented test reference identifies coverage. A run receipt establishes the result.

Run `test-genie execute web-studio business docs unit --wait` from the repository. Browser checks under `ui/scripts/` use Python Playwright and Chromium. Run each script directly for a focused check. Set CHROMIUM to the installed browser path if Playwright has no bundled browser.

## Notification Hub delivery

Use a disposable work and request a decision with the CLI dry-run option described in the quickstart. Inspect the proposed question, options, recommendation and source version. Verify the request was never delivered. A dry run cannot prove actual delivery. Only mark the live delivery check complete after an authorized delivery yields a saved Hub ask ID and the matching answer syncs to the source version.


The isolated packet check can run against the installed Hub CLI with `cd api && WS_VERIFY_HUB_DRY_RUN=1 go test -count=1 ./internal/studio -run TestDryRunLeavesDraftAmendable`. It passes --dry-run and verifies that the temporary store has no decision and the draft stays editable. The regular suite uses a fixture CLI to exercise ask ID persistence and answer write-back without contacting an operator.
