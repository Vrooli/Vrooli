# Download channel head

A deployment principal can read the current head with
`GET /api/v1/admin/download-channels/head?app_key=desktop&variant_key=stable`.
The server selects the bundle. A missing head returns HTTP 404.

The response data includes the following fields alongside the channel identity,
offer gates and update time.

```json
{
  "revision": 7,
  "artifact_ids": {"windows": 42, "linux": 51},
  "artifact_versions": {"windows": "1.2.0", "linux": "1.2.1"}
}
```

The catalog reads the revision, IDs and versions in one database snapshot.
Each version belongs to the exact artifact ID, bundle, app and platform in
that head. A newer upload has no effect until promotion. Missing or mismatched
artifacts and blank versions leave the platform out of `artifact_versions`.
An empty map means all versions are unknown. Consumers should display unknown
versions as such and preserve platform differences. Use `revision` for guarded
mutations even when the release versions match.
