# Use a household license offline

Regular Vrooli installations keep their existing tools. They have no paid
edition switch, purchase link or extra login. The household controls appear
only in a desktop build prepared with a trusted shop key and release date.
The repository ships with no offer enabled.

## Open the file on another computer

1. In the shop's **Account** page, choose **Save license** for the app.
   Keep the downloaded `.vrooli-license` file with your purchase records.
2. Copy it to the other household computer. In the desktop app, open
   **Settings → Household license → Choose license file**. The owner can
   do this offline. The file carries no photos or account password.
3. Check the date under the license. In Studio choose **More → Do this to
   more**, select pictures and try three. **Undo all** remains available
   even if a later refund stops new batches.

A household purchase includes one calendar year of releases, measured from
the recorded payment in UTC. An eligible installed version continues working
after that year. A later release shows the cutoff and leaves single-photo
editing available. Restoring a library is a [separate operation](steps.md).
Keep a copy of the license outside the photo backup.

## Request a refund

Open the shop's **Account** page and select **Request a refund**. Complete the
contact form and send it to support. A request goes to a person for review.
It does not move money. After a full refund is recorded, use **Save refund
record** and open that file on each computer through the same Settings control.

A partial refund leaves access in place. A full refund or lost dispute
withdraws that receipt. Opening the signed refund prevents a previous copy of
the same receipt from restoring access on that installation. Another valid
purchase remains usable. An offline computer cannot learn of the refund until
it receives the updated file. Replacing all local state can also remove this
record. The file is portable, so keep it within the household.

## What the desktop build enforces

The server checks the `batch` feature for each photo submitted through
[`POST /api/v1/steps/batch`](steps.md). This includes applying the selection
to an album through the same action. Existing single-photo edits, conversion,
saved tools, history and undo remain available. This check does not stop
someone from making individual edits in succession.

The shop can declare `album-tools`, `teach` and `other-computers` alongside
`batch`. The app verifies these signed features but has no additional
license-controlled teaching, album management or remote computer service.
A file grants no model permissions, paid API routes, online balance or
hosted credits. The business suite keeps credit purchases and accounting
separate. Local safety, access and export decisions still apply.

## Integration

[The shop's payment handler](../../../landing-page-business-suite/docs/reference/STRIPE_WEBHOOKS.md)
records a fixed one-time household price for one app. The verified buyer's
`AccountService.GetHouseholdLicense` response supplies the signed lease.
The desktop verifies it locally with the platform entitlement client.

| Claim | Required value |
|---|---|
| Resource and app | `image-tools` |
| Audience | `vrooli.desktop.household` |
| Scope | `household-license` |
| Plan tier | `household` |
| Status | `active` or `refunded` |
| Release cutoff | `updates_through` in Unix seconds |

Desktop packaging can read an absolute file path from
`DESKTOP_ENTITLEMENT_CONFIG` for `make desktop-check DESKTOP_PLATFORM=linux`
or the corresponding platform. The JSON object contains a UTC RFC 3339
`release` timestamp and a public `jwks` object from the entitlement issuer.
Include prior public signing keys needed to verify older purchases. The
[packaging check](../../api/internal/entitlement/package.go) accepts public
RSA signing keys with `kid`, `alg` set to `RS256`, `n` and `e`. It rejects
private key fields. The packaging tool embeds that public file only in its
staging directory. The ordinary build embeds `{}`.

The desktop owner imports the signed text as `{"token":"…"}` at
`POST /api/v1/license`. A 64 KiB limit applies. `GET /api/v1/license`
returns eligibility and status for the installed release. Neither response
contains a receipt identifier, token or email address. The underlying
`FileLeaseStore` keeps owner-only files in the application state directory
under `household-license`. Guests, apps, shared identities and test-mode
requests cannot import files into that store.

## Replay the business transition

From the Image Tools directory, run the isolated cross-scenario test with a
local Docker engine, the shop's PostgreSQL test image, Chrome, Playwright,
and the normal Go and UI build dependencies.

```sh
python3 -B scripts/browser/purchase.py
```

Set `IMAGE_TOOLS_STUDIO_PROOF` to a new output directory to keep screenshots
and video. The test checks out against a local provider double and uses a
disposable issuer. It imports that buyer's exact signed files into two fresh
browser-test installations. It checks free editing, activation, a batch,
offline transfer, the signed refund and replay resistance. The shop's
`site.test.tsx` separately checks the refund form using a local double.

These checks use synthetic buyers and swatches. A production offer, real
payment and refund, operator approval, platform signing, a human installation
trial and hosted credit reconciliation remain separate release checks.
