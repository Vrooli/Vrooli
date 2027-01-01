# Atlas commands

## Global flags (provided by cli-core)

Keep the executable name `tech-tree-designer`. Global flags such as `--api-base`, `--instance`, `--auto-start` and `--no-color` precede the command. Check the selected runtime before a mutation. A variant name by itself provides no isolation guarantee. A command must explicitly implement dry-run support.

## Built-in commands (auto-provided by `cli-core`)

Use `help` and `version` to verify the installed CLI. `status` probes the API. `configure` inspects connection settings. Keep credentials out of transcripts and exports.

## Scenario commands

| Task | Example |
|---|---|
| List editable worlds | `tech-tree-designer world list --json` |
| Read one named decision or idea | `tech-tree-designer world load atlas --kind thought --id atlas-purpose --json` |
| Inspect a branch | `tech-tree-designer world load learning --kind tile --parent seat-handoff --json` |
| Inspect prior work | `tech-tree-designer world history learning --json` |
| Find edited documents and commit options | `tech-tree-designer world commit --help` |
| Inspect a provider neighborhood | `tech-tree-designer graph neighbors agent-manager --depth 1 --json` |
| Query inventory and source warnings | `tech-tree-designer graph systems --json` |
| Replay an actual handler experiment | `tech-tree-designer assess release --json` |
| Check a pinned world case | `tech-tree-designer assess release --world <world> --revision <n> --target <tile> --json` |
| List planned protocol packages | `tech-tree-designer plan list --json` |
| Inspect independent source coverage | `tech-tree-designer ontology coverage --json` |
| Read the review command family | `tech-tree-designer proposal help` |

Use `world create` for an independent fork. Pin source and revision. For a commit, send a JSON array of edits with kind, id and data, or an explicit remove flag. Supply the current expected revision, a request ID and a message describing the reason. Use the same command and request ID only for a retry of the identical operation.

Use `plan tree`, `add`, `rm` and `validate` to maintain draft protocol files. Use `proposal read`, `revise`, `select`, `get` and `apply` for the reviewed path. Legacy `plan materialize` refuses direct writes. Authorization, base checks, selection semantics and recovery are in [review](REVIEW.md).

## Output contracts

Put `--json` after the subcommand. Parse the emitted fields, including snake_case names in CLI JSON and lowerCamelCase names in Connect JSON. Check the exit code before interpreting data. A successful assessment request may return a blocked release. Missing sources and partial coverage remain limitations even on exit zero.

## Cross-references

[API reference](api-endpoints.md) · [Quick start](../QUICKSTART.md) · [Recovery](../operations/RUNBOOK.md)
