# Security

- Binds `127.0.0.1` only.
- No authentication because it is a local operator console.
- Accepts a closed action vocabulary; no generic command execution.
- Request values become argv elements, never shell text.
- Sets `X-Content-Type-Options`, `X-Frame-Options`, `X-XSS-Protection`, and HSTS.
- Returns command diagnostics but never model weights or credentials.
- Does not write serving policy, route traffic, or start a GPU job.

Threat model: a local user who can reach loopback can trigger the same supported
commands they could run in a shell. The studio adds no new authority.
