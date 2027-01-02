# Recording a browser demonstration

A viewer may come and go. Only a recording request starts observation. A browser session has one active page, one execution lease and one recording generation at a time.

## Ownership

1. The recording route validates the execution and lease and asks the session's `RecordingPipelineManager` to start. Preview streaming is independent. Opening a browser installs no recorder.
2. `RecordingContextInitializer` exposes a disposable Playwright binding and prepares current documents without a reload. After the first entry is accepted, an init script activates new documents before application scripts run. Neither HTTP routing nor origin storage is involved.
3. The binding derives tab and frame identity from Playwright. Frame resolution may finish out of order. Admission keeps arrival order and the buffer sequences delivery. Each event ID belongs to one body and pinned frame context. A retry reuses its first position.
4. The page reports interactions. Playwright reports committed top-level URLs. Initial navigation and explicit address-bar requests can become program steps. Redirects, link destinations and history changes are observations. A canceled link creates no synthetic navigation.
5. Stop retires the document installer, flushes each frame's final edits and awaits pending callbacks. The consumer confirms durable delivery before cleanup. Failed delivery keeps the same owner for retry. A stopped capture releases the binding, listeners and installed script. An ordinary preview does not depend on capture readiness.

## Review and privacy

Text edits describe a target and require reviewed input. The user’s text stays in the form. Passwords, one-time codes and private regions are excluded. A destination that loses information during redaction requires review. Profile thumbnails are opt-in. Masking covers form controls, marked regions and embedded content. Arbitrary visible page text and application-specific secrets can still appear in screenshots, traces and video. Keep these artifacts in trusted storage and inspect them before sharing.

## Verification

- `tests/integration/recorder-lifetime.test.ts` checks browser cache behavior, a restrictive content security policy, selected-tab ownership and repeated cleanup.
- `tests/integration/route-navigation-race.test.ts` checks links, script navigation, history and early input before a deferred script loads.
- `tests/integration/pipeline-e2e.test.ts` exercises the bounded 10,000-entry journal, final input, privacy, scale changes, streams and artifact finalization.
- `tests/unit/recording` covers installation rollback, frame attribution, admission order, retry identity and multi-tab shutdown.

For the native video test, [provision the Linux browser and encoder](../../../verification/README.md#browser-video).
Run the [local runtime check](../../docs/local-capture.md) with `--recording`.
Set `BROWSER_EXECUTABLE_PATH` from its `browser` field and `PLAYWRIGHT_BROWSERS_PATH`
from `registry` before starting Jest. The Device Control API sets these
paths automatically for its managed driver.
