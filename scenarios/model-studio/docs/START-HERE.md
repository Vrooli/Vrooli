# Start here

Model Studio shows the transformation plane and delegates safe controls to
`resource-model-forge`.

```bash
vrooli resource install model-forge
vrooli scenario start model-studio
model-studio report
model-studio watch job-lora
model-studio drilldown exp-workflow-1
```

Open the API root for the dashboard. The control plane assigns `API_PORT`.

Read next:

- [QUICKSTART.md](QUICKSTART.md)
- [ARCHITECTURE.md](concepts/ARCHITECTURE.md)
- [API endpoints](reference/api-endpoints.md)
- [Troubleshooting](guides/troubleshooting.md)

The studio never trains inline. Use `resource-model-forge jobs run` for training
and the serving owner for apply/restart.
