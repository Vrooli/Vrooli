# API operations

## System

GET /health reports API readiness. GET /api/v1/scenarios lists installed scenario names without treating internal UI ports as public properties.

## Projects and workflows

GET or POST /api/v1/projects lists or creates sites. Use the [workspace contract](../workspace.md) for revisions and recovery. POST /api/capture accepts url, projectId and optional html. GET or POST /api/v1/projects/{id}/strategy evaluates saved or proposed evidence. For additional operations see [execution](private-execution.md), [planning](../guides/planning.md), [results](../guides/results.md), [settings](../guides/settings.md) and the service-only [due-work projection](due-work-projection.md).

## Adding a new endpoint

Register a method-specific route in its domain. Resolve the actor before project access. Validate payload bounds, revision and scope. Test a denied caller, another project with the same address and a conflicting edit.

## Cross-references

[Configuration](configuration.md) · [Audit and rechecks](page-audit-rechecks.md)
