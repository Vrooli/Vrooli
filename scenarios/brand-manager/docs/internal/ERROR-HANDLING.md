# Error handling

## Shared contract

Connect handlers map domain errors at the transport boundary. The shared fallback in `api/handlers/internal/rpcerr` preserves cancellation and deadlines, logs internal failures and keeps storage and provider diagnostics out of responses. REST handlers use `api/internal/httpx` for bounded JSON input and stable error codes. The response repeats the safe message in `error` for older clients.

The request client in `ui/src/api/brandRequest.ts` distinguishes cancellation, timeout, lost connection, HTTP refusal and unreadable success bodies. It understands Connect codes. A timeout on a write cannot tell the browser whether the operation committed.

## Scenario details

| Signal | Recovery |
|---|---|
| Editor, library or catalog cannot load | Keep navigation inactive. Restore access and choose **Try again**. |
| Recoverable save rejection | Keep working or download the edits. Correct the cause and choose **Retry save** to submit the latest documents. |
| Conflict or unconfirmed save | Download the pending brands, archives and settings. Open the saved copy separately and compare before merging. Automatic and background writes stay paused. |
| Repair preview changed | Reinspect the app and preview the current changes. Do not reuse an older revision. |
| App installed but link save failed | Reopen **Places**. Review and repair the verified link. Preserve the draft and leave installed files alone. |
| Partial drawing round | Inspect completed ideas and Activity. A failed slot carries a safe warning. A lost submission receipt requires checking Image Tools before trying again. |
| Automatic check unavailable | Check repository access and release settings. Treat the last successful report as historical. |
| Agent review pending | Review the request in Settings and repeat the same operation before the deadline. Each approved write is consumed at dispatch. |
| Backup or study checksum mismatch | Preserve the source and archive. Resolve the discrepancy before activation or cleanup. |

A failed save can leave a pending operation. New pending records contain the starting revision. Startup can finish a write against that revision or the exact document already published. A third document with the same approval number stops recovery. Older records retain the approval and identity checks. Never edit an approval to force a retry. See [workspace codes](../reference/api-endpoints.md#library-and-approvals) and the [recovery runbook](../operations/RUNBOOK.md).

## Reading a branding result

Read the release decision, findings and coverage together. A warning can coexist with a passing release decision. A skipped question explains what was missing and how to check it. It contributes no clear result and creates no repair task. A broken required input makes the inspection unavailable. When the provider is offline, Test Genie can still verify a deployed release lock. That narrower check cannot establish full branding coverage.
