---
name: vega-snapshot
description: Read current CPU, memory, disk and GPU usage on this computer through a running local Vega instance. Use this for a quick check when the computer feels slow.
license: CC-BY-4.0
---

## Check this computer

Call `vega-snapshot` with an empty object. Identify which readings were
available, their observation times and the highest measured load. A missing
or stale reading cannot show that a resource is idle. A single sample cannot
identify a cause or guarantee room for a job.

If more detail is needed, ask the user to inspect Workloads or History in
Vega. This tool cannot access process names, change settings or run jobs.
For setup errors, check the local Vega API port in the host configuration.
Never ask for a token or for private logs in chat.
