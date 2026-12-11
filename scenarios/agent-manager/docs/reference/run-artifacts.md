# Run Artifacts

An active Agent Manager run can register a bounded output file for exact-run
verification:

```sh
agent-manager run artifact ./result.json --type validation --json
```

The command reads the file bytes and sends them with a safe filename and one of
the supported types: `log`, `validation`, `summary`, or `other`. Files are
limited to 64 MiB. Names are plain ASCII filenames up to 128 characters; path
separators, whitespace, and control characters are rejected. The default name
is the input path's basename.

The API requires a currently valid ordinary run identity, a verified agent
principal whose subject matches that identity's run ID, matching verified
request provenance, and an active owner run read. Storage always uses the run
ID in verified claims; the request has no run ID field. Human, anonymous,
invalid, expired, revoked, and non-active run callers cannot register artifacts.
This self-run operation requires no additional scope or operation grant.

The response contains only the canonical artifact UUID, SHA-256 digest, and
stored byte size. The API does not return the file bytes, filename, metadata,
or storage path. A verifier can use the returned UUID and digest with the
`VerifyRunArtifacts` API operation for a specific run.
