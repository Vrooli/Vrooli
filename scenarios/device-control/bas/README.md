# Device Control browser cases

Test Genie reads the scenario’s `bas/` case folder. The [registry](registry.json) is generated from the case files. Run `test-genie registry build` from the scenario root after a case change. Update the [selector definitions](../ui/src/consts/selectors.ts) and run `pnpm selector:manifest` in `ui` when adding a binding.

## Scope

- [Experience cases](cases/experience-spec/) open each primary route and Settings directly. Use an authorized Studio for the Library, Runs, Schedules and Settings checks. A Devices or Live link can also display the visitor welcome. The gallery at `/example` accepts keyboard and touch input without a workspace.
- [Operator cases](cases/02-operator/) exercise inventory, initial browser setup, an Android connection check, program review, Runs and active session review. A populated Devices case needs an authorized inventory with at least one item. First connection needs an authorized empty inventory. Run the Android check on an isolated test host.
- [Performance traces](flows/) and [interaction helpers](actions/) support targeted measurement independently of functional cases.

The program review case ends before dispatch. Session history ends before stopping a particular target. Targeted UI tests cover cancellation, confirmation and failed actions with controlled responses. Exercise real execution and repair on a disposable local form, following [Record, repair and retest](../experience/journeys/record-repair-and-retest.json). Check the receiving form’s submission count as well as the rendered receipt.

Use Studio directly for owner interactions. Keep account material, pairing codes and granted session details out of case files and evidence.
