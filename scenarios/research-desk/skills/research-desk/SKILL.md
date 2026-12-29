---
name: "research-desk"
description: "Read and steer supervised research through the research-desk CLI, with the file path that works when the desk is stopped."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["research-desk", "research", "usage"]
  status: "active"
  revision: 3
---

## Use Research Desk

The desk reads and steers `~/.vrooli/research`; its file grammar is
[`docs/reference/FILE-CONTRACT.md`](../../docs/reference/FILE-CONTRACT.md). Use the owner program
for the recurring inbox and topic summaries:

| View | Call |
|---|---|
| Operator inbox | `program-runtime library run research-desk.operator-overview --input view=needs-you` |
| Research topics | `program-runtime library run research-desk.operator-overview --input view=topics` |

Read `status` and `signals.result`: `needs-you` is a counts/time/redaction summary (no decision text, answers, options or paths); `topics` is a bounded slug list with numeric mission/commission counts. Treat `partial` or `truncated` as incomplete and `failed`, `refused` or `unavailable` as no summary. Use the owner CLI only for a deliberate detail review; keep private detail out of evidence. Leave caller/provenance unset; the verified session harness supplies identity. For other work:

- Activity: `research-desk now`, `commissions [--state]`, `commission <id>`, `changes <commission\|topic> <id> [--since]`.
- Packets and supervision: use the command shapes below; each command also supports `--help`.

```sh
research-desk launch-options [--topics <topic-a,topic-b>]
research-desk preflight <commission-id>
research-desk preflight --spec-file <spec.json>
research-desk build <spec.json>
research-desk build --relaunch-of <commission-id>
research-desk launch <commission-id> [--supersede <commission-id,...>] [--alongside <commission-id,...>]
research-desk launch-status <commission-id>
research-desk launch-messages <commission-id>
research-desk control <commission-id> <pause|resume|stop|discard|resend-stance|retry-goal>
research-desk say <commission-id> <direction|wind-down> [text]
```

For a preflight, pass either a prepared commission ID as the positional target or a spec
through `--spec-file`; do not combine them. `preflight <spec.json>` is also accepted by the
CLI when the positional path is an existing file, but `--spec-file` makes the spec input
explicit. Do not infer argument names from a command's label: ask that command for `--help`.
`launch-options` takes no positional arguments; `--topics` is optional and accepts
comma-separated topic slugs. To see all available options, run
`research-desk launch-options --help`.
- Operator decisions: `answer`, `verdict`; reviews: `reviews`. Answers and verdicts remain operator decisions. A fixed wind-down may be delegated only with an approved `research-wind-down` grant for the exact commission; freeform directions remain operator-only.
- Math and physics draft reviews use `research-desk.claim-review-evidence` with the claim ID, target SHA-256 and draft SHA-256. Inspect evidence-kind dispositions, review IDs and finding counts for one exact version at a time. [Peer-review workflow](../../../math-research/docs/peer-review.md)
- For prior-work review, discovery and active-claim watch receipts, run `research-desk.claim-search-evidence` with the exact claim ID. Open the dated Markdown in the Desk file viewer. [Claim search evidence](../../docs/reference/FILE-CONTRACT.md#claim-search-evidence)

Use `OPERATOR.md` to steer; never message a manager's chat. Unknown fields stay unknown. Launch
and control use `research-management` authorization. A delegated wind-down uses the separate,
exact-commission `research-wind-down` grant. Do not provide caller or provenance fields; the
verified session harness preserves caller identity. Use the exact authorization request shown
in a refusal. File fallback remains available when the desk is down.
