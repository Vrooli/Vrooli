# Quickstart

1. Install the resource CLI:

   ```bash
   vrooli resource install model-forge
   ```

2. Start the scenario:

   ```bash
   vrooli scenario start model-studio
   ```

3. Read the report:

   ```bash
   model-studio report
   model-studio health
   ```

4. Compare and promote:

   ```bash
   model-studio action experiments/compare --data '{"id":"exp-workflow-1"}'
   model-studio action experiments/promote --data '{"id":"exp-workflow-1"}'
   ```

5. Materialize a promoted adapter:

   ```bash
   model-studio action adapters/materialize      --data '{"id":"job-lora","target":"ollama","base_model":"qwen3:1.7b"}'
   ```

If `health` reports `degraded`, the forge binary is not on `PATH`. Set
`MODEL_FORGE_BIN` in the scenario environment or install the resource.
