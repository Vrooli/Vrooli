# Cross-owner seams

- API Library → PostgreSQL: all connection pools are opened through `api-core/database`; query ownership should move into repository packages over time.
- API Library → Qdrant/Ollama: optional embedding services; keyword discovery remains available without them.
- API Library → Integration Hub: catalog metadata is discoverable here; credentials, connection lifecycle, and provider health checks are owned there.
- API Library → external sources: adapters fetch untrusted public records and preserve source attribution, revision, and trust state.
