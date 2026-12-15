# CLI commands

The executable owns command names, flags and usage text. Run `react-component-library --help`, then `<group> --help` or `<group> <command> --help` for the current surface. The command manifest is `cli/manifest.json`; runtime help is the supported user-facing reference.

See [configuration](configuration.md) for environment and config-file precedence, [troubleshooting](../guides/troubleshooting.md) for common failures, and [CLI architecture](../concepts/ARCHITECTURE.md#inside-the-cli-thin-wrapper-domain-organized) for implementation boundaries.

## Global flags (provided by cli-core)

Use `react-component-library --help` for global options and their current descriptions.

## Built-in commands (auto-provided by `cli-core`)

Use the executable's top-level help for built-in command usage.

## Scenario commands — `components`

Use `react-component-library components --help`, then the selected command's `--help`, for scenario-specific arguments.

## Output contracts

Use `--json` when a command's machine-readable response is needed; command help describes the supported options.

## Adding a new command

Register commands in `cli/domains/<domain>/register.go`, declare arguments with `cliapp.ArgSchema`, and add handlers and tests in that domain. Add API metadata and a CLI mapping to `api/cmd/gen-endpoints/cli_commands_seed.json`, then run `make endpoints` to regenerate `.vrooli/endpoints.json`. See [API endpoint changes](api-endpoints.md#adding-a-new-endpoint) and [testing guidance](../internal/TESTING.md).

## Inspect a running page

```bash
react-component-library page inspect react-component-library /coverage --json
```

Page inspection consumes the GCT `ux-capture.v1` bundle from one BAS browser session. RCL verifies declared artifact size and SHA-256 against the bundle manifest. Routes must be concrete and same-origin; a missing outline fails inspection, while unavailable screenshot or identity lenses remain warnings. The selected source is resolved through the same library resolver used by package consumers. See `api/internal/pageinspect/service_test.go` for the focused behavior checks.

## Cross-references

- [API endpoints](api-endpoints.md) — API mappings and wire contract sources
- [Configuration](configuration.md) — environment and CLI settings
- [Troubleshooting](../guides/troubleshooting.md) — common command failures
