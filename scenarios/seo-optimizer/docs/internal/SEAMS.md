# Extension and testing boundaries

## Wire contracts

HTTP JSON carries project requests. The Test Genie adapter uses generated Scenario Validation v1 types. Keep generated types at the transport boundary.

## Workflow transitions

A checked plan dependency and an accepted owner handoff describe different events. Keep transition rules with the domain that owns each change.

## Current seams

Capture isolates HTTP and browser observation. Execution separates private proposals from protected investigation. Planning delegates external work through owner clients. Workspace owns transactional access.

## Adding a new seam

Introduce a boundary when an owner, failure mode or test dependency changes. Specify accepted inputs, deadlines, replay behavior and evidence for a successful response.

## Architecture Alignment Notes

Keep network access out of storage transactions. Recheck authority after any long interaction. Distinguish unknown owner state from confirmed failure.

## UI-side seams

The workspace module centralizes request parsing and revision updates. Domain modules should reload authoritative state after a conflict and ignore results for an earlier project.

## What is NOT a seam

Pure calculations, layout choices and labels need no new service or transport. Keep them close to their domain and test behavior with small examples.

## API contract manifest

The [route reference](../reference/api-endpoints.md) describes JSON operations. The Test Genie descriptor declares the Connect provider and release evidence policy.

## Cross-references

[Workflows](../concepts/FLOWS.md) · [Domain map](../concepts/DOMAINS.md)
