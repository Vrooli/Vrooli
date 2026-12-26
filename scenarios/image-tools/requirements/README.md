# Requirements and evidence

[Product requirements](../PRD.md) define the outcomes. [The registry](index.json) links each outcome to a module. A requirement keeps its ID when its implementation moves. `prd_ref` identifies the parent target. A test reference points at executable test source. Refer to [Testing](../docs/internal/TESTING.md) for the command and prerequisites of a tagged or hardware-dependent test.

A complete requirement has an implementation and a check. A Test Genie run and its date establish whether a check passed on a particular build. Planned or expired manual checks carry no current assurance. Do not update hardware timestamps after a simulated run.

For new behavior, write a failing check, update the target and point a validation record at the test. Run `make requirements-check` to catch disconnected outcomes, missing files and obsolete browser workflows.

Each operational target in the PRD has at least one requirement. Check off a target only when all its linked requirements are complete. The local check rejects a checked target with open work. Test Genie auto-sync updates evidence after a qualifying run. Attended tests need a current human attestation. Keep historical hardware observations separate from the current verdict. When an attended check needs renewal, mark the manual validation planned and reopen its requirement and target. Leaving the validation implemented causes sync to close the requirement again.

Query the browser checks from the scenario root with `python3 scripts/browser_suite.py --list`. Run an affected set with `python3 scripts/browser_suite.py IMG-P0-021 IMG-P0-023`. A shared journey runs once and reports both requirements. Only implemented browser tests linked from this registry enter `make browser-suite`. See the [browser prerequisites](../docs/internal/TESTING.md#browser-evidence).
