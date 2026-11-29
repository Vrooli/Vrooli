# System architecture

This page is the navigation index for Browser Automation Studio architecture. The authoritative architecture map is [Architecture](concepts/ARCHITECTURE.md); it records current system boundaries, invariants, owner decisions, and implementation evidence. This index routes readers to that map and to focused subsystem references.

## Runtime at a glance

The [execution architecture](architecture/execution.md) owns the source-backed runtime path, including workflow admission, typed plans, browser execution, evidence, status, and event delivery. This index does not repeat its flow diagram or owner summary.

## Architecture references

| Topic | Owner reference |
| --- | --- |
| System boundaries, invariants, and cross-domain ownership | [Architecture map](concepts/ARCHITECTURE.md) |
| Workflow plans, flow control, browser sessions, events, and execution evidence | [Execution architecture](architecture/execution.md) |
| Driver and navigator interfaces | [Driver interface](architecture/driver-interface.md) |
| Manual recording and action persistence | [Recording architecture](architecture/recording.md) |
| Vision-based navigation | [AI navigation architecture](architecture/ai-navigation.md) |
| Runtime reconciliation | [Reconciliation architecture](architecture/reconciliation.md) |

## Implementation entry points

Use the [execution architecture source map](architecture/execution.md#source-map) for workflow execution paths, [recording architecture](architecture/recording.md) for manual capture, and [AI navigation architecture](architecture/ai-navigation.md) for vision navigation. Replay export remains a distinct path in `api/services/export/`, `api/handlers/export/`, and `ui/src/export/`.

Read [Domains](concepts/DOMAINS.md), [Flows](concepts/FLOWS.md), [Data](concepts/DATA.md), and [Integrations](concepts/INTEGRATIONS.md) for product-specific domain contracts. Operational and test procedures belong to their [runbook](operations/RUNBOOK.md) and [testing guide](internal/TESTING.md).
