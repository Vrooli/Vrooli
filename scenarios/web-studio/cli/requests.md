# Compose from a saved design request

Run `web-studio briefs list --work studio` to find requests, then `web-studio briefs get design --json` to inspect the assignment, references, work ID and parent version. To create one from a JSON file, use `web-studio briefs create request.json --json`. Supply a title, a nonempty brief object and the exact prompt. Include workId for an existing work and parentLabel for a revision.

For a request named `design` on work `studio` revising `v1`, put this in the managed folder's work.json before composing.

```json
{"workId":"studio","label":"v2","revises":"v1","entry":"index.html"}
```

```sh
web-studio inputs compose "$folder" v2 --request design
```

Use a fresh output label. Omit revises when the request has no parent. Composition copies the saved prompt into the brief block, inherits research settings and includes the parent review when present. Conflicting research or parent overrides fail. Use either --request or --brief. After building the design, run `web-studio works sync "$(basename "$folder")"` for a folder in the default managed root. Sync checks the manifest against the composed request before publishing.
