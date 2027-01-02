# GPU reservations at the request boundary

The Linux managed workers for Whisper, Kokoro, speaker verification and
reranking run behind a private upstream bridge. The bridge admits only the
public edge process. Clients use the normal resource endpoint.

| Event | What the managed edge and controller guarantee |
| --- | --- |
| GPU launch | The controller obtains the full work budget before starting a worker. A fresh launch can use a declared CPU fallback if admission is refused. |
| Healthy worker | The lifecycle owner verifies the supervised worker, private bridge, namespace and selected CPU arguments or environment. The edge checks its own identity, the worker generation and the live Unix peer. |
| Idle GPU worker | The broker can reduce the reservation to freshly attributed device memory plus sizing headroom. An incomplete measurement cannot authorize a reduction. The work budget remains recorded as the preferred amount. |
| New work | The edge checks every POST and other mutation, including alternate inference routes, and obtains any missing GPU budget without reclaim. It checks the actual work connection against the admitted bridge before sending data. |
| Completion | The last response starts the idle debounce. A drain waits for in-flight work and its idle report. A newer request prevents a delayed idle report from shrinking its reservation. |
| CPU work | Verified CPU placement needs no GPU grant. A retained zero-byte CPU record receives activity and heartbeat updates. A missing GPU claim never proves CPU placement. |
| Missing owner or grant | A declared work route can invoke `vrooli resource start NAME --no-reclaim` once, then rechecks placement and admission. Health checks cannot wake the model. A surviving edge stops renewing a departed worker. |

If the broker refuses the burst or cannot verify the worker, the edge returns
HTTP 503 with `Retry-After` before sending work to the backend. Check
`vrooli capacity list --owner NAME --active` and `vrooli resource status NAME`.
Busy GPU capacity can clear when other jobs finish. An ownership or bridge
failure requires a healthy managed placement. The edge never restarts a running
GPU worker to evade a refusal.

A disconnect after forwarding also returns HTTP 503 when a response has yet to
start. The edge does not replay a submitted body. Review the operation before
retrying a request that could have changed state.

## Placement and rolling upgrades

The resource CLI can enroll a private worker automatically under an older
controller, including launches with only `--parent-pid`. The first heartbeat
or work request obtains the owner's placement proof. A changed worker or
bridge requires fresh proof. Both a failed idle report and an inconclusive
measurement stay pending for the next heartbeat. The full reservation remains
available to the worker. Once idle sizing settles, renewals skip GPU measurement.

A controller that sets `VROOLI_ACTIVITY_EDGE_RESIDENT` owns enrollment through
`POST /resident`. Its edge waits for that binding. Only this mode advertises
`X-Vrooli-Resident-Admission` on readiness because CPU handoff also depends on
controller behavior.

On the private control socket, `GET /resident` reports the mode, verified
placement, in-flight count, activity and pending idle report. Reading status
never wakes a worker, enrolls it or touches its claim. In owner mode,
`POST /reconcile` obtains fresh proof after health checks and retries idle
sizing, even after a previous sample retained the full budget. A request
already in progress keeps its work budget through completion.

For example, inspect a running reranker with the following command.

```sh
resource-reranker capacity reconcile --check --json
```

A current edge reports its enrollment mode, `verified`, `pending_idle`,
`owner_pid`, `held_bytes` and `work_bytes`. A `would_refresh` preview reports
the live verification separately from a proposed replacement. Only the
currently serving process can be verified. Older edges without the status
endpoint remain unverified. If the installed
CLI has changed, `resource-reranker capacity reconcile --json` can drain and
replace the outdated edge and its single-peer bridge while the worker stays
loaded. The same command exists for Whisper, Kokoro and speaker verification.
This lifecycle operation requires an idle, unprotected GPU grant or verified
CPU launch. It checks the supervisor, private network, paired process records,
executable and arguments. A service with a direct, unverified listener keeps
its reservation. There is no controller upgrade or host reconfiguration step
for owner enrollment.

Run the regression tests without launching a model from the repository root.

```sh
go test ./packages/capacity/activityedge ./packages/capacity/companion ./packages/capacity/residentcli
go test -run 'Resident|RerankerCapacityUnload|ManagedSpeaker' ./internal/resources
```
