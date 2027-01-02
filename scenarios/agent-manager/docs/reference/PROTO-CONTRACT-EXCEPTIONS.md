# Proto Contract Exceptions

The [Proto Health register](../../.vrooli/proto-health-exceptions.json) uses one `exceptions` array for two different decisions. The provider checks exact protobuf names in both cases.

## Legacy migration

An entry with `expires` keeps a warning visible until the compatibility work is complete. Only the three names below have a migration waiver.

| Finding | Scope | Decision | Exit criterion |
| --- | --- | --- | --- |
| `proto.shared_type_misplaced` | `RunEvent`, `ExecutionPolicySnapshot`, and `Run` | Preserve established V1 names and generated-client imports. Moving a message into `v1/shared` changes its full protobuf name. | V2 migration with consumer inventory, compatibility plan, regenerated clients, and cross-scenario validation. |

## Domain records exposed by the API

An entry with `owner_domain` identifies a record that the public API carries from its defining domain. Proto Health checks the defining folder against that declaration. A mismatched owner or duplicate declaration fails validation. The API and domain share the protobuf package `agent_manager.v1` and generate separate Go packages.

| Domain file | Record | API use |
| --- | --- | --- |
| `effort.proto` | `EffortEnrollment`, `EffortDiscovery`, `EffortSignal`, `EffortDecision` | Supervision returns the records that the board and list methods read. Only an operator can answer a decision. Recording the answer requires the matching resolution time. |
| `effort.proto` | `StepBackTrigger` | The run tree and effort assignment describe the same observed transcript trigger. |
| `profile.proto` | `ExecutionPreferences` | Run creation and workflow start accept the same preferences. Workflow execution retains its selection. |
| `run.proto` | `AdmissionContractSnapshot`, `AdmissionContractBinding` | The run tree projects the parent's original bytes and the child's binding to the matching declaration. |
| `watch.proto` | `CohortWatch`, `SupervisionReplayReport` | Watch responses carry a revision. Policy reads expose the comparison from the evaluation operation. |
| `workflow.proto` | `WorkflowEngagementGrant` | The execution retains the owner's ceilings, including an explicit zero retry limit. |

The [ownership test](../../api/internal/config/proto_ownership_test.go) checks field and service references in the committed descriptor image. A third domain using a registered record requires review. Put reusable types with independent domain consumers in `v1/shared`.

## Stability policy

`AgentManagerService` remains an experimental compatibility Connect service. A method is available over Connect only when the registered `AgentManagerConnectHandler` explicitly implements it. Verify each operation through its handler. REST and native CLI operations have their own support contracts.
