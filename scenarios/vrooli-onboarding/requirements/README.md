# Requirements

What this product promises. Each folder is one domain, and [`index.json`](index.json) lists them.

- `prd_ref` names the operational target in [`PRD.md`](../PRD.md) that a requirement serves.
- `validation` names the test that shows it. Every named file exists.
- `implemented` means that the test exists and passes. `planned` means that nobody has recorded a result yet.
- A requirement goes when its product goes. It is not kept as `failing`.

| Folder | Promise |
|---|---|
| `01-readiness` | Ready is only said after a check that passed |
| `02-library` | One list of every app and engine, and how each app runs |
| `03-changes` | An exact plan, then a yes for that plan only |
| `04-settings` | One writer that keeps what it does not own |
| `05-house` | Every app has a room that keeps its place |
| `06-keys` | A key goes to the key store and is never seen again |
| `07-host` | Changes to the computer itself are named first |
| `08-other-computers` | The same answers from a bundle and from another computer |
| `09-contract` | The declared calls, commands and routes exist |
| `10-first-ten-minutes` | One paragraph, one plan, and a first job on a copy |
| `11-screens` | What a person sees and can do |

Check them:

```bash
vrooli scenario requirements validate vrooli-onboarding
```
