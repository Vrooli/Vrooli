# Recovery after a failed request

## Shared contract

Use the [shared error contract](../../../template-manager/docs/internal/ERROR-HANDLING.md). Keep service failures separate from successful empty reads.

## Scenario details

| Failure | Safe next step |
| --- | --- |
| Initial workspace read | Offer retry. Starting fresh could hide previously saved work. |
| Save conflict (409) | Save a private copy, reload the stored version and compare changes. Do not overwrite a newer revision. |
| Oversized save (413) | Preserve the draft, reduce embedded media and prefer released references. |
| Validation failure (422) | Correct the named field or restore the missing source before resubmitting. |
| Result conflict (409) | Inspect the original receipt. A changed identifier can double-count the same sale. |
| Interrupted publication | Keep the original attempt and check the destination. A transport failure cannot establish whether the effect occurred. |
| Unverified business or notification access | Keep local work available. Verify membership or recipient with the service before retrying. |
