# When something fails

A sentence says what happened and what to do, for somebody who never saw Vrooli.
The code is for programs. Domains return plain Go errors; `handlers/<domain>` gives
them a code. Nobody has to read the sentence to choose what to do.

| Code | Means | Do |
|---|---|---|
| `invalid_argument` | the question itself is wrong | correct it |
| `not_found` | no such app, change or key | read the list again |
| `aborted` | something moved since it was read | plan again, and show the new plan |
| `failed_precondition` | something is in the way, and the sentence names it | clear it first |
| `unauthenticated` | nobody vouches for this caller, so they can only look | open the page on the computer itself or through your own address. Sign in, where this installation asks for that |
| `permission_denied` | this caller may not. For an agent, `Vrooli-Way-Url` says where a person can | give the person that page |
| `unavailable` | a key store, the control plane or another computer does not answer | repair or wake it, then try again |
| `deadline_exceeded` | it took too long | try again |
| `data_loss` | a record on the disk is damaged | look whether everything works |
| `internal` | a fault of ours | read the log |

One thing that cannot be read costs its own row, never the whole answer. The row
says `not known` and why. What is needed and not known is not ready.

No sentence and no log holds a key.
