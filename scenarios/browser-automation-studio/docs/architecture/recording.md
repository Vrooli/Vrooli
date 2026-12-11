# Recording Architecture: Actions vs History

_Last reviewed: 2026-01-31_

## Overview

The browser-automation-studio has two distinct but integrated recording mechanisms:

1. **Action Recording** - Captures user interactions (clicks, typing, scrolling, etc.)
2. **History Recording** - Captures navigation events (page loads, URL changes, page creation/closure)

Both flow through a **unified Timeline** that interleaves actions and page events chronologically.

## Runtime Ownership

Action observations and page lifecycle events share the durable timeline, while
remaining distinct inputs. A navigation can produce both an action and a page
event; the later sections describe that relationship and its history rules.

The [system architecture index](../SYSTEM_ARCHITECTURE.md) owns the UI/CLI/API/
driver request path. This spoke owns recording behavior: `live-capture` accepts
driver observations and page identity, the recording service appends timeline
entries and broadcasts them, and the session-profile repository owns saved tab
and browser-profile state. The [BAS owner map](owner-map.md) records current
composition and caller boundaries; [Data](../concepts/DATA.md) owns storage
architecture.

### Service Layer

The recording service owns action identity, durable append, and timeline query
behavior; live-capture owns session orchestration and workflow generation.

## Data Structures

### Action Recording - RecordedAction

The driver wire type is [CODE: api/automation/driver/types.go]. It carries the
observed action payload; live-capture adds resolved page identity and the
recording service assigns durable ordering when appending.

### History Recording - PageEvent + SessionProfile

Page lifecycle events are owned by [CODE: api/domain/page.go]. Saved browser
state and tab history are owned separately by
[CODE: api/services/session-profile/persistence/].

### Unified Timeline Entry

The durable repository representation is
[CODE: api/services/recording/persistence/types.go]. The API response projection
is [CODE: api/domain/timeline.go]; current action payloads use the generated
timeline proto, while lifecycle events remain separate page-event payloads.

## Recording Flow in Detail

Manual action ingress enters through the recording handler; AI navigation and
page lifecycle observations also use live-capture. Each path resolves page
identity and appends through the recording service before acknowledging or
notifying clients. Workflow generation reads the durable timeline on demand.
The exact routes and ordering are owned by
[CODE: api/handlers/record_mode_actions.go],
[CODE: api/services/live-capture/service.go], and
[CODE: api/services/recording/service.go].

## Key Distinction: Action vs History Recording

| Aspect | Action Recording | History Recording |
|--------|------------------|-------------------|
| **What** | User interactions | Page lifecycle |
| **Examples** | click, type, scroll, hover | page_created, page_navigated, page_closed |
| **Source** | Playwright event capture | Page lifecycle hooks |
| **Storage** | Durable timeline journal | Durable timeline journal; saved browser state remains in SessionProfile |
| **Purpose** | Replay interactions | Restore tabs/cookies, track navigation |
| **Identity** | Retries reuse the action ID; distinct action IDs remain distinct | Created/closed events use stable page identity; navigation/activation use observation time |

## Navigation Events: The Overlap

An observed navigation action may accompany a page event:

```
User clicks link or API handler called
              │
              ▼
┌─────────────────────────────────────────────────────────────┐
│                    Navigation Event                          │
├─────────────────────────────────────────────────────────────┤
│                                                              │
│  ┌─────────────────────┐    ┌─────────────────────────────┐ │
│  │ RecordedAction      │    │ PageEvent                   │ │
│  │ ActionType:         │    │ Type: page_navigated        │ │
│  │   navigate |        │    │ PageID: uuid                │ │
│  │   reload |          │    │ URL: new location           │ │
│  │   goBack |          │    │ Title: page title           │ │
│  │   goForward         │    │ Timestamp: now              │ │
│  └─────────────────────┘    └─────────────────────────────┘ │
│            │                           │                     │
│            ▼                           ▼                     │
│      Timeline Entries            WebSocket Broadcasts        │
│      (action + page event)        (action + page event)        │
└─────────────────────────────────────────────────────────────┘
```

