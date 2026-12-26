# Error Handling

The first question about any failure here is whether a server may exist. So a refusal, a
fault and an unknown outcome stay three different answers all the way to the person.

| Answer | Means | Next |
|---|---|---|
| Refusal | It was looked at and turned down. Nothing happened and nothing was spent | Change what the reason names |
| Fault | It could not be done now | Look at the operation, then the same key again |
| Unknown | The provider may have done it | The engine finds out by itself. Never a new key |

## What a caller gets

Every call is Connect-RPC. `rental.Answered` in `api/internal/rental/answer.go` turns the
engine's errors into codes, and each handler does the same for its own.

| Code | From | In the pages |
|---|---|---|
| `failed_precondition` | A `Refusal`, with a gate and a reason | The reason in words |
| `aborted` | `ErrReviewChanged`: something changed since the review, or the review is too old. Nothing happened | A new review |
| `invalid_argument` | The request can't be read, or a value is wrong | The reason |
| `not_found` | No such rental, computer or provider | The reason |
| `already_exists` | The key was used for something else | Not reachable |
| `unauthenticated`, `permission_denied` | Nobody is signed in, or it belongs to someone else | The sign-in, then the same request once more |
| `permission_denied`, "this page may not ask that" | A web page of another address asked, without a proof of its own. See [which page asks](SECURITY.md#which-page-asks) | Never from our own pages |
| `unavailable` | The details are in the log, never in the answer | Not reachable, look at the operation |

A gate says what stands in the way: not connected, only looking allowed, key refused, no
limit, over the limit, no credit, an agent must ask, sold out, or can't be done at all. They
are the `Gate` values in `packages/proto/schemas/compute-manager/v1/rental`. Tell people the
limit or the credit they hit, with the number.

**A sentence for the page, the cause for the log.** An error that is written for a person says
so by its type, in `api/internal/plain`. Every other error may name files, queries or
addresses. So the page shows a plain sentence in its place, and the log keeps the cause.

`packages/compute-ui/src/press.ts` keeps one key for each press until it is answered, also
through a reload. Only a refusal frees the key.

## What a provider says

| Error | Means | What the engine does |
|---|---|---|
| `ErrCreateResponseLost`, `ErrProviderUnavailable` | The outcome is not known | Looks for the server by its mark. It never asks for a second one |
| `ErrSoldOut` | Nothing was made | Refuses, and frees the money |
| `ErrKeyRefused` | The key is wrong or was revoked. It proves nothing about a server | Says so under Accounts, and keeps a rental open |
| `ErrInstanceNotFound` | The exact id does not exist | The only proof that something is gone |
| `ErrNotOurs` | It does not carry our mark | Leaves it alone |

An adapter never passes on a provider's own answer, because it can hold account details.

**An end that fails** makes the rental `still_charging`. The engine asks again every minute
and its cost keeps counting. The [runbook](../operations/RUNBOOK.md#check-that-a-rental-really-ended)
says what a person can do.

**A list that breaks off** is not a shorter list. The comparison fails and is tried again, so
a missing page never makes a server look gone.

**Credit** has its own answer for "not enough": a 402 from the business suite is a refusal and
never counts as a fault of the business suite.

## Never in an error or a log

- A key, a password or a session, whole or in part.
- A provider's raw answer.
- A stack trace for a refusal. It is a normal answer.

## Cross-references

- [FLOWS.md](../concepts/FLOWS.md): the order of the steps a failure can break
- [INTEGRATIONS.md](../concepts/INTEGRATIONS.md): what happens when another app doesn't answer
- [SEAMS.md](SEAMS.md): how a test makes these failures
