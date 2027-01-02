# 75-file queue reproduction

Date: 2026-12-09

## Offline reproduction

`api/internal/stagedmessages/queue_reproduction_75_test.go` exercises a
correlated 75-file staged head and 19-file worktree tail through immutable
capture, durable queue acceptance, post-capture drift, and stale classification.
It uses `repositorySnapshotGitFake` and temporary files; it does not launch
Git, write an index, contact a provider, or touch the operator's primary
repository. Exact path sets and snapshot digests are read back from SQLite
after the stale transition.

Run after the GCT safety admission gate:

```sh
cd scenarios/git-control-tower
make safety-admission
cd api
GOCACHE=/tmp/gct-go-build-cache GOTMPDIR=/tmp go test ./internal/stagedmessages -run '^TestQueueReproduction75(FileSelectionPersistsExactSubject|Plus19StaleTailKeepsExactPaths)$' -count=1 -v
```

Observed fixture result: all 75 head paths and all 19 tail paths were preserved.
After changing `src/tail/tail-07.txt`, finalization detected the saved-content
mismatch; the stale row retained the original 19 paths and digest. Queue-only
did not start a provider. Capture made two reads each for `rev-parse`, `diff`,
and `ls-files`, plus two batched `cat-file` reads. Recorded milliseconds are
from the in-memory fixture and are not a production latency estimate.

## Live evidence and limits

At 2026-12-09 06:08:32 UTC, the read-only live Rigel read reported a healthy API
(port 18710), 588 suggestion jobs, 587 terminal, and 58 failed. It had only two
capture-to-stage samples and two capture-to-suggestion-job samples; the latter
had p50 4,425 ms. There were 306 unknown runner-start observations and no
dispatch that exceeded the current stuck threshold. These small, incomplete
aggregates do not locate the reported 75-file bottleneck.

Earlier retained read-only evidence showed a 75-file staged head and a 19-file
tail marked stale about one second after creation. The fixture now reproduces
the stale classification from deterministic post-capture content drift, but it
does not identify which index or file transition caused the historical live
mismatch. Live primary operations remain read-only.

## Progression boundary

The queue state, revision checks, immutable selection, Quick authorization
receipt, start claims, and commit fence are persisted server-side. Queue-only
creates no provider work. Queue + Quick requires a verified human principal;
the server records that subject with the exact immutable selection and a
stable repository/selection/digest-bound request key. A server progression
loop admits authorized work and settles recoverable jobs without a browser.
Retries with the same key reconnect to one logical job. Changing an authorized
selection requires fresh Quick authorization.

Staging remains a separate human operation. Its GCT endpoint requires the
durable, single-use intent bound to the current mutation preview; the server
progression loop does not stage. The browser no longer dispatches Queue + Quick
provider starts, while the separate stage fence remains in place.
