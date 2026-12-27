# Commands

`cli/manifest.json` describes every command. `manifest.go` binds each group to the
services that it calls.

- One call and its answer: name the method in the manifest. No code is needed.
- More than that: a package here with `ManifestHandlers`, and its name in the
  manifest as `handler`.
- Print for a person first. `--json` prints the answer itself.
- A command that fails says so and ends with 1. Say what to do next.
- A key never comes as an argument.
