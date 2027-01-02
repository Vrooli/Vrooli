# Operator decision-card previews

Prepared static previews of the exact-revision decision an operator would see in Vrooli Mail / Notification Hub. These are **preparation artifacts only**: they contain no forms, scripts, tracking or action buttons and cannot approve, edit, send or record anything.

- [`AQ-001.html`](AQ-001.html) — Aquila launch partner `AQ-001` (Console.dev): exact recipient display, subject/body, qualification gate evidence, prepare-stage rule verdict, proof assets, operator choices and consequences of silence/decline.
- [`SJ-CAM-004.html`](SJ-CAM-004.html) — SCRYR lead `SJ-CAM-004`: lead-ID-only preview; no private business identity, URL, email or phone is present.

Generate any preview with:

```bash
python3 scenarios/content-desk/scripts/outreach.py approval-preview --campaign <id> --lead <id> --out <file.html>
```

## What the preview makes visible

- Exact recipient route and token gaps (missing tokens block send).
- Why this recipient/why now from the campaign record and lead fit.
- Qualification gate evidence status plus the dated rule-register checks.
- Proof assets linked from the campaign.
- The four real choices (approve exact revision, edit/resubmit as a new revision, decline, do nothing) and their consequences.
- Hard boundary: agents never approve, never hold a send credential, and approval binds only to the exact draft revision.

## Limits

- This is not Vrooli Mail or Notification Hub; the operator decision must happen there.
- A preview shows `prepared_not_submitted` / not-created state until a real draft/review exists; it never implies submission or approval.
- No recipient was contacted and no provider draft was created.
