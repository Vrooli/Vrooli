# Write and resume a manuscript

Use `prose-studio write manuscript` to turn a private plan into an ordered writing project. It creates a **new** project with an empty piece for each planned chapter or section. It requests one local draft at a time, checks the proposal, previews the complete edit through Studio and applies it against the original working generation. A successful part becomes a saved revision. The writer still owns the final read, fact checks and any decision to share.

Start with a single chapter. The first invocation writes the outline and starts inference. Use an installation where the desk and local writing model are available. Keep your plan and output in private storage.

```sh
prose-studio write manuscript --plan "$PLAN" --key "$BOOK_KEY" --limit 1
```

Choose a stable, nonsecret key for this manuscript. Save it with the exact plan. Keep using the same installation, plan and key after an interruption. To finish the remaining parts and save a Markdown copy, give the command a **new** output path.

```sh
prose-studio write manuscript --plan "$PLAN" --key "$BOOK_KEY" --out "$NEW_FILE"
```

No output file is required. Read the project in Library using the project ID from the first JSON line. For a clean copy from Studio use the project’s ordered handback. Nothing in this workflow publishes a draft or sends a research query.

## Plan a novel

The plan is one UTF-8 JSON object. A short two-scene exercise shows the continuity fields. For a novel, supply the entire ordered chapter plan, with distinct goals and consequences for each chapter. Break long scenes at a deliberate transition if a chapter will exceed the local model’s capacity.

```json
{
  "title": "The Number Beneath the Number",
  "situation": "novel-chapter",
  "audience": "Adult readers of contemporary fiction",
  "purpose": "Let a widow decide which traces of a marriage can leave the shop.",
  "continuity": "One afternoon. Close third person, Nell, past tense. Her late husband Kit wrote their phone number under the shop counter. Its last digit is seven. Daughter May will drive the counter to the buyer.",
  "chapters": [
    {
      "title": "Cash Only",
      "brief": "Nell unscrews the till. She and May tip the counter. Reveal the number in Kit’s handwriting. Reserve Nell’s decision for the next scene.",
      "carry": "May offers sandpaper. The number remains visible.",
      "anchors": ["May"],
      "ending": "May held out the sandpaper.",
      "minWords": 100,
      "maxWords": 350
    },
    {
      "title": "Load Limit",
      "brief": "Continue with Nell’s answer. She smooths only a splinter where May could catch a finger. They lift the counter into the van together.",
      "carry": "The number leaves intact with May.",
      "ending": "The van rattled over the drain.",
      "minWords": 100,
      "maxWords": 350
    }
  ]
}
```

The global `continuity` field holds recurring constraints. For each part, `brief` sets the assignment and `carry` records the intended outcome. The next request also receives the previous accepted ending, up to 1,600 Unicode code points, and reserves the following title for later. Put long-range promises, point of view and limits on what each character knows into the chapter briefs. The program does not infer whether a character learned a secret too early.

The optional `voice` selects a configured writing voice. Optional `anchors` are case-sensitive strings that must occur in the body. The optional `ending` is a writer-supplied final sentence. It must occur exactly once, at the end, and stays in the reader copy. Otherwise the writer model must return a separate final line such as `[[END 2]]` for part two. Studio retains the raw proposal. The command removes this delimiter before applying the edit.

## Build an evidence packet

For a bounded argument choose `research-essay`. For a reproducible investigation choose `technical-article`. Each section must cite one or more numbered sources. This example uses two different SQLite documents. Read and verify the primary material before starting.

```json
{
  "title": "What a successful database backup proves",
  "situation": "research-essay",
  "audience": "Maintainers planning a live upgrade",
  "purpose": "Identify which recovery claims a SQLite copy can support.",
  "continuity": "Separate single-database consistency from the timing of dependent file writes. Never imply a production restore was performed.",
  "sources": [
    {"url": "https://www.sqlite.org/backup.html", "notes": "The online backup API copies a database into a destination database. Explain its scope and the role of incremental copying."},
    {"url": "https://www.sqlite.org/isolation.html", "notes": "Explain what a read transaction sees under WAL snapshot isolation. Distinguish separate transactions from reads on the same connection."}
  ],
  "chapters": [
    {
      "title": "What the copy contains",
      "brief": "Define the database boundary and the reader’s recovery question.",
      "carry": "Identify the missing guarantee for separate files.",
      "minWords": 150,
      "maxWords": 400,
      "sources": [1]
    },
    {
      "title": "A test that can disprove the stronger claim",
      "brief": "Contrast two read transactions and a single snapshot. Propose an isolated test involving a separately copied file. Distinguish predictions from observations.",
      "carry": "State the limitations of this test and the evidence a maintainer would still need.",
      "minWords": 200,
      "maxWords": 500,
      "sources": [1, 2]
    }
  ]
}
```

