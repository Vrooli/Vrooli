# Look up a deployment

| Question | Command |
|---|---|
| Is the API available? | `deployment-manager status` |
| Which profiles exist? | `deployment-manager profiles list` |
| What changed in this profile? | `deployment-manager profiles versions "$PROFILE_ID"` |
| Which target checks ran? | `deployment-manager evidence list "$PROFILE_ID" "$COMMIT"` |
| What happened during release? | `deployment-manager releases dossier "$RELEASE_ID"` |
| What is the last known health? | `deployment-manager releases health "$RELEASE_ID"` |

Check the recorded time, target and artifact before interpreting a result. Missing evidence leaves the outcome unknown.
