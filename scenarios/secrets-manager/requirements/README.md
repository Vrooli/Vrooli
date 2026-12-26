# Requirements and evidence

The [registry](index.json) imports [operational checks](01-operational-targets/module.json) and [vault and agent workflows](02-vault-and-agents/module.json). Each requirement links a [product outcome](../PRD.md) to behavioral tests in the scenario. Use the stable ID when adding test evidence.

## Updating a requirement

1. Identify what a person or worker should observe. Define at least one failure the test must catch.
2. Update the operational target and the imported module together. Use a focused test reference relative to the scenario root. Put a tag such as `// [REQ:SEC-CUSTODY-001]` immediately above each test that checks the claim. Remove the tag and update the reference when a check moves.
3. Run the test with a synthetic fixture. Where the result crosses boundaries, verify the full sequence including refusal or revocation.
4. Run `make test`. Test Genie owns execution and evidence refresh. Preserve the run ID and distinguish automated checks from the operating-system, browser and real-device trials in [outstanding validation](../docs/internal/PROBLEMS.md).

Test Genie auto-sync uses full-coverage runs to refresh requirement status and PRD checkboxes. A focused run checks only the selected phases.

A linked test means that a check exists. A passing run applies only to its environment and inputs. Never mark an external field trial complete from a mocked dependency or simulated viewport.

## Checkup regression coverage

`TestCheckupPasswordAgeSurvivesEditsAndMigration` verifies that an old password remains flagged after renaming the login and editing notes. Replacing the password clears the finding. The database cases exercise upgrades and reopen the manager between changes. PostgreSQL uses an isolated schema when `TEST_DATABASE_URL` is available. See [password age on upgrade](../docs/concepts/DATA.md#migrations-and-compatibility) for how existing vaults are handled.
