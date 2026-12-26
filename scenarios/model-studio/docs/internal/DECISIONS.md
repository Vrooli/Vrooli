# Decisions

- **Thin scenario, not a second resource.** The studio owns UX, not model state.
- **Subprocess seam.** The resource CLI is the contract; no internal imports.
- **Closed action vocabulary.** Unknown actions are refused before execution.
- **No shell.** Arguments are an argv slice; request data never becomes shell text.
- **Loopback only.** The dashboard is a local operator surface.
- **No database.** The resource's durable state is the source of truth.
- **No inline training.** GPU jobs remain `resource-model-forge jobs run`.
- **No routing.** AI Gateway remains the only routing boundary.
