# Measure search results

Choose the project, check its website and customer goal, then open **Results**. Each project keeps separate reports for its website addresses. Changing the primary address switches reports. A second project using the same address starts with its own archive.

## Read a trend

Choose Shown, Clicks, Visits or Goals. Shown counts appearances in search. A click takes someone out of search. A visit comes from site analytics. A goal counts the action you defined, such as a completed booking. Verify the action definition and attribution with the data owner before comparing outcomes.

The chart ends on the most recent reported date. A reporting window can include dates with no readings. The chart spaces reported days evenly, skipping missing dates. A dash means missing or incomplete counts. A zero means the source reported zero. Only complete, consecutive windows with the same source and breakdown support period comparison. A change in traffic alone cannot establish what caused it.

Select a peak, or use the arrow keys and Enter, to see the dated readings. Daily table provides the same detail for older dates. In a page breakdown, the stacked layers show the largest pages for the selected metric and combine smaller pages. **Investigate in Now** carries a selected reading into a task for review. **Export** saves the normalized JSON, including source timestamps and SHA-256 digests. Treat reports and search terms as private data.

## Import measurements

Use **Import** to choose a UTF-8 CSV or paste rows. Search Console’s English Dates export works with Date, Clicks and Impressions. Other providers can supply the same columns. The importer accepts whole numbers and ISO dates. Optional columns are Page, Query, Visits and Goals. A template for page-level readings follows.

```csv
Date,Page,Clicks,Impressions,Visits,Goals
```

Use the same breakdown throughout the file. Include only mutually exclusive rows, with one row per date, page and query combination. Use root-relative paths or URLs on the project origin. The importer drops URL parameters and fragments. Combine variants before uploading. Remove personal information from search terms. Keep blank optional counts for unknown values. Align analytics dates with the search report’s time zone and use the same traffic segment.

Review the date range and count of replacements before saving. Each imported date replaces that entire day, including earlier page details, visits and goals. Dates outside the import remain unchanged. Revision conflicts require refreshing and reviewing the import again. Limit each import to 10,000 rows, 3 MiB of file data, and a JSON request under 4 MiB. The combined report has a 4 MiB limit. Use daily totals for large properties.

## Read Search Console

For a one-time import, open [Search Console](https://search.google.com/search-console), select your website, and choose **Performance → Export → CSV**. Unzip the download and choose the daily file with a Date column in **Results → Import**.

### Connect the trusted desktop

1. Choose **Results → Search Console → Set up direct access**. The initial check uses local setup metadata only.
2. Enable the Search Console API in Google Cloud and create a [Desktop app client](https://console.cloud.google.com/auth/clients). Save its JSON privately outside the repository with owner-only permissions.
3. Run `integration-hub connect gsc` in a terminal on the trusted desktop. Choose the file in the desktop picker and approve read-only access in your browser. The [Integration Hub setup guide](../../../integration-hub/docs/START-HERE.md) covers existing accounts and sign-in checks.
4. Choose **Check setup again**. Select the exact verified URL prefix or domain for this website. Choose **Read search results** to authorize one read for this project. If this installation has an administrator-configured grant, the project uses that grant exclusively.

Only a local trusted-device session can use the desktop grant. The pinned read-only connector checks accessible properties privately before querying the exact selection. A broader match, a changed property in the response or a page outside the project path rejects the read. Trace receives normalized measurements and never opens the Google credential file. No Google call runs when you view the setup panel.

### Administrator-managed access

A workspace administrator can provision one scoped read-only connection per API process. Supply these values through the installation’s secret configuration.

| Variable | Meaning |
| --- | --- |
| `SEO_GSC_PROJECT_ID` | The project ID displayed in Results → Search Console |
| `SEO_GSC_PROPERTY` | Exact verified origin with trailing slash or exact host as **sc-domain:example.org** |
| `SEO_GSC_ACCESS_TOKEN` | Short-lived Google access token granted the **webmasters.readonly** scope (https://www.googleapis.com/auth/webmasters.readonly) |

Keep credentials outside the repository and UI. Refresh credentials through their issuer and reload the API environment when they expire. No desktop credential is consulted when the server has grant configuration.

Enable Search Console in site settings and choose **Read search results**. The [Search Analytics query](https://developers.google.com/webmaster-tools/v1/searchanalytics/query) requests finalized web data by date and page for the project path and descendants for a 56-day window ending three days ago in Pacific time. This is an explicit read. No startup or periodic collector runs. Google may omit low-volume rows, and page-level totals can differ from property totals. An empty response, exceeded row limit, missing permission, scope change or stale revision preserves existing readings. The API stores normalized rows and a response digest. It discards raw provider payloads.

## API and migration

Use the same workspace authorization as project reads. Append `?project=<project-id>` to each route below.

| Route | Input and effect |
| --- | --- |
| GET `/api/measurement/summary` | Current record with revision and `data.days`, empty before the first import |
| GET `/api/measurement/provider` | Returns administrator grant status (`configured`), project permission (`allowed`), desktop metadata (`desktop`) and eligible property names derived from the project URL (`properties`). Configuration alone gives no proof of Google access. |
| POST `/api/measurement/import` | JSON fields `projectRevision`, `revision`, `csv`, and `preview`. Set preview to true to validate without saving. |
| POST `/api/measurement/collect` | JSON fields `projectRevision` and `revision`. Omit `desktopProperty` to use the administrator grant. An explicit `desktopProperty` selects a single exact desktop property for this read. |

Use the latest project revision and the summary record revision, initially zero. The project record history retains earlier saved revisions. The former startup fixture archive at `SCENARIO_DATA_DIR/measurement/archive.jsonl` remains untouched and excluded from live reports. Provider swaps and host-only summary requests are retired.

The separate POST `/api/measurement/check-url` operation accepts an HTTPS URL in the `url` field for exact operator-managed hosts listed in `SEO_MONITOR_HOSTS`, comma separated. It is disabled with an empty list. An HTTP `404` response adds a local receipt without query parameters to `SCENARIO_DATA_DIR/measurement/alerts.jsonl`. Delivery to a notification provider requires a separate integration.