## Page Lifecycle (Multi-Tab Support)

**File**: [CODE: api/automation/session/pages.go]

```
┌────────────┐     user opens tab      ┌──────────────┐
│ Page Created─────────────────────────▶Page Navigated│
└────────────┘     (page_created)      └──────┬───────┘
                                              │
                                     user navigates
                                     (page_navigated)
                                              │
                   ┌──────────────────────────┼──────────────────────┐
                   ▼                          ▼                      ▼
            (repeat for each nav)      (user closes tab)    (page_closed)
                                              │
                                    ┌─────────▼──────────┐
                                    │ Page Status=closed │
                                    └────────────────────┘
```

## Action Persistence

### Journal Identity

Retries use the observed action ID. The repository assigns one durable sequence
inside the insert and rejects conflicting reuse of an ID. Separate observations
to the same URL remain separate; timestamp proximity is not a deduplication key.

## Session Profile Persistence

Saved browser state, navigation history, and restorable tabs are owned by
[CODE: api/services/session-profile/persistence/types.go] and its persistence
service. They are a separate concern from timeline event persistence.

## Supported Action Types

This is the recording/execution action vocabulary owned by the API. The
user-facing palette and per-node guides are listed separately in the generated
[Node Index](../NODE_INDEX.md).
`custom` is the parser fallback for unrecognized recorded labels; it is not a
palette node, and validators still reject other unknown action values.

<!-- BEGIN GENERATED ACTION TYPES source=api/automation/actions/types.go source_sha256=eb5662cbb5c7965d27134c0e5e63e175dc69a9fc882f122278ecce58fc6739d6 block_sha256=884099af5b224554e2f83a1dbed410dfd92c9eb9875799e3c2f721ab8d07cc56 -->
| Category | Supported action types |
| --- | --- |
| Navigation | `navigate` |
| Mouse interactions | `click`, `dragDrop`, `gesture`, `hover`, `rotate`, `scroll` |
| Keyboard/input | `keyboard`, `shortcut`, `type` |
| Focus management | `blur`, `focus` |
| Form interactions | `select`, `uploadFile` |
| Waiting and assertions | `assert`, `screenshot`, `wait` |
| Data extraction and manipulation | `evaluate`, `extract`, `setVariable`, `useVariable` |
| Context switching | `frameSwitch`, `tabSwitch` |
| Control flow | `conditional`, `loop`, `subflow` |
| Cookie and storage management | `clearCookie`, `clearStorage`, `getCookie`, `getStorage`, `setCookie`, `setStorage` |
| Network | `networkMock` |
| Custom/extensibility | `custom` |
<!-- END GENERATED ACTION TYPES -->

## Key Files Summary

Current service, handler, and session owners are indexed in the
[BAS owner map](owner-map.md). The [execution architecture](execution.md)
owns workflow sequencing and durable execution evidence.

## Workflow Generation from Recording

**Handler**: `GenerateWorkflowFromRecording` in [CODE: api/handlers/record_mode.go]

```
1. User calls POST /api/v1/recordings/live/{sessionId}/generate-workflow
2. Fetch recorded actions from timeline
3. Validate replay context and join complete drag phases. Unknown action types
   and incomplete drags fail explicitly. Multi-page targets require logical page
   bindings and deterministic opener ordering; frame observations require a
   bounded captured selector path. Missing or ambiguous identities fail closed.
4. Coalesce full snapshots only within the same page/frame/URL/selector:
   - Input snapshots → final complete value (including empty), preserving submit boundaries
   - Absolute scroll snapshots with matching axes → final coordinates
   - Focus immediately before input on the same target → input supplies focus
   Raw recording payloads remain unchanged.
5. Use compiler parameter builders to create typed WorkflowDefinitionV2 nodes and
   insert typed smart waits. Modifiers, click counts, focus/blur and drag/drop
   retain their action semantics through compilation.
6. Create workflow via catalog service
7. Return workflow ID to user
```

