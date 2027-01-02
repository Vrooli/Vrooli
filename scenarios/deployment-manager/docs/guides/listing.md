# Prepare an app listing

Open **Listing**, choose the app and edit its pictures, icon reference, words, monthly price or answers. **Save draft** keeps the whole listing in Deployment Manager’s routed SQLite store. A save never publishes files, changes a subscription or asks a shop for a review. The price table illustrates the rates stated under it. It has no access to payment accounts.

## Finish a draft from Your part

Select an app on the Street and choose **Start**, or use **Your part**
in Office for the whole portfolio. Save the monthly price, then answer
each question once for the shops shown. A follow-up about sharing shows
the collection answer for that app. You can change saved answers in
**Listing → Answers**.

**Save answer** writes the current listing revision. Another device reads
the saved draft and starts at the next outstanding question. **Later**
defers a question without recording an answer. **Stop for now** leaves
saved work intact. Save any text you want to keep before leaving.

The listing service groups questions by fact ID within each app. Two
shops can ask for the same fact in different words. Checking a published
installation is a separate shop task and opens that destination.

**Icon** checks the desktop source before showing Mac, Windows and Linux
previews. A dedicated `platforms/electron/assets/icon.png` takes precedence
over the web icon. The same validation runs during desktop generation and
packaging. When it detects a flat tile, stock placeholder or malformed PNG,
the editor marks those three previews in grey. This warning describes a
build input. Check the shipped application separately.

Apply the corrected **electron-v1** artwork in Brand Manager, then select
**Check again** in the warning. Rechecking preserves unsaved listing edits.
The preview reads source files up to 2 MiB. When the source is missing or
unreadable, the web preview cannot establish the desktop result.

