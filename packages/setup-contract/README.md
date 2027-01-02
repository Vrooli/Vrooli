# setup-contract

`setup-contract` is the shared authority for canonical Vrooli host setup
profiles, profile aliases, environment names, the setup/v1 Selection schema
version, and the machine-readable profile query surface.

The control-plane CLI (`vrooli setup profiles`), installers, and Bridge
onboarding resolve this registry instead of restating profile names, aliases,
or phase policy in their own modules. It is a leaf package in the repository Go
module and carries no dependencies of its own.

Development, production and default setup provide Git, Go, Node and pnpm.
Linux and macOS also get `ast-grep` for the component library's import
scanner. Minimal setup skips repository generation and needs only Git at
bootstrap.

A production node join with no workload request passes `--resources none`
to setup. The preview and the setup command use the same selection. Explicit
selections and direct project setup keep their existing behavior.

Production setup with `--onboarding none` and no selected scenarios generates
the control plane contracts, including the first Proto snapshot. It defers
packages used exclusively as UI file dependencies to the consuming build.
Explicit project builds, development setup and setup with a selected scenario
retain the repository preflight. See [package governance](../../docs/package-governance.md).
