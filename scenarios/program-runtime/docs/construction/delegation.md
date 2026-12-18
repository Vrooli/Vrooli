# Delegation

Bounded typed inference and a delegated agent run are different cost tiers. Use
`ai.*` for short, schema-constrained work. Use `agent.*` only when the work is
genuinely agentic and unbounded.

Delegation is explicit and returns a Handle. Start and collect are separate, so
several runs proceed concurrently instead of serializing on one wait:

```python
request = {
    "owner": "<workflow owner>",
    "workflow_key": "<owner>/<workflow>",
    "input": {...},  # matches the workflow's declared inputSchema
}

started = agent.start(**request)
result = agent.collect(started, wait_seconds=30)
print(result.head(1))
```

`workflow_key` must name a workflow the owning scenario actually declares; an
unknown key returns a typed not-found failure rather than a silent no-op.

The Go bridge validates the session, applies the session's delegated-run spend
ceiling, and owns waiting. Do not implement a polling loop inside a program.
`agent.run(**request)` is the convenience form that starts and collects in one
call when concurrency does not matter.
For a retryable declared program, set `recoverable=True` and supply an
`idempotency_key` unique to the logical attempt. Program Runtime reserves an
owner execution key before dispatch. After an interruption, run `agent.start`
again with the same verified agent run, key, owner, workflow, and input. It
recovers the retained execution even when the first response was lost. Pass
the returned handle to `agent.collect` in the new wrapper session. Terminal
usage is applied once, including when Agent Manager cancels the execution.
