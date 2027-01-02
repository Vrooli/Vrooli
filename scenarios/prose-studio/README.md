# Prose Studio

Open **Library** to find a piece or start one. Give feedback on a whole draft or select a passage. Compare the proposal, choose changes and save a version you can return to. **Training** manages private writing sets. [**Settings**](docs/guides/settings.md) contains writing preferences, integrations, library recovery and account controls.

See the [V5 workflow and recovery guide](docs/guides/studio-v5.md) for revision commands, storage boundaries and release checks.

## Write from a brief

Choose **New** in the Library or start with a sentence from the CLI.

```bash
prose-studio write "Explain how to resume a manuscript using the original plan and key" --local-only
prose-studio write status "$RUN_ID" --wait --json
prose-studio write preview "Propose a mobile audit to check whether pickup hours stay visible when expanded" --situation proposal --json
prose-studio write situations list --json
```

The desk and CLI use the same SQLite history and queue. A generation returns
a run ID immediately. Use the returned ID as `RUN_ID` to resume tracking. Manual saves create
new entries. A preview can call the router when no situation is supplied.
Pass an explicit situation ID to preview without model inference. Only the operator can
authorize delivery outside this workflow.

For revisions, supply `--draft` with the current text and `--context` with
approved facts. The default two drafts offer different angles. Set
`--count 1` for a single draft. Use `--mode agent` to plan, draft and review
through the gateway. This is a bounded editorial workflow. Its only optional
research tool is Web Search. Use `--research-query` with a separate public question
or select up to four pages with `--source-url`. With only `--research`, Web Search
receives your message. Keep private details in the draft and context.
Local-only mode rejects web research and pins all inference to the host.
Both modes save the request, resolved instructions, results and model receipts
locally. Use the legacy private ephemeral API when persistence is inappropriate.

[Writing desk operations](docs/guides/writing-desk.md) covers reusable
situations, sources, inspection, documents, training and verification.
[Local writing models](docs/guides/local-writing-models.md) covers the local
human-voice lane, model rights and capacity fallbacks.
The existing dashboard remains at `/overview`.

## Finish a long piece

Start with the [editorial guide](skills/prose-studio/references/editorial.md). Choose a real reader and decision, gather evidence and write down the claims that would change the answer. Compare two approaches. Keep the losing draft and the reason for rejecting it.

Use **Brief → Find public sources** to preview a public question or up to four URLs. Attach useful passages and save. Reopen the brief to inspect the page, excerpt, retrieval time and available receipts. Read the original before relying on a partial excerpt. Opt in to using the current brief and private sources when requesting a new local take.

Use `novel-chapter`, `technical-article` or `research-essay` for a sustained draft. For a complete book or report, [plan and resume the manuscript](docs/operations/MANUSCRIPT.md): new novel chapters planned at 900 words or more are staged in bounded local beats, and a failed chapter waits for review, retry or repair before it can advance. For a whole-piece technical documentation rewrite, opt in to the constrained route in [the V5 guide](docs/guides/studio-v5.md); it makes a reviewable proposal or leaves the original intact, and its checks do not replace verifying visible sources. Check each scene against prior decisions and the ending against the opening. Run technical examples separately.

Export a piece or ordered project as plain text, Markdown, PDF, DOCX or EPUB. Source notes and feedback stay in Studio. Include citations the reader needs in the text itself. Review the rendered file and verify the last passage survived.

## Compare writing examples

Open **History → Example library** in the classic writing tools at `/classic` to browse writing situations, inspect model receipts and rate each version from 1 to 5. A new rating replaces the previous score and note for that version. The mean includes only rated drafts. A missing receipt means authorship is unknown.

```bash
prose-studio write showcase --json
prose-studio write "Explain how to recover a draft if the linked Content Desk item changed before the return." --situation email --showcase --count 2 --wait --json
```

For a batch, run these commands from the scenario directory. The first checks every situation and prints the plan. The second queues two versions per brief and prints one receipt per submission. Keep those IDs and check each with `prose-studio write status ID --wait --json`. If interrupted, reconcile accepted IDs against the catalog before submitting the remaining rows. Each submission creates new examples.

```bash
scripts/showcase-batch.py evals/showcase/reader-decisions.json
scripts/showcase-batch.py evals/showcase/reader-decisions.json --submit
```

New local-only requests and previews use the six most recent rated versions in the same situation as editorial context. Each note contributes up to 350 characters. Avoid sensitive information in feedback. The model sees scores and notes, without the examples or their briefs. Revisions preserve the original guidance. Hosted requests omit this automatic feedback.

Use cleared material for a genuine need. Keep regression fixtures in tests. Examples stay in the same local database, separate from ordinary writing history. Revisions inherit the collection. Existing runs stay in history. The catalog returns feedback and step receipts without the brief or prose. The reader loads text for the selected version on demand.

## Schedule draft reviews

Open **Settings → Writing space** to set one to three daily Personal Planner
sessions and turn Notification Hub reminders on or off. By default the studio
requests one session, estimates eight minutes per open draft and caps each
session at 30 minutes. Sessions last at least ten minutes. The reminder opens
`/review`, the Needs review filter in Library. The studio counts current copies the
ledger cannot close and shares no draft text with either service.

