# Architecture

The API exposes catalog and research operations. The CLI and Web Console call that API. Discovery adapters normalize local connectors, MCP registries, scholarly indexes, community API directories, and APIs.guru OpenAPI snapshots into attributed catalog records. PostgreSQL owns durable catalog records; optional Qdrant and model services support semantic discovery.

Integration Hub owns live credentials, provider connection state, and health checks. API Library stores no provider secret and does not promote a listing into a connection.
