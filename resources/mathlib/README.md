# Mathlib

Mathlib provides reproducible Lean environments for checking local mathematics.

| Profile | Mathlib commit | Use |
| --- | --- | --- |
| `v4.33.1` | `0df444a360eaa60ab8c11dca51a86af692955474` | Default for Math Research receipts and Lean drafts |
| `v4.36.0` | `fc4f59e577feb1a4956671bc04ac18aaaf8cd842` | Independent Lake comparator and Lean drafts on a second release |

```sh
vrooli resource install mathlib
resource-mathlib profile inspect --json
```

Install the second profile on demand with `resource-mathlib profile install --profile v4.36.0`. Pass `--profile v4.36.0` to `profile inspect` or `health` to check it. Each profile has its own workspace. The installer discards compressed downloads
after Lake unpacks them, including on a failed install. If a profile already
has a populated download cache, the installer continues using it for offline
repairs and leaves it in place.

Installation uses Elan, Git, and Lake's Mathlib cache. The first install needs
network access, Git, curl, and about 16 GiB of free space per profile for the
toolchain, workspace, and downloads. Elan uses `ELAN_HOME` or its default user-local home.
The resource uses `VROOLI_MATHLIB_CACHE_DIR` or the platform user cache under
`vrooli/resources/mathlib`. Keep project and theorem sources outside that
regenerable cache.

Inspection verifies the pinned Mathlib checkout and its locked dependency
checkouts, and resolves the installed toolchain and library paths. The JSON result reports `ready`, `lean_toolchain`,
`mathlib_commit`, `workspace`, `lean`, `leanchecker`, `lake`, and the ordered list
`lean_path`. To run a proof outside the checkout, join `lean_path` with your
platform's path-list separator and set `LEAN_PATH` to the result. Set
`LEAN_SYSROOT` to the directory containing the inspected executables' `bin`
directory. Leanchecker uses it to find the correct standard library.

Installation and `resource-mathlib health` also elaborate and replay a small Mathlib theorem using Lean and leanchecker. Use `health` when a command must fail unless that proof check passes. The resource has no background process. Proof execution was tested on
Linux amd64. The independent comparator requires Bubblewrap and Linux namespaces.
