# Deployment secret plans

Deployment Manager reads a scenario’s enabled resources from its service manifest. The desktop bundle assembler uses the planner in process. Scenario to Cloud discovers Deployment Manager and reads the same metadata through `GET /api/v1/deployment/secrets/{scenario}`.

Preview the cloud plan with optional keys included.

```sh
deployment-manager secrets plan --scenario deployment-manager --tier tier-4-saas --include-optional
```

The default tier is `tier-2-desktop`. The CLI accepts additional comma-separated resources with `--resources`. The HTTP query uses `tier`, `resources` and `include_optional=true`. The response includes `secrets`, `bundle_secrets`, and a summary of strategies and unresolved keys.

## Declare a key

Put a JSON array in `scenarios/<name>/.vrooli/deployment-secrets.json`. Shared resources use `resources/<name>/deployment-secrets.json` beside `resource.json`. For example, a scenario that prompts for an integration key on desktop and delegates it in the cloud can declare the following.

```json
[
  {
    "secret_key": "EXAMPLE_API_KEY",
    "secret_type": "api_key",
    "classification": "integration",
    "required": true,
    "tiers": {
      "tier-2-desktop": {
        "handling_strategy": "prompt",
        "prompt": {"label": "Example API key"}
      },
      "tier-4-saas": {"handling_strategy": "delegate"}
    }
  }
]
```

Use `strip` to omit a key or `generate` with a generator template to create it per installation. Plans contain metadata only. Keep values, tokens and private material out of these files. Identity comes from matching the key to a credential descriptor's `env` field, checking the resource before the scenario. Credential storage and use remain with the credential authority.

## Migrated declarations

The original 12 strategy rows cover PostgreSQL, Vault and external edge DNS. Their resource owners carry the shared rules. Integrations without an installed resource manifest have declarations under Deployment Manager’s `.vrooli/external-resources/`. Newly installed resources take precedence. No scenario-specific overrides were present at migration. Existing PostgreSQL records, including past campaigns and generated manifests, remain in place for historical access. The planner reads only repository declarations.