Aquila and Nooch start with editable copy and preview artwork. Other apps start from their scenario declarations. The editor reads the applied 512-pixel web icon on each visit, so applying a replacement and reopening the page refreshes the preview. The preview keeps a dark tile’s colour, scales brighter tiles for white lettering and uses a pale colour from the icon when available. The yellow accent is a preview suggestion. The initial stands in for an unavailable icon. An app can declare [Brand Manager’s store profile](../../../brand-manager/docs/concepts/BRAND-ASSET-PIPELINE.md#store-v1) to prepare actual store files. The icon preview alone cannot prove what a shipped package contains.

## Prepare a Google Play page

Open the app’s Google Play shop and choose **Prepare Google Play page**.
Review the saved name and answers. Expand **More listing details** for the
short and full descriptions, category, public links and unanswered questions.
Choose **Edit listing** to correct missing or rejected text and save the draft
before returning. **Copy Answers** includes only answered Play questions.
If the browser blocks clipboard access, select the visible text manually.

Check the package ID against the signed Android build. The scenario name
cannot establish it. **Open Google** opens Play Console in a separate tab.
Follow [Google’s app setup instructions](https://support.google.com/googleplay/android-developer/answer/9859152?hl=en)
and review the declarations before submitting. **Later** returns to the shop.
Opening the console, copying text or leaving the page records no submission.

The app-scoped shops response includes `store_page` for Google Play. It uses
the saved listing revision, destination overrides and the same field checks
as the opening checklist. A field without a value needs attention. Answers
belong to the active Play question set. No other store’s private answers
are included in this projection.

## Answer a new store question

On Street, use **Read them** or **Read it** on the affected app. The listing puts unanswered store changes first, starting with the earliest deadline. Follow **Read the store notice** to check the original wording. Enter only facts you can confirm. The questions stay in place as you type. **Ready to save** means the local draft has a response for each new question.

**Save draft** records the answers for that app. The next device sees any remaining questions. Empty answers stay outstanding, even after the deadline. The local reminder clears when every question has a saved answer. Submit the declarations separately in the store’s own console.

Under **Stores that want them typed in**, each row counts completed answers. **Copy answered** copies only filled-in responses using that store’s wording. The button is disabled until at least one response is available. Review the text before sending it to a store.

[Apple’s age rating notice](https://developer.apple.com/news/?id=yxkh08us) adds declarations about location sharing and dating or relationship features from November 16, 2026. Complete them when updating the app or changing the age rating questionnaire, with January 12, 2027 as the deadline for all apps.

## Set a monthly price

In Office or **Listing → Price**, tap the amount to enter US dollars and cents directly. Both a decimal point and a decimal comma work. Leave out thousands separators. The plus and minus buttons change the price by one dollar. The draft can range from free to $1,000,000 a month.

**Free to try** sets a seven-day trial, a fourteen-day trial or no trial. The six-shop comparison models App Store and Google Play purchases at 15%. The other four rows assume web checkout at 2.9% plus 30¢ and optionally 4.2% for the tax service. These illustrations cannot establish actual store or payment provider rates. Verify the account and checkout route before publishing.

Changing the price asks who would pay it. **Leave it** restores the saved amount and audience while retaining edits to trial length, tax estimates and the rest of the listing. Saving records the draft. A draft price is never the live price: an agent may prepare the draft even when the Office rule for price says **Ask me**, because the public offer is set only by the operator's release decision. Billing, provider enrollment, subscriber notices and required consent remain separate operations.

## Work from the command line

Use the scenario slug as the key. Keep the file private because it can contain unreleased pictures and answers.

```sh
umask 077
deployment-manager listing get nutrition-planner > listing.json
# Edit listing.json and keep its app and revision fields.
deployment-manager listing save listing.json > saved.json
```

The equivalent route is `GET /api/v1/shops/listing?app=nutrition-planner`. Adding `view=editor` includes the artwork preview beside the listing. Send the full listing to `PUT /api/v1/shops/listing`. The response carries the new revision. HTTP 409 means someone else saved first. Read the current copy and reapply your edits. An agent’s write also respects Office policy. Only a person can confirm answers and papers; a price draft is an exception an agent may always prepare, since the live offer stays operator-gated.

Use English in the top-level `short`, `description` and `keywords` fields. Use `translations.es` and `translations.de` for other versions. The story allows 4,000 characters, the line 80, and the App Store keyword field 100 UTF-8 bytes. The editor counts Unicode code points in the one-line summary. When it exceeds a shop’s limit, the preview suggests the last whole word that fits. For an unbroken word, it uses as many characters as fit.

Each shop and language keeps a separate edit. For example, the App Store uses `overrides["ios.short"]` for English and `overrides["ios.short.es"]` for Spanish. Choose **Use suggested line** to remove just that edit. If the general summary fits again, it takes precedence while the shorter edit remains saved. The shop checklist identifies translations whose custom line still exceeds the limit.

Shop requirements in `packages/delivery-ramp-go/shops` drive the missing parts. Verify current store rules before submission.

## Produce a set of pictures

Choose the store, then **Use my own** to add each release capture. Enter the version and captions. Pictures have a stable ID and shape. Reordering preserves the ID and every caption. Hiding preserves the original image so you can bring it back. The saved document supports PNG and JPEG data URLs up to 4,096 pixels per side and a 12 MiB total JSON body. Keep the combined source images below about 8 MiB to leave room for encoding. Earlier design references use `preview:` and are always excluded from exports.

After saving, use the Graphics Studio CLI with its running service. The following command reads versioned captures in order and creates a fresh directory. Replace the sample version with the one on your captures.

```sh
graphics-studio listing-set saved.json 1.2.0 en app-store-6.9-screenshot,play.phone-screenshot ./pictures-en
```

Use a separate directory per language. Graphics Studio reads dimensions from its own surface catalog, preserves aspect ratios and renders captions in Archivo. Plain uses a centered device without a caption. An unsupported glyph, wrong version, missing caption or failed render stops the export before the directory appears. The output needs visual review. Export does not validate store acceptance, the origin of an uploaded screenshot or the language of the app inside it.

## Check the private evidence

Run `deployment-manager listing get nutrition-planner --editor` to inspect the draft alongside its artwork, latest capture and observed hosts. A host alone cannot tell you what data the app sent. If `contacts_error` is true, the host lookup failed. Keep the response private. Use `listing get nutrition-planner` without the flag for the editable document.

## Prepare public pages

Fill in **Answers** with text a person has checked. Unanswered facts remain unchecked. Enter HTTPS links for the website's help, privacy, terms and leaving pages when available.

```sh
deployment-manager listing pages nutrition-planner > public-pages.json
```

This read uses `view=pages`. It requires a saved revision and seven confirmed answers. Review the resulting `listing_pages` metadata fragment. Keep the draft, private notes and any sign-in details away from the public catalog. The website owner can merge the reviewed fragment into the matching app’s existing metadata as part of an authorized release. Exporting the fragment never updates the website.

Landing Page Business Suite reads the active bundle’s public app metadata for `/apps/<app-key>/privacy`, `/terms`, `/help` and `/leaving` under the same app prefix. Missing, mismatched or incomplete documents return the unavailable or missing-page view. Confirm each public URL from outside after a separately approved website release.

## Automatic picture refresh

An admitted Device Control session can return listing frames with its app-opening observation. Each frame names a stable page and a redacted capture from that same step. Deployment Manager matches the downloaded artifact digest to the candidate, waits for verified guest disposal, checks Office permission for pictures, checks each PNG against its evidence digest and commits the picture history and draft together.

A refresh matches each page by orientation and page ID. New captures replace the matching preview or previously generated pixels. Your captions, hidden choices, order and manual images stay in the draft. A manual image keeps its original version until you replace it. The editor shows how many source pictures changed. Old runs cannot overwrite a newer set. A changed draft causes the refresh to stop instead of overwriting the edit. No refresh approves a sale or publishes a version.

The online Device Control provider is still unconfigured. In this state a walk reports that it could not be verified and leaves the draft untouched. The [isolated Linux rehearsal](../../../device-control/verification/shopper/README.md) can produce a private preview manifest. It never updates the listing database or produces store evidence. Use [brand reconciliation](../../../brand-manager/docs/concepts/BRAND-ASSET-PIPELINE.md#reconcile-a-declared-brand) to inspect missing or stale brand assignments separately.

## Reviewing network contacts

Under **Answers**, expand **Addresses seen during the walk**. Each entry
identifies the shop, version, platform, check time and downloaded file.
The app list includes only hosts attributed to the downloaded app during
its useful action and corroborated by the guest network log. The second
list can include the browser, checkout or updater. A missing observation
does not establish that the app stayed offline.

The latest attempt for each shop and platform takes precedence. An
incomplete retry hides older results. The editor receives hostnames
and IP addresses without URL credentials, paths, queries or fragments.
The log is private review material. Check which services received which
data before writing answers. Copying store answers and saving the draft
use only the answers you entered.

When an address is malformed or an app contact cannot be matched to
guest traffic, the editor warns that some addresses could not be verified.
It shows the safe subset for investigation. The walk cannot qualify the
file or automatically replace listing pictures. Run a fresh walk with a
complete destination log before relying on those captures.
