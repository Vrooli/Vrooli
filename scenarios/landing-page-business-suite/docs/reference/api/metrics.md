---
title: "Metrics Endpoints"
description: "Analytics and event tracking APIs"
category: "reference"
order: 5
audience: ["developers"]
---

# Metrics Endpoints

Endpoints for tracking and retrieving analytics data.

## Event Tracking

### POST /metrics/track

Tracks an analytics event. Idempotent (safe to retry).

**Authentication:** None

**Request:**
```json
{
  "variant_id": 1,
  "event_type": "page_view",
  "event_data": {
    "path": "/",
    "referrer": "https://google.com"
  },
  "session_id": "sess_abc123",
  "visitor_id": "vis_xyz789"
}
```

**Event Types:**

| Type | Description | Required Data |
|------|-------------|---------------|
| `page_view` | Page was viewed | `path` |
| `scroll_depth` | User scrolled | `depth` (0-100) |
| `click` | Element clicked | `element_id` |
| `form_submit` | Form submitted | `form_id` |
| `conversion` | Payment completed | `plan_tier`, `amount_cents` |
| `download` | File downloaded | `app_key`, `platform` |

**Response:** `201 Created`
```json
{
  "success": true,
  "message": "Event tracked successfully"
}
```

**Errors:**

| Status | Code | Description |
|--------|------|-------------|
| 400 | `INVALID_EVENT_TYPE` | Event type not in allowed list |
| 400 | `MISSING_VARIANT_ID` | variant_id is required |
| 400 | `MISSING_SESSION_ID` | session_id is required |
| 400 | `EVENT_DATA_REQUIRED` | event_data object required for this event type |
| 400 | `INVALID_JSON` | Malformed JSON in request body |

```json
// Example: Invalid event type error
{
  "error": "Invalid event type",
  "code": "INVALID_EVENT_TYPE",
  "details": {
    "provided": "custom_event",
    "allowed": ["page_view", "scroll_depth", "click", "form_submit", "conversion", "download"]
  }
}

// Example: Missing required data for event type
{
  "error": "Event data required",
  "code": "EVENT_DATA_REQUIRED",
  "details": {
    "event_type": "click",
    "required_fields": ["element_id"]
  }
}
```

**Notes:**
- `session_id` groups events from the same browser session
- `visitor_id` identifies unique visitors (stored in localStorage)
- Events are deduplicated to prevent double-counting

---

## Analytics (Admin)

### GET /metrics/summary

Returns analytics dashboard summary.

**Authentication:** Admin session required

**Query Parameters:**

| Parameter | Type | Description |
|-----------|------|-------------|
| `start_date` | string | Start date (YYYY-MM-DD), default: 7 days ago |
| `end_date` | string | End date (YYYY-MM-DD), default: today |

**Response:**
```json
{
  "total_visitors": 1234,
  "total_conversions": 45,
  "overall_conversion_rate": 3.65,
  "variants": [
    {
      "variant_slug": "control",
      "visitors": 600,
      "conversions": 25,
      "conversion_rate": 4.17
    },
    {
      "variant_slug": "variant-a",
      "visitors": 634,
      "conversions": 20,
      "conversion_rate": 3.15
    }
  ],
  "top_ctas": [
    {
      "element_id": "hero-cta",
      "clicks": 234,
      "ctr": 18.97
    },
    {
      "element_id": "pricing-pro-cta",
      "clicks": 156,
      "ctr": 12.65
    }
  ]
}
```

**Errors:**

| Status | Code | Description |
|--------|------|-------------|
| 400 | `INVALID_DATE_FORMAT` | Date must be YYYY-MM-DD format |
| 401 | `AUTH_REQUIRED` | Admin session not provided |

---

### GET /metrics/variants

Returns detailed stats per variant with trend data.

**Authentication:** Admin session required

**Query Parameters:**

| Parameter | Type | Description |
|-----------|------|-------------|
| `start_date` | string | Start date (YYYY-MM-DD) |
| `end_date` | string | End date (YYYY-MM-DD) |
| `variant` | string | Optional: filter to specific variant slug |

**Response:**
```json
{
  "start_date": "2024-01-08",
  "end_date": "2024-01-15",
  "stats": [
    {
      "variant_slug": "control",
      "views": 600,
      "clicks": 120,
      "conversions": 25,
      "conversion_rate": 4.17,
      "trend": [
        { "date": "2024-01-08", "views": 80, "conversions": 3 },
        { "date": "2024-01-09", "views": 85, "conversions": 4 },
        { "date": "2024-01-10", "views": 90, "conversions": 5 }
      ]
    }
  ]
}
```

**Errors:**

| Status | Code | Description |
|--------|------|-------------|
| 400 | `INVALID_DATE_FORMAT` | Date must be YYYY-MM-DD format |
| 400 | `INVALID_DATE_RANGE` | end_date must be after start_date |
| 401 | `AUTH_REQUIRED` | Admin session not provided |
| 404 | `VARIANT_NOT_FOUND` | Specified variant slug doesn't exist |

