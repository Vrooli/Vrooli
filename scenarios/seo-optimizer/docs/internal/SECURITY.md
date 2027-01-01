# Access and evidence handling

## Data Sensitivity

Page contents, customer goals, queries, private drafts and exports can reveal sensitive information. Restrict retained evidence and avoid importing personal identifiers.

## Auth And Authorization

A trusted local workspace requires a local request without an active identity lock or conflicting proof. Forwarded owner requests require verification. Scope project reads and changes to the resolved workspace. A protected investigation requires independent human authorization.

## Secrets

Keep provider tokens in the installation's secret configuration. Never save bearer tokens in a brief, screenshot, log, report or exported project record.

## Threat Model

Treat fetched documents as untrusted. Reject nonpublic network targets, avoid executing imported scripts under the app origin and bind source bytes to the matching actor and project. Recheck revision conflicts before changing owner state.

## Security Gaps

Exercise the actual non-owner runtime role before hosted use. Maintain an independent deletion and backup policy. Require explicit human release and separate funding authorization.

## Cross-References

[Access controls](../guides/settings.md) · [Known limits](PROBLEMS.md)
