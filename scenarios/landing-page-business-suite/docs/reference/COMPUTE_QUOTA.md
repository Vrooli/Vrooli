# Compute-minute reservations

LPBS owns the subscriber's allowance. Compute Manager owns the rental, its original payer binding and the deadline for provider cleanup. A reservation authorizes a quantity of minutes. The three flows below require the authenticated user's session.

## Reserve before acquiring compute

Send `POST /api/v1/usage/reservations` with a stable, nonblank `Idempotency-Key` no longer than 160 bytes and these JSON fields.

| Field | Value |
|---|---|
| `expected_user_id` | User ID of the subscription account selected during review. It must match the authenticated session. |
| `limit_key` | `compute_minutes` |
| `amount` | Whole minutes, rounded up with a minimum of one minute for a rental. |
| `window_seconds` | Lifetime of the hold. Compute Manager uses 24 hours for a normal rental. |

LPBS checks current subscription records for its configured bundle. A canceled plan or a plan in another bundle cannot expand the review. It subtracts settled usage and unexpired pending reservations from both shared and app-specific caps. The tightest applicable cap wins.

The response contains `reservation_id`, `limit_key`, `amount`, `status` and `expires_at`. Persist the returned deadline. A lost reply can be recovered with the same key, actor and terms while the hold is pending. A changed amount or window is a conflict. A successful preview does not reserve capacity.

## Refresh a pending hold

After half of the original window, send `POST /api/v1/usage/reservations/{reservation_id}/refresh`. Include the original request fields and `previous_expiry` copied from the last acknowledged `expires_at`. The account, meter, amount and window must match. The window must be between two seconds and 24 hours.

The quota owner rechecks the caps without counting this hold twice. It advances the same reservation's expiration by half a window. Replaying the same previous expiry returns that single advancement. An expired, settled, released or mismatched hold cannot be extended. Refresh does not increase the approved minutes or extend the rental.

## Settle the original reservation

Use `POST /api/v1/usage/reservations/{reservation_id}/finalize` with `actual_amount` after provider absence is confirmed. A valid retry returns the originally finalized quantity. Never increase an already recorded quantity or transfer it to another payer. Use `POST /api/v1/usage/reservations/{reservation_id}/release` for unused capacity. If the provider outcome is uncertain, preserve the original intent and hold for readback.

An account mismatch returns 403. A quota refusal can return 402. An inconsistent replay returns 409. A missing subscription authority returns 503. See [Compute Manager recovery](../../../compute-manager/docs/operations/RUNBOOK.md#compare-the-subscription-account-before-ordering).

## Reproduce the lost-response journey

From the LPBS API directory, run the following check with local Docker and the PostgreSQL test image available.

```sh
TEST_DATABASE_URL= GOWORK=off go test -p 1 -tags lpbs_qualification . \
  -run '^TestComputeQuotaOrderJourney$' -count=1 -v -timeout 3m
```

The two owners use real authentication middleware and disposable databases. A fake provider supplies exact creation and deletion evidence. The fixture drops the first committed reply during reservation, refresh and finalization. One 60-minute hold prevents a second 45-second rental. One minute of confirmed usage leaves 59 available. No external account or provider is contacted.
