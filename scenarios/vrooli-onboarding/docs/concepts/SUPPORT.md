# Supporting Vrooli

The website records one-time support and paid plans. Both unlock the world
collection in Vrooli Onboarding and Prompt Manager. Local work stays free.

## Check a missing payment

1. Open Account in Onboarding on the computer that needs the collection.
   Sign in with the email used at checkout. Use the code on another device
   or complete the browser sign-in on this computer. An address is shown
   only to someone who can manage this computer's sign-in.
2. On Support, choose **Look again**. If a different email was used, sign
   out and sign in with that email. A missing payment can take time to reach
   the website. Check the receipt before considering another payment.
3. Return to Prompt Manager. It reads the same record when the tab becomes
   visible. **Check again** in its support dialog asks the website directly.
   Repeat sign-in on a second computer to get its own record.

## What each answer means

The [shared account client](../../../../packages/monetization-go/README.md#signing-this-computer-in)
gets a signed record from the website. Each app verifies the signature using
issuer keys held separately from that record. Cosmetic access can continue
offline for up to 90 days from issuance. Signing out leaves this record in
place. A signed-in computer asks again on a read after 24 hours, or on a
manual check. A confirmed refund replaces the previous answer. Saved artwork
and local preferences stay on the computer.

Onboarding hides payment links if the website has no visible production
support prices, the record cannot be verified, or a signed-in computer has
yet to receive an answer. An account holder can still check for an earlier
payment. A missing credential store prevents sign-in and checkout here.
If the invitation preference cannot be read, the balloon stays hidden.

## Website release checks

1. Have the owner choose the one-time support prices and create the live
   product. Keep test prices hidden.
2. Configure the live Stripe destination at
   `https://vrooli.com/api/v1/webhooks/stripe` for at least
   `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
   `charge.refunded` and `charge.dispute.closed`. Keep existing subscription
   events enabled. Provision the signing secret and
   [restricted key](../../../landing-page-business-suite/docs/reference/STRIPE_RESTRICTED_KEYS.md)
   through the website's credential authority.
3. Release the website API, device sign-in table, UI server, device page,
   checkout, billing administration and catalog changes together. Confirm
   `/.well-known/jwks.json` contains an issuer key and `/auth/device` shows
   the code form. An empty success response fails the check.
4. Publish the live price in the production catalog as a visible
   `supporter_contribution` with tier `donation`. Allow up to an hour for a
   cached price list or use **Look again**.
5. With the owner's authorization, verify a live checkout, webhook delivery,
   both apps on two computers and a full refund followed by a new check.
   Leave another checkout unpaid for two minutes. Inspect Billing, the
   `payments` dependency on `/health` and `checkout_confirmation_failed`
   logs for missing read permissions.

The website asks Stripe about open checkouts after a missed payment event.
Once a payment is recognized, subsequent refunds, renewals and cancellations
still depend on webhook delivery. Verify delivery and resend missing events
before asking the person to check again.
