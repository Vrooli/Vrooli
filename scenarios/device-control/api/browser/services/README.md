# Browser workflow services

[WorkflowService](workflow/service.go) owns admission, execution and recovery.
The [project reader](workflow/protostore_project.go) joins catalog identity and
timestamps with the saved description. The [workflow reader](workflow/protostore_workflow.go)
checks the indexed file inside its project root and decodes the V2 definition.

## Follow a run

1. [Saved execution](workflow/executions.go) resolves the requested version.
   [Ad hoc execution](workflow/adhoc_execution.go) receives a typed definition
   directly. The execution index records the reviewed project for each draft.
2. The service writes an [admission receipt](workflow/execution_snapshot.go)
   under the run ID and creates the index row before starting the browser.
   Both writes use the request's storage route.
3. The [compiler](../automation/compiler/compiler.go) produces one execution
   plan. The [executor](../automation/executor/simple_executor.go) evaluates
   dynamic inputs when each action runs. A nested workflow inherits the
   admitted target, including an application renderer when one was selected.
4. The [execution writer](../automation/execution-writer/file_writer.go) retains
   evidence and checkpoints. The [event sink](../automation/events/ws_sink.go)
   sends ordered updates. The index supplies the latest lifecycle state.
5. [WaitForExecution](workflow/execution_results.go) joins the local owner,
   including deferred cleanup. A cancelled wait ends observation. Stopping a
   run requires a separate request for the exact execution ID.

## Recover a run

[ResumeExecution](workflow/execution_resume.go) requires a failed or cancelled
execution, a matching receipt, the same workflow revision and a [durable
checkpoint](workflow/execution_checkpoint.go) agreeing with the last successful
step. Review any uncertain browser action before retrying it. Private proxy or
header settings require a fresh run. A test route can reconstruct its markers
only from a current authorized lease.

Resume creates a new execution linked to the original. The original receipt
stays intact. [Public execution fields](../internal/protoconv/README.md) are a
subset of the information needed for recovery.
