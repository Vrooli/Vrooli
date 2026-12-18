# Workflow executor

[`compiler.Compile`](../compiler/compiler.go) builds one typed contract for a saved workflow, an ad hoc graph or a subflow. It resolves ordinary scenario URLs at compile time. An admitted application renderer resolves its own navigation at execution time, including in nested workflows.

- [The executor](simple_executor.go) checks engine capabilities, manages the session, retries individual instructions and records their outcomes.
- [Graph traversal](flow_executor.go) chooses the next edge for the action outcome and uses the same traversal for loop bodies. A failure stops unless the workflow explicitly permits continuation or has a recovery edge.
- [Loop execution](loop.go) owns the typed repeat, foreach and while controls. Its budget includes work in the body.
- [Execution state](../state/README.md) owns argument binding and visit numbers. Every repeated or nested visit gets a separate evidence index.

The engine executes a single instruction. The workflow service owns durable admission, cancellation and completion.
