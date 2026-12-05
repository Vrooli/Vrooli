# Integrations

- **resource-model-forge**: the only mutation and read dependency.
- **AI Gateway**: routing owner; the studio never adds or reorders candidates.
- **Ollama / llama.cpp / vLLM**: adapter recipe targets; the studio writes a
  command but does not run or restart them.
- **image-tools**: image adapter owner; text adapter materialization is separate.
- **Capacity**: training admission owner; the studio only displays jobs.

Integration is by CLI argv and JSON. There is no shared in-process state.
