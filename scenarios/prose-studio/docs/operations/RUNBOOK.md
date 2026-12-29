# Runbook — Prose Studio

## Before changing a data directory

Diagnose a failed start, stale client or interrupted save. Before changing a data directory, follow the [desk backup and recovery procedure](DESK.md).

## Start / Stop / Status

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
vrooli scenario wait prose-studio
make status
make logs
make stop
make test
```

After a restart run `vrooli scenario wait prose-studio`. Do not start API/UI binaries directly. The lifecycle owns process
naming, ports, health checks, and logs.

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Scenario does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in `../internal/PROBLEMS.md`. |
| API unhealthy | `/health`, SQLite path, API logs | Run `make setup`, verify writable data dir | Check `INTEGRATIONS.md` for dependency expectations. |
| UI blank or stale | UI port, browser console, `ui/dist` freshness | `make setup` then `make restart` | Add troubleshooting entry if recurring. |
| CLI talks to old API | `prose-studio status`, configured API base | Reinstall via `make setup` | Update CLI reference if command changed. |

## Backup / Restore

For an upgrade or rollback, follow [desk operations](DESK.md) to rehearse a consistent SQLite backup and a separate copy of the review owner. Check source hashes and restore on a disposable installation first. For individual projects, use [library backup](../guides/settings.md) to add copies without replacing current work.

## Maintenance Tasks

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect logs | as needed | `make logs` |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment tiers and release checklist
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — logs, metrics, and health signals
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration

## Collecting articles in a private writing set

Prefer an authored publication export. X posts and replies require a local export with direct messages excluded. The collection worker has no X browser path.

For a Substack article, check `prose-studio corpus collection capabilities` on the installation. The local reader uses the signed Agent Manager browser context available to the API process. A regular unsigned installation can import exports. Do not set a token manually or paste credentials into Studio. The installed Vrooli CLI, Device Control API and Chrome extension must all support article observation. See [browser access](../../../device-control/skills/browser-agent-access/SKILL.md) for consent and session ownership.

1. Open the article yourself and use **Share this tab**. Choose the destination writing set, lowercase publication subdomain, lowercase author handle without @, inclusive publication dates, accepted item limit, page limit and deadline. Limits are 1–50 and the deadline is within 24 hours. Supply the canonical HTTPS article address without tracking parameters and the fresh share UUID. The reader attaches to this offer only, reads once and releases the session. It does not navigate or sign in.
2. Inspect the page count, last acknowledged address, exclusions and gaps. Each additional read needs an explicit offer. The CLI accepts a private request on stdin with `prose-studio corpus collect SET_ID --request-json - --if-revision SET_REVISION --idempotency-key ACTION_ID --wait 45s`. Send the fields below, substituting a real future UTC deadline and a fresh offer in memory. Keep shares out of command history and saved files.

   ```json
   {"mode":"sharedTab","sourceKind":"substack","publication":"letters","origin":"https://letters.substack.com","authorId":"writer","from":"2025-01-01","through":"2025-12-31","limit":3,"pageLimit":5,"deadline":"UTC_DEADLINE","articleUrl":"https://letters.substack.com/p/one","sharedTab":"OFFER_UUID"}
   ```

3. Check `prose-studio corpus collection status COLLECTION_ID` after a timeout or restart. Wait one minute for an interrupted read to become resumable. Retry a lost reply with the identical request, revision and key. Use a new key for a new action. For `corpus collection resume COLLECTION_ID --if-revision COLLECTION_REVISION --request-json -`, supply only `articleUrl` and `sharedTab`. Use any unacknowledged article in the same publication. Login, share and permission failures leave the cursor unchanged. Respect the recorded retry time and any longer site restriction. A changed set requires a new collection.
4. Use `corpus collection finish COLLECTION_ID --if-revision COLLECTION_REVISION` to stop early. Reaching either limit with eligible articles also opens review. Use `corpus collection preview SET_ID IMPORT_ID` in private to inspect the actual rows. Check authorship and omissions, especially inline quotations and unmarked third-party text. A small sample of offered pages cannot establish a complete archive. Use `corpus import SET_ID --commit DIGEST --if-revision SET_REVISION` only after reviewing the matching preview. Imported samples start excluded from training.
5. To revoke pending work, use `corpus collection cancel COLLECTION_ID --if-revision COLLECTION_REVISION`. This discards staged rows. After commit use sample withdrawal. If release is uncertain, stop sharing in Device Control. Setting `PROSE_STUDIO_COLLECTION=off` blocks new browser reads while preserving status, cancellation and review.

## Import your X posts or replies

Use an archive you exported from your own account. Studio reads the numeric account ID and handle from `data/account.js` and posts from `data/tweets.js`, numbered tweet parts or legacy `data/tweet.js`. In the UI select just these files from the extracted archive. The CLI accepts the ZIP itself. It opens only the allowlisted entries, ignores messages, contacts and media, and parses the JSON assignment without running scripts. It accepts up to 96 MiB of uncompressed post files. The browser accepts 64 MiB in total.

Choose original posts or replies separately and confirm the archive's numeric author ID. The reader uses the account file when a post lacks its own author field. A modified or mixed archive cannot prove authorship. Check the preview against the original before importing. Marked reposts, quoted posts, protected or incomplete material and foreign bylines are omitted. The reader removes links and leading reply mentions. Replies retain the conversation ID or earliest known parent in the selected rows. Unmarked quotations and missing parent links may still require manual review.

For the CLI, pass the local file with `prose-studio corpus collect SET_ID --x-archive PATH --if-revision SET_REVISION --idempotency-key ACTION_ID --request-json -`. On stdin provide one object like the following, replacing the account ID, dates and deadline. Choose `x_reply` for replies. Dates are inclusive in UTC. The deadline must be within 24 hours.

```json
{"authorId":"123","sourceKind":"x_post","from":"2025-01-01","through":"2025-12-31","limit":1000,"deadline":"UTC_DEADLINE"}
```

Studio checkpoints at most 256 pages of up to 500 records each and stops at the chosen item limit, up to 10,000 accepted items. A partial result can be reviewed early or resumed using the same source files and client. For a CLI interruption run `prose-studio corpus collection status COLLECTION_ID`, then `prose-studio corpus collection resume COLLECTION_ID --x-archive PATH --if-revision COLLECTION_REVISION`. Compare the accepted count, skipped reasons and last accepted post ID. Follow the same preview, digest commit or cancellation steps as for articles. No posts enter the writing set until commit. Imported posts remain excluded until you review their use. Disabling collection also prevents new archive pages.
