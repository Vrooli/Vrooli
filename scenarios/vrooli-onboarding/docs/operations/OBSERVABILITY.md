# Observing a setup or change

From the scenario directory, use `make logs` for lifecycle logs. Use the same
library that supplies the screens to check what happened.

| Question | Read-only check |
|---|---|
| What does this computer still need? | `vrooli-onboarding setup show --json` |
| Which apps need attention? | `vrooli-onboarding library overview --json` |
| Which shared parts are awake? | `vrooli-onboarding library parts --json` |
| What changed, and did it finish? | `vrooli-onboarding library changes` and `vrooli-onboarding library change <id> --json` |

Home and Your apps count only running apps as **On** and sleeping apps as
**Asleep**. **All** also includes apps that are starting, stopped or having
trouble. Compare counts for the same computer, revision and set of rooms.
The full catalog can also include helpers and apps available to add.

When a shared part fails a health check, its process can still be running.
Home distinguishes a failed check from a stopped process. The number of
apps that depend on the part shows the possible impact. Open **Shared parts**
for the underlying check and its observation time. Check for active work
before restarting a service that several apps use.

When the connection drops during a change, look up its ID before submitting
another plan. The worker can finish while a screen is disconnected. A page
that opens offline contains only the interface. It cannot confirm the state
of a computer until the API answers.

Keep an incident record with the target, time, change ID, failing step and
reported reason. Omit key values, recovery sheets, passphrases and session
tokens. Use only credential names and status in logs.