The studio checks every five minutes and after a settings change. If no
Planner reminder covers the queue, Notification Hub can remind you once
between 8 am and 6 pm in the host's time zone. Settings apply to the
installation owner and persist in the scenario configuration directory.

## Review what Vrooli wrote

Every copy Vrooli owns is a managed deliverable with one ledger, and the studio
reviews it in one place. Choose **Needs review** in Library, then **Deliverable reviews and flags**, or read the same
records from an agent:

```bash
python3 scripts/copy_deliverables.py sync          # register the waiting Content Desk copy
python3 scripts/review_ledger.py list --json        # each version's number, who decided it, what is open
python3 scripts/review_ledger.py show <id> --json   # the exact text, its parts and its judgements
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli run   # score every waiting draft with the checks
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli worklist --json
```

The Review surface lists each draft with its number and what is still open,
shows the exact reader-facing text and the thread of every reading of it (checks,
AI critics and your verdicts, each marked by who gave it), and takes a rating, a
decision, a note or a quoted passage in one message. It also lets you:

- **Name a process owner.** Say "prose in general is weak" by routing the finding
  to a skill, tool or scenario instead of the draft: pick an owner from
  `scripts/review_ledger.py owners`, and the fix travels to that owner's home.
- **Quote a passage.** Select words in the copy to attach them to the review as a
  part finding, so a note is about the exact line, not the whole draft.
- **Flag related drafts.** A finding on one draft often concerns others that
  share a style or situation; flagging opens work on them for one aspect until
  each is independently assessed. It carries no score.

A rating you give is recorded once in `tools/deliverable-records`
and read back by `tools/assessment`, which routes each open finding to the owner
that can change it — so the same surface that lets you rate a draft also lets an
agent improve it without you in the loop. The `prose-studio-improve` skill runs
that loop.

A finding on one draft can flag a related draft that shares a template, so it is
reviewed too: `scripts/review_ledger.py flag --from <id> --aspect <aspect> --to
<id>`. A flag opens work on the target and carries no score; it stays open until
the target is independently assessed for that aspect or dismissed.

## Profile and document workflows

A
consumer supplies a versioned style and profile; every generation routes through
ai-gateway, returns a measured candidate set, records full provenance, and can
be converged into a section-composed document.

The core rules are intentional:

- reader-facing short-form prose defaults to the `write.human` lane, where
  Slashy's Prose model is the first candidate; long-form, non-English, and
  candidate-set work keep their existing routes;
- quality constraints are deterministic eligibility gates, not taste rankings;
- agent mode chooses by rarity above the floor, while human mode shows a spread;
- verbalized ordering hints are stored as uncalibrated round-local ordinals and
  are never read by selection;
- long-form variation happens at outline and section level, never whole-document;
- consumer-owned declaration files are authoritative projections with content
  hashes and explicit invalid/collision/unregistered states.

## Surfaces

- Go Connect-RPC API and JSON-compatible REST projections (`api/`)
- CLI verb parity with JSON output (`cli/`)
- React/Vite operator surfaces: Variation Board, Style Library, Document
  Workspace, Declaration Registry, and the phone-first Job Readiness workbench
  (`ui/`)
- shared deterministic metrics package (`packages/textmetrics`)

Start with [`docs/START-HERE.md`](docs/START-HERE.md), then read [`PRD.md`](PRD.md)
and [`DESIGN.md`](DESIGN.md). SQLite is the default persistence layer; all model
inference is delegated to ai-gateway and no model credential is stored here.
Prose is reached through ai-gateway's `write.human` role; its key lives in the
credential authority as `vrooli/prose:api-key` and is never read by this
scenario.

```bash
make setup
make start
make test
```

## What You Get

Every generation is a measured, comparable candidate set with resolved
profile instructions, model/token provenance, disclosure, and an append-only
session history. Styles and profiles can also arrive as consumer-owned
declaration files, so adding a new voice does not require integration code.

Job Readiness keeps openings and categories, a reusable evidence bank,
fact-linked resume variants with deterministic hostile review, and cover-letter
practice drafts in scenario-local SQLite. A public Remote OK feed runs on demand
alongside LinkedIn, Indeed, and Google Jobs search links and manual URL intake;
no provider credential is required. Review findings are checks for evidence linkage and role terms;
they cannot establish that a claim is true. The scenario never submits an
application.

## Documentation Map

- [`docs/START-HERE.md`](docs/START-HERE.md) — first vertical slice and validation
- [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) — system shape
- [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) — ownership boundaries
- [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md) — generation and document flows
- [`docs/internal/FOLLOW-UPS.md`](docs/internal/FOLLOW-UPS.md) — bounded P1/P2 work

## Customize Safely

Add styles, profiles, lexicon terms, and declaration records as data. Keep
sampler and selection kinds in the API so their invariants remain governed;
extend the proto first when adding a new transport operation. Never put model
credentials or vendor-specific logic in this scenario.
