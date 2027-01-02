# harness-lifecycle

Shared coding-harness lifecycle boundary (Go package `agentinstall`).

Full deployments reach it through control-plane resource actions and the Dependency
Analyzer. Desktop uses verified native acquisition. Both prepare declared compressed
native artifacts without running installer scripts.

Onboarding and the installed-agent inventory use the same local sign-in probe.
The agent descriptor supplies the command and the exact evidence of each state.
Only the state and presence of the executable leave the check. The output limit
applies to stdout and stderr together. Overflow, a timeout, a signal or
conflicting evidence leaves the result unknown. An ordinary unsuccessful exit
can establish a signed-out state when the agent says so explicitly.

See `.vrooli/package.json` and [package governance](../../docs/package-governance.md).
