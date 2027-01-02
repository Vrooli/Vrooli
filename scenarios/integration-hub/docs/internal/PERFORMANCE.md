# Performance

MCP public checks are concurrency bounded (two in the Web Console batch, up to the Hub’s local per-owner limits). Provider checks and bound searches use fixed request deadlines and bounded response sizes. Status reads use cached/local evidence and do not contact providers.

Track API response latency, timeout rate, provider-check duration, MCP protocol-check duration, and receipt storage errors. Never trade safety boundaries or freshness semantics for cache reuse across owners. Establish production latency and load thresholds before deployment; current pilot has no validated service-level objectives.
