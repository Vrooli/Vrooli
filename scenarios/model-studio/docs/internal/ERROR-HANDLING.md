# Error handling

| Status | Meaning |
|---|---|
| 400 | Unknown action, missing field, or malformed JSON body |
| 502 | The forge command failed; the response carries command/stdout/stderr/error |
| 404 | Unknown route or asset |
| 200 | Success, including a health response that reports a degraded dependency |

The API never substitutes a default model or silently retries a mutation. A
failed action is returned with the exact command so the operator can reproduce
it.