---

## Scroll Depth Tracking

Scroll depth is tracked in bands:

| Band | Depth Range |
|------|-------------|
| 1 | 0-25% |
| 2 | 25-50% |
| 3 | 50-75% |
| 4 | 75-100% |

Example event:
```json
{
  "variant_id": 1,
  "event_type": "scroll_depth",
  "event_data": {
    "depth": 75
  },
  "session_id": "sess_abc123",
  "visitor_id": "vis_xyz789"
}
```

---

## Click Tracking

Clicks are tracked by element ID:

```json
{
  "variant_id": 1,
  "event_type": "click",
  "event_data": {
    "element_id": "hero-cta",
    "element_text": "Get Started"
  },
  "session_id": "sess_abc123",
  "visitor_id": "vis_xyz789"
}
```

Element IDs should be consistent across variants for comparison.

---

## Conversion Tracking

Conversions are tracked when Stripe checkout completes:

```json
{
  "variant_id": 1,
  "event_type": "conversion",
  "event_data": {
    "plan_tier": "pro",
    "billing_interval": "month",
    "amount_cents": 2900,
    "stripe_session_id": "cs_xxx"
  },
  "session_id": "sess_abc123",
  "visitor_id": "vis_xyz789"
}
```

---

## Client-Side Implementation

## Read contracts

The canonical machine-readable read surface is Connect. `MetricsService` owns
`GetAnalyticsSummary`, `GetVariantStats`, `GetTrafficBreakdown`, and
`GetTrafficSeries`; `AdminRevenueService.GetRevenueSummary` owns finance
aggregates; and `BusinessDigestService.GetBusinessDigest` owns the windowed
visitor-to-revenue digest. Read procedures accept an admin session or a
scoped `metrics:read` reader token. They return aggregate data only: no email,
visitor id, IP address, or other identity is exposed. Supported digest windows
are 7, 30, and 90 days, defaulting to 30.

The digest counts a new paid subscription once, when the first verified
positive live subscription checkout payment was processed. Test events,
conflicting payment amounts or currencies on a checkout, conflicting modes
on a subscription and missing payment records cannot qualify. A later
cancellation leaves that first purchase in its original group. A subscription
paid only by invoice after a free trial has no qualifying checkout payment.

Retention covers first qualifying payments from 60 days before the window
end up to, but excluding, 30 days before it. The active count reflects the
status when the digest runs. An annual plan can still be active before any
renewal comes due. The separate
`with_paid_cycle_invoice` count requires a positive live paid subscription
cycle invoice after that first checkout and through the end of the window.
Each subscription counts once even after cancellation. Duplicate events
must agree on invoice details. Initial invoices, plan changes and failed
attempts do not qualify. This measures payments before later refunds.
It cannot supply a renewal rate without knowing which plans were due.
Historical events without retained payment facts remain unmeasured.
The trials field counts live subscriptions created during the window that
are still in trial when read.

`GetAnalyticsSummary` accepts `window_days` values 7, 30, or 90. When omitted,
it preserves the historical seven-day default. Explicit `start_date` and
`end_date` take precedence over `window_days`.

Analytics reads count `traffic_class=human` events only. Bot and internal
exclusions remain observable in the digest. Traffic breakdown shares are based
on distinct visitor keys and carry an `exhaustive` flag when a limit truncates
the result.

Example JavaScript for tracking:

```javascript
const API_BASE = '/api/v1';

// Generate or retrieve visitor ID
function getVisitorId() {
  let id = localStorage.getItem('visitor_id');
  if (!id) {
    id = 'vis_' + Math.random().toString(36).substr(2, 9);
    localStorage.setItem('visitor_id', id);
  }
  return id;
}

// Generate session ID (per tab)
const sessionId = 'sess_' + Math.random().toString(36).substr(2, 9);

// Track event
async function track(eventType, eventData = {}) {
  const variantId = parseInt(localStorage.getItem('variant_id'), 10);

  await fetch(`${API_BASE}/metrics/track`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      variant_id: variantId,
      event_type: eventType,
      event_data: eventData,
      session_id: sessionId,
      visitor_id: getVisitorId()
    })
  });
}

// Usage
track('page_view', { path: window.location.pathname });
track('click', { element_id: 'hero-cta' });
```

---

## Channel Manager report

`GET /api/v1/metrics/channel-results?campaign=spring-launch` accepts a single campaign tag up to 128 characters and requires metrics-reader or admin access. It returns `campaign`, `through` and `days` across seven UTC calendar days including today. Each row includes `day`, `source`, `medium`, `path`, `visits` and `orders`. A report exceeding 5,000 rows fails explicitly to avoid silently truncating totals.

The report recognizes the `cm-<numeric-post-id>` medium. One tagged human visitor and session pair contributes one visit at its first page view. Ambiguous placements within that campaign are excluded. Checkout must carry the same visitor, session, platform, medium, campaign and landing path and follow the visit. Only signed live payments in the configured bundle qualify. The checkout evidence rules reject conflicting live modes, amounts and currencies and collapse duplicate notifications. Counts use processing time and precede later refunds. An order can qualify from a visit before the report window. Client-side conversion events cannot establish a payment.

