# Short technical article expansion

When a local-only `technical-article` run finishes below its requested word
band, the length repair now tries a bounded section expansion before falling
back to a whole-article rewrite. This prevents a short but factually supported
article from being replaced by another short rewrite.

## When it runs

- The run is local-only, has no passage scope and uses `technical-article`.
- The draft is below the band floor but at least halfway to it.
- The draft has a Markdown heading in its second half, such as a conclusion or
  verification checklist. The insertion goes immediately before the first
  closing heading, or before the last heading in that half when no closing
  heading is present. Articles without a usable section heading keep the
  existing whole-rewrite fallback.
- Unbalanced code fences, or a closing heading inside a fence, are never
  treated as an insertion point.

## What the model receives

The helper supplies the original brief and source facts (never generated plans
or style guidance), the text before the insertion point and the text after it.
It asks for one new plain-prose passage that explains a practical condition,
its consequence and the reader's next action using only supplied facts. The
aim is the midpoint of the requested band minus the current count, capped at
three paragraphs and a bounded output-token limit.

## Validation

A candidate is accepted only when it is plain prose with enough words to help.
It is rejected and retried once with the rejection reason when it contains a
fence, heading, list, table or rule, generic filler or meta commentary,
repeated prose, a link, an unsupported citation, inline code, flag or number.
Every rejection and acceptance is recorded in `Run.LengthRepair` with kind
`expand`.

Insertion preserves every surrounding byte, including commands, code,
citations, headings, checklist items and the conclusion. Existing explicit
word floors and final failure messages are unchanged: after at most two
bounded repair attempts, a draft still outside the band fails with the
received and requested word counts. Remote runs never invoke this expansion.

## Related files and focused tests

- `api/internal/prose/length.go`: narrow dispatch from `expandByForm`.
- `api/internal/prose/technical_expand.go`: insertion point, prompt and checks.
- `api/internal/prose/technical_expand_test.go`: regressions.
- `docs/operations/LENGTH.md`: word target parsing and repair loop.

Run from `scenarios/prose-studio/api`:

```sh
go test -count=1 ./internal/prose -run 'TestTechnicalArticleExpansion|TestTechnicalExpansion|TestApproximate|TestWordRange|TestRepairBounded|TestTechnicalArticleGuidance|TestArgumentExpansion|TestContractExpansion|TestExpansionDoesNot'
```
