# Provider Effect Gate

`provider-effect-gate` defines the closed-by-default policy used before
provider integrations perform effects. Consumers request an effect and the
gate permits it only when the policy explicitly allows that provider/action
pair.

This is a standard-library-only Go module. Run its package checks with:

```bash
go test ./...
```