The generated candidate may switch among pages when each target has a logical
binding and popup opener timing is unambiguous. Captured frames become frame
transitions when their selector path is present. These generation checks do not
qualify full saved-workflow replay across tabs or frames in a fresh context;
see the [scenario architecture map](../concepts/ARCHITECTURE.md#recorded-action-conversion-target-bas-work-011).

## Telemetry Pipeline

```
driver receipt / RecordedAction
         │
         ▼
BuildRecordingTimelineEntry()
         │
         ▼
bastimeline.TimelineEntry (proto)
    ┌────┴────────┐
    ▼             ▼
SQLite journal   WebSocket broadcast
    │             │
    └──────┬──────┘
           ▼
UI generated proto decode; TimelineItem projection at the view boundary
```

## Architectural Patterns

1. **Shared journal**: Actions and page events use one ordered durable timeline,
   with separate entry payloads.
2. **Retry identity**: Replaying an action ID is idempotent; distinct action IDs
   remain distinct even when they target the same URL close together.
3. **Commit before delivery**: Repository failure prevents success and timeline
   broadcast; delivery metrics do not alter the durable commit.
4. **Workflow projection**: Live-capture converts the journal into workflow
   nodes on demand; the UI timeline continues to display the recorded history.
5. **Separate profile state**: SessionProfile owns browser state and restorable
   tabs; it is not the action journal.

## Unified Recording

Manual recording and AI navigation use the same recording service boundary.

### Database Schema

The owner schema is [CODE: api/internal/recording/schema.sql]. It defines session
metadata and the ordered `timeline_entries` journal. New action writes and page
events share that journal; action payloads use the canonical timeline proto.
Follow the owner file for exact columns and indexes.

### Domain Entities

#### Recording Action
See [CODE: api/domain/action.go]. `RecordingAction` remains the domain
representation used when reading legacy action payloads; current journal
writes use generated timeline-proto entries. Its exact fields and provenance
values belong to the Go type.

#### Action Source
The owner defines `auto`, `manual`, and `ai_suggested` provenance values in
[CODE: api/domain/action.go].

#### Recording Session
See [CODE: api/domain/session.go]. The domain type owns the active-to-closed
transition; `ActionCount` is computed on read and is not a stored session
column.

#### Session Status
The only persisted statuses are `active` and `closed`; the domain permits
active-to-closed and idempotent closed-to-closed transitions.

### Persistence Layer

[CODE: api/services/recording/persistence/repository.go] owns session lifecycle,
atomic sequence assignment, entry reads, filtered timeline queries, counts and
cleanup. [CODE: api/services/recording/persistence/types.go] defines the query
contract: session or validated session-set scope, optional page/time/type
filters, offset pagination, and a default limit of 100 capped at 1,000. The
SQLite adapter hides the engine from the service. Production and leased test
pools install the embedded `api/internal/recording/schema.sql`.

### Commit and Query Authority

The service appends through the repository before returning success or notifying
subscribers. Storage failure propagates through HTTP ingestion and suppresses its
broadcast. Query totals and offsets always come from durable history; there is no
process-local history or sequence cache. A missing repository is an error.

### Relationship to Existing Components

A recording session may reference one saved profile. The session owns ordered
journal entries of either action or page-event type; generated workflow nodes
are a derived consumer of the action history. Session profile persistence stays
separate and is linked above.

## Commit Acknowledgment and Observability

### BroadcastResult Metrics

The service records actions and page events through one durable repository.
HTTP ingestion rejects unknown sessions and returns a storage error before any
timeline broadcast. Delivery counts describe WebSocket delivery; they do not
change the durable commit. Failed browser-operation recording is reported
explicitly after the browser effect, which cannot be rolled back.

Tests in services/recording/service_test.go use production SQLite schema, injected
write failure, more than 1,000 events, reopen, concurrent connections and retries.
handlers/record_mode_integration_test.go exercises the actual HTTP ingestion
boundary. Full driver retry/reconnect and callback gap reporting remain separate
qualification work.

## Manual Recording WebSocket Flow

The client subscribes to a recording session while the API starts driver
callbacks. The driver sends action and page observations to the API and streams
frames; the hub delivers timeline events and frames according to the client's
subscription choice. Client input travels through the API to the driver. The
message table and frame-source section below define the protocol details.

### WebSocket Message Types

**Client -> Server:**

| Message Type | Purpose |
|--------------|---------|
| `subscribe_recording` | Join a recording session; `frames: false` selects events only (timeline), omission or `true` also receives binary frames (viewer) |
| `unsubscribe_recording` | Leave a recording session |
| `recording_input` | Forward mouse/keyboard input to driver |
| `subscribe_driver_status` | Subscribe to driver health status |

**Server -> Client:**

| Message Type | Purpose |
|--------------|---------|
| `recording_action` | Action captured (click, type, etc.) |
| `binary frame` | Four-byte big-endian header length, version 1 JSON source header, JPEG bytes |
| `page_event` | Page lifecycle (created, navigated, closed) |
| `page_switch` | Active page changed |
| `perf_stats` | Performance data (debug mode) |

## Recording and Workflow Boundaries

The recording ingress accepts the legacy driver action DTO or canonical timeline
proto, validates page attribution, commits, and then broadcasts a typed entry.
The live-capture service owns action-to-workflow generation; the catalog owns
workflow creation. WebSocket frame and subscriber contracts are described in
the following sections and implemented by [CODE: api/websocket/hub.go].

## Related Documentation

- [DOC: docs/architecture/driver-interface.md] - Driver interface and navigator architecture
- [DOC: docs/architecture/execution.md] - Workflow execution architecture
- [DOC: docs/architecture/ai-navigation.md] - AI navigation architecture
- [DOC: docs/concepts/ARCHITECTURE.md] - Authoritative architecture map
- [DOC: docs/SYSTEM_ARCHITECTURE.md] - Architecture navigation index
- [DOC: docs/plans/README.md#historical-source-files] - Original implementation plan
- [DOC: docs/plans/README.md#historical-source-files] - Multi-tab support
- [DOC: docs/SEAMS.md] - Current recording journal and delivery seam


### Frame source boundary (2026-09-23)

Both driver streaming strategies send `[uint32 BE header length][JSON][JPEG]`.
The mandatory version 1 header carries `source` (`session_id`, `execution_id`,
`lease_id`, driver `page_id`) and `captured_at`. The optional `timing` object
carries performance telemetry independently. The API accepts a header of at
most 16 KiB, validates the current session lease and active driver page, and
publishes a new header with `version`, `session_id`, canonical `page_id`, and
`captured_at`. Driver credentials never reach viewers. The viewer validates
identity before image decoding. Anonymous and timestamp-only frames are rejected.

HTTP previews translate the requested canonical page to its driver identity.
The driver snapshots source before capture and keys its cache by that source;
the API revalidates the returned source before returning image data or an ETag
hit. The HTTP response includes canonical `page_id` without the producer source.
An omitted page ID follows the active page for miniature previews. The unused
JSON frame-push endpoint and `recording_frame` broadcast facade have been removed.
Same-page navigation epochs and cross-transport ordering remain separate work.


Recording subscriber intent is explicit: the timeline requests `frames: false`
on its event socket. The canvas retains its separate frame subscription and
fallback lifetime. Hub gates binary delivery and frame-subscriber presence on
that choice under the subscription lock. Page/timeline/performance events are
preserved. Resubscription replaces the choice; unsubscribe clears it.
