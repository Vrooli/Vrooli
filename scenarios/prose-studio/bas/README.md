# Read-only browser cases

The [registry](registry.json) lists observer workflows under [cases/experience-spec](cases/experience-spec/). Each case enters a known path and waits for a visible control from the [selector registry](../ui/src/consts/selectors.ts). The Library case covers Needs review and both search scopes. Intake covers a regular piece, a quick note and file import. The classic writing workspace, Writing tools and both settings pages have distinct selectors.

The cases never type into a draft, select a file, submit a form, pair a machine or start a run. Project and manuscript cases check the retry controls on unavailable links. Opening a real chapter requires a saved record. The [experience browser check](../experience/README.md) creates a disposable project to verify those addresses separately.

After changing selectors or cases, rebuild the generated files and check the catalog from this directory’s parent.

```sh
(cd ui && pnpm selector:manifest)
test-genie registry build
workflow-health validate scenario prose-studio --json
```

Catalog validation checks workflow definitions. Confirm the execution count before treating a report as browser evidence.
