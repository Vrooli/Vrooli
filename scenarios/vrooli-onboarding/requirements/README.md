# Requirements

Each folder describes one part of the product. [`index.json`](index.json) imports the modules and lists their requirement IDs.

- `prd_ref` names the operational target in [`PRD.md`](../PRD.md) that a requirement serves.
- `children` breaks a promise into parts. `depends_on` names requirements that must hold first. Either can refer to another module.
- Each `validation` points to a test or manual procedure. Its notes describe what the check covers. A fixture can prove one part of a larger promise while the end-to-end check remains `planned`.
- Test Genie's [auto-sync](../../test-genie/docs/phases/business/requirements-sync.md) updates statuses and the evidence snapshot from comprehensive suite results. Use `[REQ:ID]` in the relevant test to identify the requirement. A passing unit test cannot renew an expired manual check.

| Folder | Promise |
|---|---|
| `01-readiness` | Ready is only said after a check that passed |
| `02-library` | One list of every app and engine, and how each app runs |
| `03-changes` | An exact plan, then a yes for that plan only |
| `04-settings` | One writer that keeps what it does not own |
| `05-house` | Every app has a room that keeps its place |
| `06-keys` | A key goes to the key store. Showing one requires a verified person’s explicit confirmation |
| `07-host` | Changes to the computer itself are named first |
| `08-other-computers` | The same answers from a bundle and from another computer |
| `09-contract` | The declared calls, commands and routes exist |
| `10-first-ten-minutes` | One paragraph, one plan, and a first job on a copy |
| `11-screens` | What a person sees and can do |

From the repository root, run `go test ./scenarios/vrooli-onboarding/requirements` to check the index, cross-references and evidence files. Then run `vrooli scenario requirements validate vrooli-onboarding` and read the summary and findings. The validator can report a failed assessment with a zero exit code.
