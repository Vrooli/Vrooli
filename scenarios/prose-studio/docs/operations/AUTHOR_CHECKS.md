# Unresolved author checks after generation

Author checks make remaining generation constraints visible to the writer without adding a gate, suppressing a warning or changing a validator. They reuse the production `ScriptTiming.reviewIssues` diagnostics and the literal, structure and length checks from the compose completion path.

## Persisted candidate contract

At the end of a run, `api/internal/prose/compose_checks.go` builds `authorChecks` for each exact final candidate text:

```json
{
  "authorChecks": [
    {
      "text": "exact candidate text",
      "checks": [
        {
          "kind": "script-timing",
          "message": "too long: timed beat 15-20s has 15 spoken words, maximum 14",
          "advice": "Shorten the spoken lines in the flagged beat to the stated maximum, keeping required facts and caveats."
        }
      ]
    }
  ]
}
```

- `kind` is `script-timing`, `script-format`, `script-structure`, `length`, `literal` or `structure`.
- `checks` is always an array for a inspected candidate. An empty array means the candidate was inspected without warnings; it is not approval and must not be shown as an all-clear.
- Checks cover timed-script beat budgets and timestamps, total script length, requested format/runtime and beat coverage, requested word-range or narration length, required literal strings and heading/list structure.
- Runs remain completed with their generated text. Failed length or validation gates elsewhere keep their existing behavior; author checks only report what remains unresolved on the saved candidate.

The checks are persisted with the run (`studio_runs.payload`) and returned unchanged by the run endpoint and by editorial proposal reads (`candidates` and `authorChecks` in `desk_requests` responses). Manual proposals do not invent checks.

## Writer visibility

- **CLI:** `prose-studio write status RUN_ID --json` includes `authorChecks` for the saved run. Human output also prints each check and its advice to stderr next to the matching draft.
- **Proof and Checks margin:** the V5 editor fetches the piece's run and shows checks only when `entry.text === p.text`. After a manual edit, the earlier checks are hidden and a stale notice is shown instead; nothing claims the edited text passed.
- **Revision flow:** the proposal view matches `authorChecks` to the exact shown candidate or take. Switching takes shows only that take's checks; editing the candidate hides them behind the stale notice. Working text and feedback stay intact, and no check is applied to an unrelated selection or draft.

## Verify

From `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/prose -run 'TestAuthorChecks|TestPersistedCandidateAndEditorialRequestExposeAuthorChecks|TestTimedScript|TestFidelity|TestEditorialGeneratedProposal'
```

From `scenarios/prose-studio/ui`:

```sh
pnpm exec vitest run src/v5/editor/AuthorChecks.test.tsx src/i18n/locales/locales.test.ts
pnpm exec tsc --noEmit
```
