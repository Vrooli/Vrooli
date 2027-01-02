# Integrations — Music Library

## Purpose Of This Document

This guide describes Music Library's declared resource and scenario dependencies,
what the current API actually consumes, and the known degraded behavior when an
optional dependency is unavailable.

Use this document to answer:

- What must be running for the listener to do anything useful?
- What still works when the capability layer is down?
- What contract does this scenario rely on from `music-tools`?

> **Status:** scenario and resource dependencies are declared in
> `.vrooli/service.json` with `try_start` policies. Music Library remains
> available in degraded mode when either capability is unavailable.

## Dependency Inventory

| Dependency | Kind | Required | Used for |
|---|---|---|---|
| `music-tools` | Vrooli scenario | No | Optional analysis, composition and private source-audio operations; `try_start` |
| `qdrant` | Vrooli resource | No | Declared optional resource (`try_start`); no Qdrant client/use path is currently present in this API |
| SQLite | Local database | Yes | The API opens SQLite directly at startup |
| Filesystem BlobStore | Local storage | Yes for note attachments | Resolved under the scenario's `data/attachments` storage class |

## Vrooli Resources

### `qdrant` — declared, not currently consumed

The service manifest declares Qdrant as optional and asks the lifecycle manager
to try starting it. The current Music Library API source does not construct a
Qdrant client or use the resource. Enabling or starting Qdrant therefore does not
currently provide Music Library similarity search; remove this dependency or
implement its consumer in a separately reviewed change when that capability is
ready.

## Scenario Dependencies

### `music-tools` — the entire capability layer

This scenario runs **no models**. Everything comes across this boundary:

| Needed | Provided by |
|---|---|
| Semantic and musical embeddings | analysis |
| Structure boundaries and section labels | analysis |
| Tempo, key, loudness | analysis and deterministic ops |
| Tags — genre, mood, instrument | analysis |
| Lyrics | analysis |
| Isolated stems, on demand | transformation |
| Generated candidates | composition |
| Transcoding and format conversion | deterministic ops |

The contract relied upon: **any track, owned or generated, yields the same
structured description through one interface**, and every generated artifact
carries the model, licence lane, and applied profile rung that produced it. The
second half is what makes provenance disclosure possible.

Degraded behaviour when `music-tools` is stopped: **playback and library browsing
continue in full**, because attributes are cached locally against track identity.
What stops is new decomposition, new generation, and on-demand stem isolation. A
listener with an already-analysed library barely notices; a first run cannot start.

`audio-tools` is not a dependency. It owns speech.

## Third-Party Services

Music Library does not call a third-party music catalogue, metadata, recommendation
or telemetry API. Its declared scenario peer is `music-tools`; the API resolves
that peer locally for decomposition and private source-audio operations. The
database is SQLite, and note attachments use the scenario's filesystem-backed
BlobStore.

This describes the current service boundary. It does not establish that every
capability is implemented or that no future workflow can send data elsewhere;
check each owning scenario's current contract before relying on those claims.

## Failure Modes

| Condition | Behaviour |
|---|---|
| `music-tools` unavailable | Playback and browsing continue from cache; decomposition and generation queue |
| `qdrant` unavailable | No current Music Library code path consumes Qdrant; the declared resource is optional |
| Source root unreachable | Tracks marked missing, not deleted; re-link by content when it returns |
| Source file moved | Re-linked by content identity; ratings and history preserved |
| Embedding model changed upstream | Attributes marked stale; affected profiles require an explicit refit rather than silently misreading their coordinate space |
| Preference model not yet fitted | Ranking states plainly that it is unfitted and routes to comparison, rather than presenting arbitrary output as recommendation |
| Generation backlog exceeds budget | Oldest unconfirmed candidates evicted first |
| Offer surface unavailable | Ranking is unaffected — offers are strictly downstream decoration |

### Decomposition handoff

After a successful Music Tools analysis, a caller can save the complete result
document using `POST /api/v1/decompositions/{track_sha256}` with
`analysis_job_id`, `source_sha256`, and `tool_result`. The API requires the
track digest to equal the result's source digest and verifies that the result
identifies its Music Tools job and `music-mir` producer. Results are keyed by
track and job so re-analysis does not erase earlier provenance. A review client
can fetch the newest result (or select a job) and append a human verdict plus
timestamped section corrections at
`POST /api/v1/decompositions/{track_sha256}/reviews`.
Review clients discover available analyses with the paginated
`GET /api/v1/decompositions?limit=20&cursor=...` endpoint and fetch one result
at a time, so they need no hard-coded reference-track identities.

Music Tools' durable outbox forwards successful analysis jobs with source title,
artist, uploader, filename, media type, size, and acquisition timestamp. It does
not forward the external source URL or audio bytes. The private playback route
`GET /api/v1/decompositions/{track_sha256}/audio` proxies to Music Tools using
local-only service discovery and preserves HTTP byte ranges; the source stays
in Music Tools storage. Stem retrieval remains through
`/api/v1/analysis/{id}/stems/{name}`. The phone-friendly `Listen & review`
page at `/review` lists analyses, selects a specific job, streams private source
audio, seeks from timestamped cues, and saves verdicts and corrections. Acoustic
cut candidates and transcript hypotheses are explicitly labeled as uncertain;
semantic section labels and hook descriptions remain unimplemented.

That last row is the blindness boundary showing up as a failure mode: because
`offers` sits downstream of a final ranking, it cannot take recommendation down
with it.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — the preference model and its inputs
- [`configuration.md`](../reference/configuration.md) — operator configuration
- [`DOMAINS.md`](DOMAINS.md) — domain ownership and the blindness boundary
- [`DATA.md`](DATA.md) — what is cached locally and what is regenerable
- [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md) — current wiring gaps
