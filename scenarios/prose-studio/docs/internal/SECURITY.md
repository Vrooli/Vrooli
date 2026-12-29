# Security — Prose Studio

## Private workspace boundary

Treat the installation and its backups as private. Use a separate installation for unrelated users. A connected account does not change the local library owner.

## Data Sensitivity

| Data | Sensitivity | Owner | Details |
|---|---|---|---|
| Drafts, private notes, applications and portable backups | `CONFIDENTIAL` | Installation owner | Library backup JSON includes plain text. Limit access to the owner and keep it out of logs. |
| Training samples and collection results | `CONFIDENTIAL` | Set owner | Confirm rights and destinations independently. Review restored samples before allowing training. |
| Prompts, source artifacts, and generated prose | `INTERNAL` or `CONFIDENTIAL`, declared per profile | The consumer that supplies the brief and the operator who runs the profile | Profiles that omit `privacy_class` keep the historical `CONFIDENTIAL` default. `prose-studio/human-voice` declares `INTERNAL` because its reader-facing short-form copy is routed to an approved hosted provider. Book and video profiles are `local_only`. |
| Application-document inputs and generated sentences | `CONFIDENTIAL` | The consuming scenario (for example Career Desk) | `GenerateApplicationDocument` is `private_ephemeral`, requires a `local_only` profile, and persists neither prompt, sources, nor generated text. |
| Consumer declarations (styles, profiles, axis spaces) | `INTERNAL` | The consuming scenario | Files under the consumer's `.vrooli/prose-studio/` are authoritative; content hashes and provenance are retained. |
| Session, candidate, round, and document records | `INTERNAL` | Prose Studio | Scenario-local SQLite. The database contains generated text for persistent profiles and never provider credentials. |

## Auth And Authorization

The scenario has no product auth provider. It is an operator tool on the local
host, and its API and UI are protected by the lifecycle boundary rather than a
multi-user identity model. Authorization decisions that belong to a consumer
(which claims are supported, whether a draft may be published) stay with that
consumer. Do not add user accounts or multi-tenant access without revisiting
this document.

## Secrets

| Secret | Source | Required? | Details |
|---|---|---|---|
| None | n/a | no | Prose Studio holds no provider credential. The Prose key is `vrooli/prose:api-key` in the credential authority, resolved by `resource-prose` behind AI Gateway. |

## Remote Egress

Remote generation is decided by AI Gateway, not this scenario. A `remote_only`
profile with `CONFIDENTIAL` content is refused unless AI Gateway has a
per-user consent grant for the selected source; `prose-studio/human-voice`
declares `INTERNAL` for its reader-facing channel, and local-only profiles keep
confidential work on the host. The scenario never reads the Prose key or speaks
the provider protocol.

## Threat Model

| Risk | Impact | Mitigation | Status |
|---|---|---|---|
| Confidential draft sent to a hosted provider | Content disclosure beyond the intended boundary | AI Gateway's own-key/consent gate; local-only profiles for private editorial work; profile-level privacy class | implemented in AI Gateway, exercised by prose-studio profiles |
| Provider credential copied into scenario storage | Credential exposure and recovery failure | Credential descriptor lives with `resources/prose`; no key in Prose Studio config, database, prompts, or logs | implemented |
| Consumer declaration path traversal | Reading or writing outside the declared root | Reindex walks the declared `.vrooli/prose-studio` subtree; paths are compared under the resolved root | implemented |
| Fabricated claim presented as supported | Editorial and legal risk | Application documents require confirmed source literals and sentence-level source references; Prose Studio never decides claim truth | implemented |
| Machine-generated text published without disclosure | Reader trust and policy risk | Every candidate carries `machine_generated` and `disclosure` at birth; no interface frames this as detector evasion | implemented |

## Security Gaps

| Gap | Severity | Revisit Trigger |
|---|---|---|
| No product auth or multi-user isolation | medium | A hosted or shared deployment exposes the API to more than one operator. |
| No UI control for per-request privacy class | low | Operators need to change channel sensitivity without editing a declaration. |
| Prose access is waitlisted | low | The key is provisioned; run the human-voice comparison before claiming Prose is the measured default. |

## Cross-References

- [`../concepts/DATA.md`](../concepts/DATA.md) — data ownership and retention
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — external services and secrets
- [`ERROR-HANDLING.md`](ERROR-HANDLING.md) — error response behavior
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved security debt
