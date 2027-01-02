# From public comment to reviewed reply

Choose the campaign that contains the published post. If someone published it elsewhere, import it through Accounts first.

1. Open **Inbox → Check replies** and choose the public post. Use **Manual** to record the reader's public name, comment and HTTPS comment permalink. Use a link that identifies this particular comment. Saving the same link again leaves existing drafts and resolved conversations intact.
2. Select the conversation. **Suggest reply** proposes a local starting point from the question and post. You can edit it, replace your draft or resolve the conversation without replying.
3. In **Review reply**, check the public identity, original comment and exact text. The operator can choose **Begin manual reply** to save a hold. Wait for confirmation before acting. Channel Manager never sends a reply. After an interruption, inspect the original conversation and use **Record existing reply** only for an actual response. A new public reply permalink must identify a distinct response. A repeated parent URL or a confirmation number alone cannot prove it.
4. **Turn answer into a post** opens an empty draft on the same channel. Write the public version without identifying the reader. No conversation text is copied.

## Ask Agent Manager

Enable Agent Manager in **Settings → Integrations**. Expand **Ask Agent Manager** under a proposed reply or suggested follow-up, review the inputs and choose **Save task for review**. Channel Manager sends the post copy and, for replies, the public comment. It omits the name field, draft, credentials and private profile. Check for personal details in the text itself.

The task ID appears in Activity. Review the task in Agent Manager before starting a run. Copy any proposed text back to the reply editor for review. No run starts from the save operation. Identical inputs address the same task. If confirmation fails, check that task before retrying.

## Preview a Device Control reading

Use **Inbox → Check replies → Device Control** after enabling Device Control in Settings. Enter the execution ID of an already completed workflow and inspect the returned comments and view count before choosing **Import new activity**. Views are a sourced observation on the selected post. They do not establish a visit or an order.

The workflow must have permission to read that public post and collect extracted data. One completed Evaluate step on the post's exact HTTPS receipt URL must return a string beginning with `channel_manager_v1:` followed by JSON. For a page you control, the following example reads public fields marked in its HTML.

```js
(() => {
  const comments = [...document.querySelectorAll("[data-public-comment]")].map(item => ({
    name: item.querySelector("[data-name]").textContent.trim(),
    text: item.querySelector("[data-comment]").textContent.trim(),
    url: item.querySelector("a[rel=bookmark]").href
  }))
  return "channel_manager_v1:" + JSON.stringify({ comments })
})()
```

Use selectors specific to the page. The payload may include a nonnegative whole-number `views` count, including zero. Keep it within 128 KiB and 100 comments. Each comment needs a unique HTTPS permalink. Do not include private fields. Channel Manager reads the execution timeline through Device Control and returns only these fields. A missing marker, redaction, ambiguous result, wrong post URL or inaccessible execution leaves the saved workspace unchanged. Use manual import for unsupported sites or receipt IDs.

## Connected operations

Both endpoints use JSON, require a verified operator and refuse calls from an isolated test workspace. Browser integration preferences control the UI. The owner service separately decides access.

| Operation | Request body | Result |
| --- | --- | --- |
| `POST /api/v1/assistance/task` | `{"kind":"reply","post":"Open today","comment":"When?"}` or `{"kind":"followup","post":"Open today"}` | Confirmed task ID |
| `POST /api/v1/assistance/reading` | `{"id":"<execution UUID>","receipt":"<public post HTTPS link>"}` | Preview with comments or views |

The preview does not save activity. Confirmation uses the workspace's revision check. Channel Manager never requests a password, code or browser session for this workflow.