### Published placements

`POST /api/v1/metrics/channel-results` is a read-only comparison protected by the same server-side metrics reader or admin authorization. The request is a [versioned selection](../../../../../packages/proto/contracts/placement/report.go) under 64 KiB. The example uses a synthetic key.

```json
{
  "version": "placement-v1",
  "links": [{
    "key": "pl_abcdefghijklmnopqrstuv",
    "source": "youtube",
    "medium": "organic_social",
    "campaign": "private",
    "path": "/apps/aquila",
    "block": "web",
    "published": "2026-03-01T23:00:00Z"
  }]
}
```

Select at most 64 distinct published links. The bundle interval starts at the earliest publication and ends at the earlier of observation or the last publication plus 30 days. Timestamps are UTC and the end is exclusive. Reads exceeding 120 days or 5,000 source rows fail explicitly. Supply a landing revision or price only when the publication evidence establishes it. A different observed product still contributes to verified gross.

The browser keeps the first context in the tab. A direct entry stays direct. Ambiguous campaign parameters do not qualify. Session storage denial leaves page memory as the fallback. Global Privacy Control and Do Not Track suppress optional tracking. Checkout remains usable. Server qualification requires the same visitor, session, placement, path, campaign, source and medium, a verified presentation exposure, the expected entry block and consistent chronology. The first touch is checked across campaigns. Test checkouts, staff and bot visits, contradictory payments and practice receipts cannot earn credit. Sample interaction records a landing experience only.

Each release has cumulative seven-day and thirty-day windows and a separate first-week cohort with seven days of follow-up per visit. Conversion divides distinct buying visits by eligible visits. Report zero-volume rates as unavailable. A window may have elapsed while source coverage is still incomplete. Product adoption stays unknown without a user-authorized link to independent product evidence.

`bundle` includes all qualifying initial payments. `unlinked` holds those outside the selected links' thirty-day windows or lacking a matching visit. Reconcile their sum with linked initial payments by currency. All amounts are integer minor units. The site returns only aggregate totals, revisions, coverage, a selection fingerprint and a report fingerprint. Keep these views restricted to operators.

### Reconcile retained money

`commerce.ObserveReconciledSettlement` verifies the seller's private balance statement against a complete dedicated [Money Ledger account](../../../../money-ledger/docs/reference/money-event-contract.md) and local checkout receipts in one owner transaction. This is a projection for verified inputs. The public metrics route does not ingest amounts or post journal events. A live processor export and journal feed still require source qualification.

Use one account, mode and currency per statement. Reconcile daily controls on movement effective date. Charge, transaction, payment intent, amount, fee, currency, subscription and cycle invoice must agree with the available receipts. Count individual successful refunds once. Cumulative refund notifications, initial invoice duplication, payouts and transfers cannot contribute. A missing fee keeps gross visible and prevents reconciliation of the affected totals.

Initial net sales deduct successful refunds, final losses and retained taxes. After-fee sales also deduct initial and adjustment fees. Pending refunds, open disputes or unknown taxes withhold sales net. Processor net includes signed balance movements, disputed withdrawals and returns, linked renewals and fees. It is a dated processor balance measure. Deposits, contribution, profit and the cost of acquiring a customer require additional evidence. A later adjustment revises the original cohort's retained amount and keeps the earlier snapshot available.

### Rehearse a private comparison

Run this command from the repository root with a fresh directory. It requires the existing local Go environment and disposable Postgres test containers. The browser option also uses installed UI dependencies, Python Playwright and local Chrome. Omit `--browser` for the owner checks alone.

```bash
bash scenarios/landing-page-business-suite/scripts/rehearse-placements.sh "$(mktemp -d)/evidence" --browser
```

The rehearsal uses synthetic live-shaped data in disposable stores. It verifies the browser handoff at 390 and 1280 pixels, optional tracking controls, sign-in requirements, a checkout retry, independent journal replay across restarts, two partial refunds, a reversed dispute, one renewal and an untagged order. Compare `report.json` with `late.json`, then `comparison.json` with `latest.json` to check a correction after day 30. The later correction uses a separate test journal fixture. Inspect `browser/report.json` before checkout, then `browser/conversion.json` after the seller replays the exact request from the built checkout page through an isolated provider. Two agreeing signed notifications and a retry count once. A forged notification grants no access. The synthetic subscription authorizes a gated Linux download. A fee record and actual installation are separate evidence. The product check covers [consented use](../../../../web-console/docs/reference/api-endpoints.md#optional-task-comparison) independently. Keep the directory private. Nothing in this exercise establishes a public post, customer, signed installation or actual sale.

## See Also

- [API Overview](OVERVIEW.md)
- [Variants](variants.md) - A/B testing with metrics
- [Admin Guide](../../guides/ADMIN_GUIDE.md#analytics-dashboard) - Using the analytics dashboard
