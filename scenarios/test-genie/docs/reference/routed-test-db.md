# Routed Test Storage

Mutating browser workflows run against a live scenario process only when its
leased test storage is installed and verified. This applies to both database
and filesystem writes; restarting a scenario is not an isolation mechanism.

Workflow Health installs and verifies the lease before dispatch. Each request
to the leased target must carry both `X-Vrooli-Test-Mode: 1` and
`X-Vrooli-Test-Lease-ID` with the exact installed identifier. Neither marker
grants authority to select another caller’s lease. Missing storage, an expired
generation or a failed heartbeat stops the case. The teardown receipt records
the counters available from that owner.

Setup may write a single bounded parameter object to
`$PLAYBOOKS_SEED_STATE_DIR/seed-state.json` in the same private allocation as
the test database. Workflow Health owns the worker and journal, clears the
exact lease and retires that directory. A scenario-wide coverage file must
remain untouched. Applications with privileged features can expose a
restricted handler through `devrouting.WithIsolatedRoutes`. Unmounted routes
stay unavailable inside the lease.

Use `storage-manager validate scenario <name>` before enabling mutating E2E for
a scenario. It verifies the routed database/file seams and namespaced external
stores. Use `vrooli scenario test <name>` for the server-owned suite; Test
Genie records whether the scenario source remained stable.

For workflow authors, use explicit execution-mode and reset labels. Observer
workflows must contain only read-only nodes; mutating workflows require the
routed isolation contract and are rejected if it cannot be proven.

Direct CLI, Connect and REST clients must propagate both headers too. A test-mode
environment variable or routed-eligibility response alone does not prove that
the actual client routes its requests. Before its first mutating journey, verify
the current client transport forwards both headers, using a captured request or
a fixture-only read through that same transport. An empty list shared by both
stores is not a routing discriminator. Repair an unsupported client before
writing; an untagged request follows the ordinary primary-store path.

Async work must retain the admitted operation's pinned context through queued
jobs, runner callbacks, event sinks, terminal persistence and finalization.
Detach producer cancellation with `context.WithoutCancel` and give the owning
job its own cancellation and timeout. Starting an admitted effect from
`context.Background()` drops its storage pins; copying only the test-mode flag
also loses the exact lease generation. After clear, replacement or expiry,
the old operation must fail against its original pin rather than select a new
lease or primary storage.

At HTTP entry, register and wrap the handler with the same
`devrouting.Service`: use `RegisterWithFileRootsService` and that service's
`PinnedTestModeMiddleware`. The shared owner serializes pin capture with lease
install, clear and restart operations. The lower-level
`apihttp.TestModeMiddleware` only marks requests; it does not establish an
exact paired generation or refuse a missing lease.

Qualify those handoffs with actual leased SQL/file effects and an independent
primary-storage check. Routing counters cannot count an async effect whose
context lost the test-mode marker. A static storage-analysis pass does not
prove the runtime handoff. Notification delivery needs its own isolation proof;
correct persistence alone does not partition WebSocket subscribers.

Workflow Health binds browser headers to the installed API and the selected
UI through `BrowserProfile.header_origins`. Device Control checks every HTTP
hop and frame before forwarding a header. A redirect to another port cannot
carry the lease. For a new WebSocket from a trusted frame to an authorized
endpoint, Device Control supplies `__vrooli_test_mode=1` and
`__vrooli_test_lease_id` on the upgrade URL. The API accepts that pair only on
a GET WebSocket upgrade under development or explicit CI routing. Malformed,
duplicate and production markers cannot select a test pool. Existing sockets
retain their original classification.

## Planned graceful restart qualification

The existing install/heartbeat/clear protocol does not restore a lease after a
target-process restart. Reinstalling with the same identifier is not evidence
that the original file tree survived. A restart journey needs an explicit
shared-owner checkpoint and resume operation; until implemented and qualified,
do not simulate that result with a new root or a copied fixture tree.

The bounded protocol is for a quiescent graceful restart. The run owner stops
test producers and verifies its native jobs have terminated, prepares an
opaque owner-issued ticket and counter checkpoint, uses the supported scenario
lifecycle to stop/start the target, and explicitly resumes only after the old
process exits. The active Test Genie session retains cleanup responsibility.
No cleared or expired lease can be revived.

The ticket binds the exact leased database, owner-created file roots, lease
expiry and target identity. Resume accepts no caller-authoritative root path,
checks the retained tree and bindings, and installs a fresh runtime generation
over the same persisted data. A same-ticket retry for the same already-resumed
live binding returns its prior receipt; a second attachment or post-clear
replay is rejected. Prepare, resume and cleanup are serialized. The checkpoint
has an owner-managed durable locator; the target's new process cannot depend
on the old process's in-memory root path. Resume on the preparing process is
rejected. The harness verifies actual old-process exit through the lifecycle
owner; a changed nonce alone is not process-exit proof.

Ordinary same-ID install retains its existing replacement/generation semantics;
it is never a restart-resume operation. The earlier planned idempotent-install
change was dropped after review of existing pinned-context guarantees. Keep
those guarantees and use the dedicated resume operation. The validation harness
may invoke this shared owner directly under the still-live Test Genie session;
Test Genie itself does not need to restart. Owner clear must succeed before the
harness invokes Test Genie resource cleanup. A failed owner clear retains the
data and retry handle. Test Genie now retains exact cleanup ownership durably, revokes expired
consumer leases, proves native seed exit before clear, and retries failed clear
or backing retirement. This does not make a target restart ticket implicit or
restore target-process counters after an unrelated crash.

Retain pre-restart and post-resume counters separately with their observation
windows; they are not proof of an atomic global drain or crash-time writes.
Read and compare actual revisions, source bytes and outputs after resume.
Submitting a replay remains a routed mutation. This protocol does not provide
automatic crash recovery or alter ordinary primary routing.
