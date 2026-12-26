# Bundle export

The desktop packager calls `POST /api/v1/bundles/export`. The exporter gets a skeleton from Scenario Dependency Analyzer, applies stored profile substitutions, merges [local secret plans](deployment-secrets.md) when requested, validates the manifest and computes its SHA256 checksum.

```json
{
  "scenario": "picker-wheel",
  "tier": "tier-2-desktop",
  "include_secrets": true,
  "stage_bundle": false
}
```

Provide `profile_id` to load saved build configuration. Production exports that include secret plans require publisher authorization. The response carries the manifest, checksum and generation time. A checksum allows an integrity check. Publication requires separate approval and target evidence.

## Bundle Manifest Schema (v0.1)

### Root Properties

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `schema_version` | string | Yes | Must be "v0.1" |
| `target` | string | Yes | Must be "desktop" |
| `app` | object | Yes | Application metadata |
| `ipc` | object | Yes | Inter-process communication config |
| `telemetry` | object | No | Telemetry configuration |
| `ports` | object | No | Port allocation rules |
| `swaps` | array | No | Dependency swaps applied |
| `secrets` | array | No | Secret definitions |
| `services` | array | Yes | Service definitions |

### App Object

```json
{
  "name": "picker-wheel",
  "version": "1.2.3",
  "description": "Optional description"
}
```

### IPC Object

```json
{
  "mode": "loopback-http",
  "host": "127.0.0.1",
  "port": 47710,
  "auth_token_path": "runtime/auth-token"
}
```

### Secret Object

```json
{
  "id": "jwt_secret",
  "class": "per_install_generated|user_prompt|remote_fetch",
  "description": "JWT signing key",
  "format": "^[A-Za-z0-9]{32,}$",
  "generator": { "type": "random", "length": 32, "charset": "alnum" },
  "prompt": { "label": "...", "description": "..." },
  "target": { "type": "env|file", "name": "JWT_SECRET" }
}
```

### Service Object

```json
{
  "id": "api",
  "type": "api-binary|ui-bundle|resource",
  "description": "API server",
  "binaries": {
    "darwin-arm64": { "path": "services/api/macos-arm64/api" },
    "win-x64": { "path": "services\\api\\windows-x64\\api.exe" }
  },
  "env": { "PORT": "${api.http}" },
  "secrets": ["jwt_secret"],
  "data_dirs": ["data/app"],
  "log_dir": "logs/api",
  "ports": {
    "requested": [{ "name": "http", "range": { "min": 47040, "max": 47060 } }]
  },
  "health": {
    "type": "http|tcp|command",
    "path": "/healthz",
    "port_name": "http",
    "interval_ms": 500,
    "timeout_ms": 2000,
    "retries": 5
  },
  "readiness": {
    "type": "dependencies_ready|health_success|port_open",
    "timeout_ms": 30000
  },
  "dependencies": ["sqlite"],
  "migrations": [
    { "version": "2025-01-01", "command": ["./api", "migrate"], "run_on": "upgrade" }
  ],
  "assets": [
    { "path": "data/seed.sql", "sha256": "...", "size_bytes": 2048 }
  ],
  "gpu": { "requirement": "optional|required" },
  "critical": true
}
```

---

## Related

- [Example Manifests](../examples/manifests/desktop-happy.json) - Complete bundle.json example
- [Desktop Workflow](../workflows/desktop-deployment.md) - How bundles are used
- [CLI Reference](../cli/deployment-commands.md) - CLI commands for packaging
