# Access and privacy

Decide whether a record can leave the installation, who may request an operation and what further evidence is needed for customer deployment.

## Data Sensitivity

A private workspace can contain unpublished drafts, customer messages, account associations and commercial results. Backups, failure downloads and screenshots can reveal all of them. Treat source URLs as sensitive and exclude personal information from result identifiers.

## Auth And Authorization

The [API entry point](../../api/main.go) uses Vrooli authentication and a local owner socket where supported. [Operator verification](../../api/internal/operator/authorize.go) protects privileged peer requests. Use the current verified principal. A local display name, account label, integration preference or selected payer carries no authorization.

The provider release projection requires `channel-manager:read` and intentionally omits provider references. The candidate business account must appear in the verified membership list before requesting its usage. Neither check authorizes platform publication.

## Secrets

The credential authority owns secret values. A platform identity may contain a reference. Device Control owns browser profiles and protected sessions. Keep codes, cookies, login links, tokens and raw service responses out of workspace fields, shared logs and agent tasks. A workspace export includes user-entered text and requires the same care as the original.

## Threat Model

| Risk | Control and limit |
| --- | --- |
| Lost update between tabs | Conditional revision checks reject stale writes. Reconcile the private copy manually. |
| Forged publication claim | Check identity and destination references. A syntactically valid manual report still needs independent confirmation. |
| Untrusted public comment drives a task | Review selected inputs, keep external text as data and create only a draft task. Review before any execution. |
| Cross-account session reuse | Keep browser profiles unique, recheck assignment policy and require a separate operator decision per platform and action. |
| Disclosure through browser review | Use bounded evidence from the selected run. Leave raw recordings and protected artifacts with Device Control. |
| Stale usage after switching payer | Clear prior data and ignore late responses. Confirm any financial operation with its service. |

## Security Gaps

The workspace is shared within one installation. Verify tenant isolation, record-level permissions, retention, deletion and access logging before multi-user deployment. Environment and account ownership attestations need independent checks. A workspace activity list is editable application data and cannot serve as a tamper-resistant security audit.

## Cross-References

[Data handling](../concepts/DATA.md) · [Execution preflight](../operations/RUNBOOK.md#live-browser-execution-acceptance-operator-gated) · [Decisions](DECISIONS.md)
