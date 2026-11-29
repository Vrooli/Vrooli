# Integrations


Document resources, scenario dependencies, and integration contracts.

## Dependency Inventory

SDA's service manifest declares its resource and scenario dependencies. Security
Health is a separate optional local CLI/evidence integration: it is not a
declared scenario startup dependency. If the `security-health` CLI or its
dependency index is unavailable, SDA reports degraded security-index context.

## Vrooli Resources

SQLite stores local metadata. Ollama and Qdrant support semantic analysis and optimization surfaces.

## Scenario Dependencies

`proto-health` provides batch proto surface facts. `code-facts` provides fleet import facts. Security Health owns vulnerability scanning and dependency-index evidence; SDA invokes its local CLI for index status rather than declaring a scenario peer. SDA dependency health degrades when that evidence is unavailable, and governance commands consume vulnerability evidence for approval, denial, and remediation decisions. `test-genie` consumes SDA dependency health during dependency validation and consumes Security Health separately during the security phase. Deployment Manager is an optional readiness evidence sink when its owner token is configured; a fixed readiness URL remains supported, otherwise the peer is resolved per report.

## Third-Party Services

No external SaaS dependency is required for core local operation.

## Failure Modes

If fact services are unavailable, actual graph responses include upstream errors and drift may be incomplete. If Security Health is unavailable, dependency health reports a degraded `security-index` context but does not fail dependency readiness or run vulnerability scanners.

## Cross-References

- `../reference/configuration.md`
- `ARCHITECTURE.md`
- `../internal/SEAMS.md`
