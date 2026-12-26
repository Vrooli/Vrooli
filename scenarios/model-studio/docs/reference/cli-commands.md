# CLI

```text
model-studio url
model-studio health
model-studio actions
model-studio report [--json]
model-studio drilldown EXP [--json]
model-studio watch JOB [--json]
model-studio action NAME [--data JSON] [--json]
```

Examples:

```bash
model-studio report
model-studio action experiments/compare --data '{"id":"exp-1"}'
model-studio action adapters/materialize   --data '{"id":"job-lora","target":"ollama","base_model":"qwen3:1.7b"}'
```

The CLI uses `MODEL_STUDIO_API_URL` first, then `API_PORT`, then the typed
`vrooli scenario port model-studio API_PORT --json` result, then
`http://127.0.0.1:17555`.
