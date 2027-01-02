# CLI command discovery

The installed command is the live interface:

```bash
graphics-studio --help
graphics-studio catalog --help
graphics-studio surfaces --help
```

`cli/manifest.json` declares the command names, flags, RPC bindings, and
permissions. `cli/domains/` implements their handlers. Use the manifest and
`--help` output instead of maintaining a second command table here.

For API-base and per-user CLI configuration, see
[configuration](configuration.md).
