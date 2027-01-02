# Running and configuring Graphics Studio

Use the scenario lifecycle for normal operation:

```bash
make setup
make start
make status
make stop
```

The lifecycle supplies runtime ports and environment. Their source is
`.vrooli/service.json`; scenario-wide port policy is in
[`docs/reference/port-allocation.md`](../../../../docs/reference/port-allocation.md).
Avoid copying service values into this page.

Use the installed CLI's `--help` for flags and `graphics-studio configure
--help` for per-user CLI settings. Brand-bound rendering uses the style's
stored ink defaults when no brand is supplied; explicit brand tokens override
matching defaults. Catalog seed upgrades are applied on scenario start, while
operator-authored records are preserved.

For design boundaries and runtime dependencies, see
[`concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md). For the data contract,
see [`concepts/DATA.md`](../concepts/DATA.md).
