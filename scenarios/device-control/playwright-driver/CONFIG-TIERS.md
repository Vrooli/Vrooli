# Tune the managed browser

Start [Device Control](../docs/QUICKSTART.md) normally. The API starts one private driver, assigns the browser executable and sandbox helper, and sets up authenticated callbacks. The lifecycle assigns the listening ports. Use the API or Studio for client connections.

## Choosing a setting

| Symptom | What to check |
|---|---|
| Queued sessions | `MAX_SESSIONS` defaults to 10. Check browser memory and CPU under concurrent load before raising it. |
| A step runs for too long | Prefer a deadline on that step. `EXECUTION_DEFAULT_TIMEOUT_MS` defaults to 30,000. Navigation, waits and assertions have their own limits. |
| An unattended session disappears | Check its owner and retention policy first. `SESSION_IDLE_TIMEOUT_MS` controls idle driver sessions. It does not extend a permission or a personal share. |
| The live view stutters | Compare the frame age, delivery rate and transport in Stream health. Managed Chromium starts with a screencast and can fall back to polling. A personal Chrome tab uses a separately authorized capture path. |
| Missing metrics | The supervisor maps `PLAYWRIGHT_DRIVER_METRICS_PORT` to `METRICS_PORT`. Check `METRICS_ENABLED` and the lifecycle allocation. Keep this listener private. |

## Where changes belong

The [typed reader](src/config.ts) defines ranges, defaults and diagnostic visibility together. Essential settings cover ordinary operation. Advanced settings tune workload limits. Internal settings include launch arguments, protocol timing and test controls. Keep private input out of summaries and logs.

The [supervisor](../api/browser/sidecar/supervisor/process.go) owns the child environment. Configure [evidence storage, cleanup and online access](../docs/reference/configuration.md#browser-evidence-and-execution) at the scenario boundary. To qualify a capture change, [run the browser journey](README.md#run-targeted-checks) with the same viewport and content before and after.
