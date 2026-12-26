# Long-form and script voices

Prose Studio ships reusable writing *styles* and *profiles*. A style is the
voice (directives, examples, anti-patterns); a profile binds a style to a task
(role, locality, length, composition). Declarations live in
`.vrooli/prose-studio/` and are loaded with `prose declarations-reindex`.

## Shipped voices

| Profile | Style | Shape | Voice |
|---|---|---|---|
| `prose-studio/blog-3b1b` | `three-blue-one-brown` | 4-7 sections | Intuition first: a concrete picture, then the idea arrives as a surprise. |
| `prose-studio/blog-mystery` | `mystery-narrative` | 4-7 sections | An investigation: the clue, the suspects, the reveal. |
| `prose-studio/blog-plain` | `plain-explainer` | 4-7 sections | Plain explanation for a smart newcomer. |
| `prose-studio/blog-socratic` | `socratic-dialogue` | 4-7 sections | A questioner asks exactly what the reader is about to ask. |
| `prose-studio/blog-build-and-reveal` | `build-and-reveal` | 4-7 sections | A counterintuitive claim dismantled brick by brick. |
| `prose-studio/in-this-town-doc` | `in-this-town` | 6-9 beats | A narrated Roblox "In this town, ..." story short, one sentence per line. |

All of the publish lanes set `locality: quality_first` and `privacy_class:
INTERNAL`, so AI Gateway ranks a credentialed hosted writer ahead of the local
fallback; a `blog-default` (local-first) lane remains for the no-credential path.

## Generating

Single document through the API:

```bash
POST http://localhost:19323/vrooli.prose_studio.v1.prose.ProseStudioService/CreateDocument
{"document":{"id":"...","profile_key":"prose-studio/blog-3b1b","title":"...",
 "outline":[{"intent":"...","summary":"<facts the writer may use>","target_words":300}, ...]}}
```

A batch, with one manifest:

```bash
python scripts/generate_batch.py --manifest batch.json
```

A manifest lists jobs; `mode: document` runs the section-composed path,
`mode: generate` runs one candidate, and `format: script` reflows the result to
one sentence per line. Each result lands in the outdir with a `manifest.json`.

## The "In This Town" script format

"In this town, ..." is a viral vertical Roblox story-short genre: a narrator
tells a small strange story and Roblox characters act it out. The format used
here is distilled from the `roblox-in-this-town` production skill
(`references/story.md`, `references/viral_patterns.md`) and measured hits:

1. **The rule**, first line, said as if normal: "In this town, ...".
2. **How it works**: one concrete example, with a number.
3. **The stakes**: a small case and a huge case of the rule.
4. **Town life** under the rule: a legend or a habit.
5. **"And me"**: the hero's place, very often the exception ("... except me").
6. **A person**: a named neighbour with two or three details that come back.
7. **The problem, three failed tries, and one last chance.**
8. **The big moment, then the twist**: an ending that flips the opening.

Writing rules: one sentence per line (each line is one shot); numbers as words;
names and exact numbers over vague words; dialogue in quotes; every line must be
showable; about three and a half to five words per second (a 60-120 s script);
plant two or three details early; end on a line that invites a comment or a part
two.

Because the section path writes connected paragraphs, the batch runner reflows a
`format: script` result to one sentence per line and keeps the beats as stanzas.

The single-shot `generate` path is not used for scripts: a model asked for a
JSON string can return the whole answer as a JSON string literal, and an
unescaped dialogue quote truncates it in transit (recorded as a known defect).
The section-composed document path is unaffected.
