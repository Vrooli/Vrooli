# Private review copies and deliverable verdicts

Prose Studio keeps two decisions separate:

- A **private final read** is a writer's own note on a desk copy. It creates a local `Final read` version, stores the private review note, and leaves every other reviewer's open notes and flags untouched. Open notes stay open and a piece with open notes keeps the `open` status even after it is marked reviewed.
- An **authorized deliverable verdict** belongs to the shared review ledger (`tools/deliverable-records`). It is recorded only through `scripts/review_ledger.py` for the copy owned by Prose Studio. It never publishes, approves a send, or edits a draft.

## Opening a review copy at the desk

`POST /api/v1/review/items/{id}/piece` reads `review_ledger.py show`, which returns the verified copy, its open findings, its flags and dismissals, its ledger binding, and the trusted reviewer identity. The desk accepts the copy only when all of these match:

1. **Owner**: the ledger `owner` path resolves to the installation's configured review owner. The route never accepts an owner from a header, query string or body.
2. **Exact copy and version**: `kind` is `copy`, the text hash matches `sha256`, `manifest_sha256` is present, and the requested `version` matches the ledger item.
3. **Reviewer**: the ledger reviewer identity is `prose-studio`. Another reviewer's or a caller-supplied value is rejected.
4. **Open issues**: the `open` finding list is present and each finding has a nonempty label and a `low`, `medium` or `high` severity.
5. **Ledger binding**: `review_binding` is recomputed from the resolved owner, deliverable ID, version, manifest and copy digests, flags and dismissals, and must equal the supplied digest. A changed manifest, flag or dismissal state therefore cannot reuse an old private copy association. Reopening the same verified state reuses the private working copy; changing its text reports `changed: true`.

A rejected copy returns `409` with a recovery message. Do not retry with the old JSON: run `python3 scripts/review_ledger.py show <id> --json` again, inspect the changed copy or flags, and reopen from the fresh result. Old private copies stay in the library; opening under a new binding creates a new association instead of linking stale state to existing edits.

## Recording an authorized verdict

`POST /api/v1/review/items/{id}/verdict` is owner-scoped to the installation's configured ledger owner and accepts only an operator verdict:

- `deliverable_id` matches the path, `version` is present, and `sha256` and `review_binding` are lowercase 64-character digests.
- `judge` is absent or `operator`; `source` is `hub`, `operator-chat` or `operator-file`. Critic identities and `critic-file` are refused at this surface.
- `review_binding` is required by the HTTP surface. The ledger rejects a changed or stale binding before recording; reload the item and read the exact version again.
- Recording a verdict does not dismiss or resolve related-work flags. Review open flags separately through the ledger.

## Related-work flags

`POST /api/v1/review/items/{id}/flag` always runs the ledger helper with `--owner` set from the server configuration. Caller-supplied owner or reviewer fields in the body are ignored, and the source is the deliverable in the path. Flags open work on each target until that target is independently assessed for the aspect or the flag is dismissed.

## Verify the boundary

From `scenarios/prose-studio`:

```sh
go -C api test -count=1 -run 'Test(LedgerBinding|ReviewCopy|DeskReviewedPreservesOpenIssues|EditorialReview)' ./internal/prose
go -C api test -count=1 ./handlers/review
python3 -m unittest scripts/test_review_ledger.py
```

The Python tests cover the ledger binding, reviewer field and rejection of stale bindings. The Go tests cover forged owner/copy/reviewer/open-issue/binding states, rebinding on flag changes, HTTP verdict review restrictions, and open notes remaining open when a private final read is recorded.