Use only HTTPS URLs you have approved for the reader. Avoid signed links and private endpoints. Source numbers are one-based positions in the plan. The CLI does not fetch these pages. It stores assigned URLs and notes in the piece’s private source field and uses the fresh-brief operation so the local writer sees them. For nonfiction, each assigned number must appear as a separate marker such as `[1]`. Unknown numeric references, raw HTTP links and inline Markdown links pause the draft. The command appends a source list with the assigned public URLs to the final section.

Source notes, private feedback and version metadata are separate from the clean export. A model can repeat details from its input. Inspect the actual body for sensitive information, fabricated claims, inaccurate quotations, code that would not run and citations that fail to support the adjacent sentence. Numeric indices in code can resemble citations. Review intentional repeats or unusual notation on the desk.

## Recover a stopped run

Read the JSON lines in order. A `request` event identifies both the feedback and the generation. An `accepted` event reports the saved revision, including on replay. A `checkpoint` means the limit was reached. Only `assembled` confirms a complete ordered snapshot. The optional output is created exclusively with private permissions and cannot replace an existing file.

| Situation | Action |
| --- | --- |
| Lost response, interrupted client or elapsed wait | Repeat the same command with the original key and plan. The default wait is 15 minutes per part. Increase it with `--timeout 30m`. A timeout leaves the server request running. |
| Missing ending, length outside the specified range, repeated passage, missing term or citation problem | Open the identified request and check the original. No part of that proposal has been applied by the command. |
| Generation failed or was interrupted on the server | Inspect the run, restore the local model if necessary, then explicitly retry the affected request. |
| Another writer edited the working copy, changed the outline or made a selection | Stop and compare in the desk. Keep working there or choose a fresh key for an independent project. The command never rebases a stale edit. |
| Plan needs correction | Keep the original project and use a new key for the revised plan. |
| Destination file exists | Use another new path. Completed chapters remain available on the desk. |

To replace one paused proposal, first read it privately. The second command deliberately discards the identified proposal and requests a fresh local version. Discarding leaves the proposal history available.

```sh
prose-studio write desk request --request "$REQUEST_ID"
prose-studio write manuscript --plan "$PLAN" --key "$BOOK_KEY" --retry "$REQUEST_ID" --limit 1
```

When a proposal has the right material but needs your edit, save a complete corrected body as UTF-8. Omit the heading, generated delimiter and source list. Preserve a configured closing sentence. Apply your correction to the pending request with its ID.

```sh
prose-studio write manuscript --plan "$PLAN" --key "$BOOK_KEY" --repair "$REQUEST_ID" --body "$CORRECTION" --limit 1
```

This applies your file through the same length, repetition, anchor, citation and stale-generation checks. The original model proposal stays in the request. Afterward resume without the repair flags. Changing the repair file after acceptance cannot replace that revision. A request that failed before producing a proposal needs a retry before it can receive an edit.

Counts use whitespace-separated words. The repetition check compares runs of 24 words across the manuscript after lowercasing and splitting at punctuation. It also flags a line of four or more words repeated three times within a part. A missing terminal delimiter can indicate either truncation or an instruction the model ignored. These are mechanical checks. They cannot certify completeness, originality, consistency or factual accuracy.

The expanded outline must fit the Studio 1 MiB request limit. The command checks the 32 KiB feedback budget with space for the previous ending. The local model may have a smaller context or output limit. Use concise continuity and targeted evidence.

## Verify the workflow in isolation

From the scenario directory, build a disposable CLI and use the HTTP fixture. This test confines the writing queue and SQLite store to a temporary directory. It injects deterministic generator replies, including one incomplete response, and drops a response after the service has committed an edit.

```sh
work=$(mktemp -d)
(cd cli && go build -o "$work/prose-studio" . && go test ./...)
(cd api && PROSE_MANUSCRIPT_CLI="$work/prose-studio" go test -count=1 -v ./handlers/studio -run '^TestManuscriptCLI')
```

The test checks local-only requests, carried text, exact replay, private notes, source-list assembly and a conflict caused by a separate edit. A second HTTP test checkpoints part seven, resumes and compares every word in 20 synthetic chapters totaling 60,000 words. The CLI unit tests also exercise a 100-part synthetic workload. Evaluate prose quality separately with a real local writer and a reviewed plan.
