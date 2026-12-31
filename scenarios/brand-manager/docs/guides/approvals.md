# Approvals, guides and alerts

## Approve a version

Open a brand and choose **Approve**. To request a review first, open **More → Mark ready for review**. The draft appears in Activity. **Ask for changes** returns it to draft with the review note. No message is sent to a teammate.

**Settings → Approvals and alerts → Who can approve** controls verified agents. It uses the same policy as **Agents and connections → Approve a version**. The operator retains approval rights. The setting cannot grant installation access.

**Always look twice** asks the local Ollama model for an opinion before approval. It reviews the written brief, palette, type and voice. Inspect the artwork yourself in the preview. If the model is offline, the approval stays pending. Restore Ollama or disable this optional setting. An agent’s review never approves a version.

The review request is a POST to `/api/v1/workspace/brands/{id}/review` with the proposed brand document and next version number. The response has `text` and `date`. Approval is a separate PUT to `/api/v1/workspace/brands/{id}`. When review is required, the server returns HTTP 409 if the guide, editable logo, PNGs or version differ from reviewed content. The approved snapshot retains the review under `secondReview`.

Applying a draft to an app previews its files before approval and delivery. If delivery fails after approval, keep that version and retry from Places. To revisit an old decision, open **More → Versions → Restore**. This creates a draft and leaves later versions, logo ideas and app links intact.

## Share the guide

In **Guide → Share**, copy Markdown, print or save a PDF, get an agent package, or create a read-only link. Links capture the currently visible guide, including unsaved draft content. Check the wording before sharing. The server stores an independent snapshot under `shares/` for the link and never exposes the editable document through that link. Server and tunnel access rules still apply. Anyone with access and the link can view this snapshot until it expires after 30 days. The next link creation removes expired snapshots. Brand Manager does not send the link.

## Alerts

The Activity page can show review requests, changed or outdated apps, unmanaged logos, places awaiting manual checks, finished logo rounds and a weekly summary. A place becomes due when a new version is approved. Confirm it in Places after updating the sign, site or listing. The weekly summary counts brands edited since Monday in your local time.

**Send alerts through Chimesail** is off by default. Enabling it sends aggregate pending counts and selected round completion notices through the Notification Hub CLI while the library is open. The first visit each week triggers the weekly alert. The hub chooses channels according to your delivery preferences. Names, artwork, prompts and review notes stay here. If delivery fails, use **Activity → Retry alert** after checking the hub connection. The server rejects routed test sends and requests without an enabled setting.
