# Operations

`kokoro` is organized as a native `managed-service` resource.

## Architecture Boundary

Keep responsibilities split cleanly:

- `resource.json` owns declarative lifecycle, acquisition, port, export, and health metadata.
- `cli/` owns the binary entrypoint, wiring, and delegated command registration.
- `cli/internal/` owns Kokoro-specific Go logic that cannot be expressed through the manifest or shared control-plane packages.

Do not turn `cli/main.go` into the implementation surface. Keep native lifecycle decisions in the manifest and shared managed-service control plane.

## Operator Checklist

- Keep native acquisition, ports, and health checks declared in `resource.json`.
- Keep mutable config and runtime state in canonical resource storage paths.
- Prefer shared `vrooli resource ...` lifecycle behavior before adding resource-local commands.

## Qualified placement

The CUDA artifact starts with `USE_GPU=true` and `DEVICE_TYPE=cuda`. Its declared
4 GiB work budget is a starting point for host sizing. After readiness the
[private edge](../../../packages/capacity/activityedge/README.md) on port
`8880` can retain measured idle residency plus headroom. Synthesis reacquires
the remaining budget before forwarding. A busy GPU can return HTTP 503 with
`Retry-After` on a running CUDA worker.

CPU placement sets `USE_GPU=false`, `DEVICE_TYPE=cpu` and
`CUDA_VISIBLE_DEVICES=-1`. A fresh launch can fall back to CPU after a GPU
admission refusal. `VROOLI_GPU=off` selects CPU for one launch. Both keep
the host-selected installation. The durable operator setting
`accel_preference=force_cpu` selects the CPU artifact at acquisition.
Both placements use eight threads for OpenMP, MKL and OpenBLAS. Warm
streaming measurements on one RTX 4070 host were 40–160 ms for CUDA and
210–600 ms for CPU.

A capacity downgrade verifies the existing executable and model pins before
draining the worker. Missing inputs, a replacement target or an older activity
edge block the handoff. After updating the controller and resource CLI, a
managed restart enables the private edge protocol. If an earlier CPU switch
left `needs_reacquire`, check the acquisition explanation, then run
`vrooli resource install kokoro --reacquire` under the intended preference.

```sh
vrooli resource status kokoro
vrooli resource acceleration explain kokoro
vrooli resource acquisition explain kokoro
vrooli capacity list --owner kokoro --active
```

## Artifact immutability

Kokoro keeps temporary voice tensors on the device that created them.
The launcher gives each device a private writable `TMPDIR` under
`RESOURCE_CACHE_DIR`. CPU warmup can reuse the installed CUDA runtime
without reading any CUDA tensors left in the shared system temp directory.

The service launches Python with `-B` and redirects any bytecode cache with
`PYTHONPYCACHEPREFIX`, so running the service never mutates the verified
artifact tree. The Python wheel steps declare `module_only: true` (the service
invokes `python -m uvicorn`, not installed console scripts), which removes
host-interpreter script shebangs from the composed tree so the pinned artifact
digest is reproducible across hosts and matches `resource.json`.
