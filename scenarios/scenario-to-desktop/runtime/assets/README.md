# assets - Asset Verification and Playwright Setup

The `assets` package verifies bundled assets and configures Playwright-based browser automation services.

## Overview

Desktop bundles include binary executables, data files, and other assets. This package ensures all required assets exist and are valid before services start. It also handles special setup for Playwright-based services that need browser binaries.

## Key Components

### Asset Verification

| Type | Purpose |
|------|---------|
| `Verifier` | Validates asset existence, size, and checksums |

### Playwright Setup

| Function | Purpose |
|----------|---------|
| `ServiceUsesPlaywright(svc)` | Detect if service needs Playwright |
| `ApplyPlaywrightConventions(cfg, svc, env)` | Configure Playwright environment |

## Asset Verification

Assets can be verified for:

| Check | Description |
|-------|-------------|
| Existence | File must exist at specified path |
| Size Budget | File size must be within tolerance |
| Checksum | SHA256 hash must match |

```go
verifier := assets.NewVerifier(bundlePath, fs, telemetry)
if err := verifier.EnsureAssets(service); err != nil {
    // Asset verification failed
}
```

## Manifest Example

```json
{
  "assets": [
    {
      "path": "models/llm.bin",
      "size_budget_bytes": 4294967296,
      "size_budget_slack_percent": 5,
      "sha256": "abc123..."
    }
  ]
}
```

## Playwright conventions

Device Control declares a [managed browser package](../../../device-control/bundle/README.md#transfer-interactive-desktop-browser-assets)
and a dedicated `playwright_driver` port. At startup
`ApplyPlaywrightConventions` checks the generated service bindings,
the package digest and the allocated port. Embedded services use the
owning peer's resource prefix. Conflicting executable paths, driver URLs,
ports or changed files stop startup before the driver runs.

| Environment | Authoritative value |
| --- | --- |
| `PLAYWRIGHT_DRIVER_PORT` | Dedicated allocation for this service |
| `PLAYWRIGHT_DRIVER_DIR` and `PLAYWRIGHT_DRIVER_SCRIPT` | Verified driver directory and entry point |
| `PLAYWRIGHT_BROWSERS_PATH` | Absolute path to the packaged runtime |
| `PLAYWRIGHT_NODE_PATH` | Packaged Node interpreter |
| `BROWSER_EXECUTABLE_PATH` | Verified Chrome executable |

The scenario also verifies its compiled browser pin. Provisioning happens
before the desktop build. Runtime verification does not install a browser or
consult a developer cache. For a standalone executable service, the runtime
checks the explicit package-relative executable against the bundle root.

```go
cfg := assets.PlaywrightConfig{BundlePath: bundlePath, FS: fs, Ports: portAllocator}
if err := assets.ApplyPlaywrightConventions(cfg, service, envMap); err != nil {
    return err
}
```
