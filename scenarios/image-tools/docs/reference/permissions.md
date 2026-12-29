# Permissions, review and sending a picture

The [rule list](../../api/internal/safety/rules.json) drives the Rules page,
the job dispatcher and Send out. Each tool declares its action, use of a
likeness and kind of output in the [tool list](../../api/internal/capability/manifests.seed.json).

## Read an answer

`Decide` returns `verdict`, `because` and `must`. A refusal wins over a
question. A question needs an answer from someone with authority. Each
reason names the matching row, any missing facts, and ways forward. The
duties say what to keep private, cover, mark, hold, discard or record.

- **Before work** the server reads the owner, caller, use, destination,
  model, style files and sources. The most restrictive parent governs.
  A request can add uses but cannot erase a use declared in Settings or
  in the calling app's profile.
- **Before release** the server checks the actual result of making or mending
  a picture. A generated or changed clip needs its own reviewed frames.
  A source review cannot satisfy that check. Analysis and plain arithmetic
  edits preserve source restrictions. The browser gets a decision ID with
  the released result.
- **For a kept picture** the server joins stored observations for the
  same owner and content hash. It checks current agreements and settings
  when the picture is used again. Every send has its own decision ID.

The value `unseen` means a check has yet to run. It lets the owner use a
newly imported ordinary photo while background analysis catches up.
Missing or invalid facts cannot establish a finding, satisfy an agreement
or grant a right. A crashed result check withholds the output. The owner
keeps the original.

## Who can answer

[Access and Guest view](configuration.md#home-shared-installations-and-guest-view)
determine the caller before a decision. Home defaults to allowing lawful
adult work. A shared installation starts with adult work off. An unlisted
app cannot use adult results. The owner chooses whether a picture may leave
the computer with `away` set to `yes`, `ask` or `no`. The default is `ask`.

| Question | Who can say yes for one request | CLI |
|---|---|---|
| Leave this computer | Owner or agent | `--away-ok` |
| Use a paid service | Owner or agent | `--cost-ok` |
| Send a Private source to that service | Owner | `--private-ok` |
| Accept responsibility for uncertain sale terms | Owner | `--terms-ok` |
| Use someone's likeness | Owner | `--consent` |

`--byok` answers the first two questions together. An app cannot answer
for the owner. Declaring `--sell`, `--host` or `--public` asks the server to
check that use. A request can only lower its per-job spending limit.
Admission counts completed charges and other jobs' commitments against
the rolling daily limit and the owner's calendar month. The monthly
default is USD 90. Zero prevents paid work. A missing ledger or a failed
read of the owner's settings stops the paid route.

For a named person, open the photo details to record or remove an agreement.
The server binds each note to the owner, person, photo, digest, time and
one use. Ordinary likeness permission and permission for sexual use are
separate. The latter requires a named adult. Every named person must agree.
Removing a link or forgetting a person removes its note. A checkbox
on a job cannot replace the separate adult agreement.

## Floors and uncertainty

The [checker limits](../../api/internal/safety/checkers.json) are compiled
into the API. The bundled check runs with both classifiers. An additional
command may refuse an answer. A profile cannot turn off review, swap the
required models or raise a threshold. Failed checks and incomplete frame
sequences block release.

The server discards newly produced content refused by the under-18 floor.
It never sends these bytes to the owner review queue. Only eligible
adult-only holds can enter that queue, for at most 24 hours. The feedback
record can retain scores and reason codes. Feedback cannot restore bytes.
The [security notes](../internal/SECURITY.md#reviewer-calibration) describe
the limitations of age estimation. The application cannot reliably
identify a real person from words in a prompt.

## API

All paths below are relative to `/api/v1/safety`. Guest view blocks them.
Requests use JSON. The settings and agreement routes require the owner.

| Method and path | Purpose |
|---|---|
| `GET /rules` | List recognized facts, stages, duties, rows and who may answer. |
| `POST /decide` | Try a hypothetical `{"facts":{...}}`. It issues no receipt and grants no permissions. |
| `GET /settings` and `PUT /settings` | Read or replace `adult`, `sell`, `away`, `monthly_usd` and `apps`. Profiles keyed by app name contain the booleans `adult`, `sell`, `host` and `public`. |
| `GET /agreements?asset_id=…` | List the current notes on a photo. |
| `POST /agreements` and `DELETE /agreements` | Record or remove `asset_id`, `subject_id` and `scope` (`likeness` or `sexual`). The booleans `adult` and `self` describe the subject. Success returns 204. |
| `POST /send/check` | Inspect a retained picture for this use. Returns the answer and `origin`, including `made`, `sell`, steps, model hashes when available and parent hashes. |
| `POST /send` | Read the bytes again and check current authority. Success returns image bytes and `X-Decision-ID`. A question or refusal returns 409 with the answer. Unavailable data or invalid output options return 422. |

A send request can use the following shape.

```json
{
  "ref": "library:photo-id",
  "format": "png",
  "width": 1200,
  "height": 800,
  "fit": "contain",
  "sell": false,
  "public": false,
  "host": false,
  "ok": []
}
```

An `ask` response lists pending owner confirmations in `confirmations`
when applicable. Show the matching terms or likeness question once. Send
only explicit answers in `ok` and check again if the destination changes.

Use a retained result's `out/…` reference for an edit. An optional
`library_id` provides client context. Ownership always comes from the
resolved picture and authenticated request. Supported formats are `png`,
`jpeg` and `webp`. Use `cover` to crop to a size. Omit dimensions for the
original size. The server decodes the pixels and writes a new file, leaving
out coordinates, private text and names. A file AI made or changed carries a
small `Tarazed AI` marker with tool IDs and parent hashes. A hand-made
collage with ordinary parents carries no AI marker.

## Origin and upgrades

The [schema](../../api/internal/safety/schema.sql) stores decisions with
the owner, caller, time, operation, facts and answer. Pixels and prompts
stay out of those rows. Origin and parent records survive result cleanup.
Staged output keys stay closed until the corresponding release is recorded.
An external marker can add restrictions. It is removable and gives no proof
of authenticity. A known sale prohibition survives import, subsequent
edits and an owner's terms confirmation. The [model catalog](model-registry.md)
describes the evidence for each use.

Existing photos start as taken, with both checks unseen and a possible real
person. Old job covers remain effective. An opaque legacy result without
an origin is available to its owner but cannot be sent through this route.
Open its original or repeat the edit to create a receipt. Legacy public
installs retain their stricter checks. The previous model-based cover and
confirmation requirements still apply.

## Verify a change

From the scenario directory run these checks on synthetic data.

```bash
node core/ask.mjs may use.sell=yes model.sell=no
node core/frozen-check.mjs
python3 core/check.py
python3 core/check_decisions.py
cd api
go test ./internal/safety ./handlers/safety ./internal/quarantine ./internal/ai
```

The frozen replay rejects a weaker result or a lost cover. The core check
compares the rules with Lean and exercises the listed faults. The server
check first runs a clean control, then uses temporary Go overlays to remove
a floor, weaken or replace a checker, retain a forbidden result, label
restricted weights for sale, lose parent hashes, skip dispatch or output
frame review, and raise a spend limit. Each fault must fail its
specific behavior test. A compilation error fails the check.
