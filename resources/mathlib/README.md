# Mathlib

Mathlib provides a reproducible Lean environment for checking local mathematics.
The profile pins Lean to `leanprover/lean4:v4.33.1` and Mathlib to
`0df444a360eaa60ab8c11dca51a86af692955474`.

```sh
vrooli resource install mathlib
resource-mathlib profile inspect --json
```

Installation uses Elan, Git, and Lake's Mathlib cache. The first install needs
network access, Git, curl, and about 16 GiB of free space for the toolchain,
workspace, and downloads. Elan uses `ELAN_HOME` or its default user-local home.
The resource uses `VROOLI_MATHLIB_CACHE_DIR` or the platform user cache under
`vrooli/resources/mathlib`. Keep project and theorem sources outside that
regenerable cache.

Inspection verifies the pinned Mathlib checkout and its locked dependency
checkouts, then elaborates and replays a small theorem using the actual Lean
and leanchecker binaries. The JSON result reports `ready`, `lean_toolchain`,
`mathlib_commit`, `workspace`, `lean`, `leanchecker` and the ordered list
`lean_path`. To run a proof outside the checkout, join `lean_path` with your
platform's path-list separator and set `LEAN_PATH` to the result. Set
`LEAN_SYSROOT` to the directory containing the inspected executables' `bin`
directory. Leanchecker uses it to find the correct standard library.

Run `resource-mathlib health` when a command must fail unless the profile is
ready. The resource has no background process. Proof execution was tested on
Linux amd64.
