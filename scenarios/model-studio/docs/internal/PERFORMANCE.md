# Performance

- The report is a bounded projection from the resource; the studio does not
  scan model weights.
- Reads time out after 90 seconds in the forge client.
- Actions use the same timeout and return the command diagnostics.
- The dashboard refreshes on demand and every 60 seconds.
- No background job is started by a page load.

If the report grows large, the next step is pagination in the resource's studio
projection, not a second cache in this scenario.
