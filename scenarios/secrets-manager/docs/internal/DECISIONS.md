# Design decisions

| Decision | Reason | Evidence |
|---|---|---|
| Separate project credentials and personal items | An existing project binding must survive changes to the personal vault | `api/project_credentials_test.go` |
| One request for a job | A person can see all the destinations before deciding. A changed request needs a new decision. | [Jobs](../operations/JOBS.md) |
| Keep the count and emergency stop available under lock | The owner can interrupt work without disclosing names | `api/access_control_test.go` |
| Give Open mode one policy switch | Test agents can exercise the same product paths without identity setup. Failed writes cannot silently activate it. | `api/authorization_policy.go` |
| Reserve key spending before dispatch | Competing calls must see the same remaining balance | `api/key_limits_test.go` |
| Keep deployment plans and source findings with their consumers | Vault access is unnecessary for deciding packaging or examining source | [Integrations](../concepts/INTEGRATIONS.md) |

Keep the private account and host integration boundaries visible during changes. Read the [security notes](SECURITY.md) before expanding either.
