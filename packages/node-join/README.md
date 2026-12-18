# node-join

`node-join` is the shared authority for copyable machine-side Bridge node join
instructions. It owns:

- target spelling (`unix` / `windows`),
- control-plane URL normalization,
- setup-profile resolution through `packages/setup-contract`,
- shell escaping and the exact POSIX/Windows bootstrap commands,
- the canonical owner approval command shape.

Bridge readiness (API, CLI, and UI) renders commands from this package so one
profile registry and one command contract drive every surface.
