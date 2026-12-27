# Use a household license offline

Regular Vrooli installations keep their existing tools. They have no paid
edition switch, purchase link or extra login. The household controls appear
only in a desktop build prepared with a trusted shop key and release date.
The repository ships with no offer enabled.

## Use the same edit on several photos

In Studio, edit a photo and choose **More → Do this to more**. If your
desktop edition needs a household license, you can stay on the same photo.

- **Keep editing this photo for free** closes the sheet. Your steps stay in
  place. You can still save them as a tool to reuse one photo at a time.
- **Choose license file** opens a file you already have, even offline.
  **Find my license** opens the shop account if this edition includes a shop.
- **Check price online** asks the shop for a current one-time price. This is
  the first time the desktop contacts the shop. If no price appears, you can
  still open a file or keep editing. A test checkout cannot make a live sale.

**Review purchase** opens the shop in a new browser tab. Review the amount
and app there before continuing to Stripe. Cancelling returns to review.
You can close that tab and choose **Back to options** in the app.

After paying, follow **Find my license** and sign in with the checkout email.
If payment confirmation is still in progress, choose **Check again** in
Account. Contact support there if the purchase stays missing. Check Account
before trying another payment.

Choose **Save license**, return to the open Studio sheet and choose the
downloaded `.vrooli-license` file. The same sheet opens the photo picker
with an empty selection. The app waits for your choice before applying any
edits. Choose the photos, try three, then decide whether to do the rest.

**Pause** stops new work and stops checking for results. An edit the server
already accepted can still finish. A paused or scheduled job shows **Open in
Activity**. Use Activity to resume or stop that job, or **Check again** to
read its status without applying another edit. **Resume selected photos**
continues the current group. If you paused partway through the first three,
you still review those photos before choosing **Do the rest**.

Closing the sheet also stops new submissions. A short-lived **Undo** action
appears once the accepted edits are known. Undo restores the previous
revisions and keeps newer, independent edits intact. Stop unfinished jobs
separately in Activity.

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

If a batch loses access partway through, the server rejects new submissions
with `403 household_license_required`. Studio pauses scheduling and keeps the
finished rows available for **Undo all**. Restore an eligible file to resume
the remaining rows. Undo checks each saved revision and leaves later edits
intact. Other access errors never initiate a purchase.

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

To include online purchase and retrieval, the same JSON object can set
`shop_origin` to the shop's bare HTTPS origin with no final slash, path,
credentials, query or fragment. This origin serves the public PricingService,
checkout and Account for the same issuer. Omit it for a file-only edition.

An owner pressing **Check price online** sends an empty JSON object to
`POST /api/v1/license/offer`. The local service calls the packaged shop's
`PricingService.GetPricing` with no cookies, license or photo data. It allows
eight seconds and a 1 MiB response, and refuses redirects. The offer must be
a single displayed, fixed household price with two currency decimals,
matching the bundle and granting `image-tools` the `batch` feature. It must
have no introductory terms, credits or usage limits. The response contains
only `price_id`, `amount_cents`, `currency` and `test`. A missing or ambiguous
offer returns 404. A shop connection failure returns 503. There are no
automatic catalog checks. The shop rechecks the selected price at checkout.

The desktop owner imports the signed text as `{"token":"…"}` at
`POST /api/v1/license`. A 64 KiB limit applies. `GET /api/v1/license`
returns eligibility and status for the installed release, the optional
shop origin and the release cutoff when available. The two local license
operations make no network requests to the shop. Neither response
contains a receipt identifier, token or email address. The underlying
`FileLeaseStore` keeps owner-only files in the application state directory
under `household-license`. Guests, other apps, shared identities and
test-mode requests cannot import files into that store or check prices.

| Desktop status | What to do |
|---|---|
| `free` | Keep editing individual photos, or open a signed file. |
| `active` | Use batches on this release. Check the update cutoff in Settings. |
| `newer_release` | Use a covered release or a license that covers this release. |
| `not_included` | Choose a file that includes batch editing. |
| `refunded` | Keep editing individual photos or import another purchase. |
| `unavailable` | Reopen the file or get a fresh copy from Account. |

## Replay the business transition

From the Image Tools directory, run the isolated cross-scenario test with a
local Docker engine, the shop's PostgreSQL test image, OpenSSL, Chrome, Playwright,
and the normal Go and UI build dependencies.

```sh
python3 -B scripts/browser/purchase.py
```

Set `IMAGE_TOOLS_STUDIO_PROOF` to a new output directory to keep screenshots
and video. The test builds both UIs and uses a disposable issuer. The
shop API test exports its catalog and purchase responses. A local TLS server
answers desktop pricing requests, and the browser uses those exported
responses in the compiled shop with a synthetic signed-in account and
provider redirect. The test checks free editing, review, cancellation,
return, file download, activation and a batch. A second fresh installation
restores the same file without a reachable shop, imports a signed refund
mid-batch, refuses the old file and undoes the earlier edits. The shop's
`site.test.tsx` separately checks the refund form using a local double.

These checks use synthetic buyers and swatches. A production offer, real
payment and refund, operator approval, platform signing, a human installation
trial and hosted credit reconciliation remain separate release checks.
