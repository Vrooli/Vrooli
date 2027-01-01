# Runtime configuration

## Environment variables

The lifecycle supplies API_PORT and UI_PORT. SCENARIO_DATA_DIR holds owner ledgers. SEO_RELEASE_EVIDENCE_DIR points at independently retained deployment receipts. For SEO_GSC_PROJECT_ID, SEO_GSC_PROPERTY, SEO_GSC_ACCESS_TOKEN and SEO_MONITOR_HOSTS see [Results](../guides/results.md).

## Service manifest (`.vrooli/service.json`)

The [service manifest](../../.vrooli/service.json) declares lifecycle, PostgreSQL and authentication requirements. A service credential for due work cannot establish a person's project identity.

## Schema bootstrap

The API initializes the compatibility schema and then verifies forward migrations. On drift, preserve the database and inspect recorded digests. Never clear migration history to force startup.

## CLI config file

Use `seo-optimizer configure --help` to inspect the supported client configuration. Keep credentials out of the checkout and shared terminal output.

## API-base resolution precedence

Use an explicit global `--api-base` for deterministic targeting. Otherwise cli-core resolves the installation using its configuration and discovery. The scenario also accepts SEO_OPTIMIZER_API_URL, API_BASE_URL and VITE_API_BASE_URL.

## Test/CI configuration

Set SEO_TEST_ADMIN_DSN and SEO_TEST_CLIENT_DSN only for disposable PostgreSQL tests. Use separate logins and keyword DSNs. Keep deployment receipts and live provider credentials out of test fixtures.

## Cross-references

[Storage](../workspace.md) · [CLI](cli-commands.md)
