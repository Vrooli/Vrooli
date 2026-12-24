# Device Control performance

## Budgets

Start the timer at the action the operator takes. Stop it when the expected change appears. An HTTP acknowledgement, a decoded frame and the paint the person sees are different measurements.

| Local target | Goal | Failure signal |
| --- | --- | --- |
| Open an already running stream | First complete frame under one second at p95 | A connection without a usable picture |
| Interactive action | Changed pixels within 150 ms at p95 | Input queues behind capture, encoding or a slow spectator |
| Viewer reconnect | Return after eight hours with the same authorized workspace | Repeated navigation, lost state, duplicate tabs or a stale grant |
| Correctness | Zero duplicate effects or cross-session grants | Stop release qualification even when timing passes |

For a fresh installation, measure extraction, helper launch, startup checks, renderer, first browser creation and first interactive session separately. Never disable the browser sandbox to meet these budgets.

## Current Measurements

Local engineering samples from 17 December 2026. The samples have different observation points. Do not combine them into a single latency claim.

| Path | Observations | Scope |
| --- | --- | --- |
| [Browser receipt and stream](../../api/acceptance/surface_test.go) | First frame 25.9 ms. POST p95 3.6 ms. Decoded median 33.1 ms, p95 39.2 ms. | 40 sequential clicks with a second viewer stalled. Includes JPEG decode, excludes monitor scanout. |
| Studio in Chromium | Button release to changed canvas pixels median 41.6 ms, p90 43.5 ms | Ten local clicks. The test observed canvas changes independently of cursor feedback. |
| Paced field entry | First visible frame during a 1,043 ms edit arrived 53 ms after dispatch. Six distinct changes appeared on video. | A 25 fps capture of the real Studio viewer. The same one-second task previously showed a single change at the end. |
| [Takeover during entry](../../playwright-driver/tests/integration/interruptible-input.test.ts) | Operator requested control at 397 ms and acquired it 7 ms later. Studio displayed **Release** after 158 ms. | One local Chrome run. The old turn made zero additional edits over 3.18 s. Grant latency was 2,748 ms when frames and agent commands used one queue. |
| Parallel benchmark workers | 4 reaction-time arms over managed browser: 7,517.5 ms with `workers=1` vs 1,921.3 ms with `workers=4` (3.9×). | Local host, four identical frame-loop arms, one trial each, per-worker isolated browser session. Live experiment record `environment.workers=1|4`. |
| Offline frame replay | `green-target` over a 22-frame reaction-time trace: 2.77 ms mean, 4.03 ms p95 per 800×600 JPEG decode + classify. `brown-mole` over a 29-frame whack-a-mole trace: 2.42 ms mean, 2.97 ms p95. | Local host, CPU only, no browser/device/model call; trace stored from live managed-browser trials. Labels are fixture logical states at capture time, so agreement includes render-latency disagreement (green-target 0.77, brown-mole 0.72). |
| Offline state replay | `heuristic-2048` over a 12-state 2048 trace: 4.96 ms mean, 6.49 ms p95 per decision; 12/12 action agreement. | Local host, CPU only, no browser/device/model call; trace stored from a live `max_moves=12` scripted-browser trial. |
| Offline model state replay | `mistral-nemo:12b-instruct-q4km` over a 3-state 2048 trace: 12.6 s mean / 36.9 s p95 with one cold load (guided, history=1, 353/18 tokens); warm direct/history=0 replay 271 ms mean / 283 ms p95 (286/18 tokens). | Local Ollama endpoint, no browser/device call; decision agreement is open-loop against recorded scripted actions (1/3). |
| Offline vision model replay | `qwen3-vl:4b` over a 10-frame reaction-time trace: 955 ms mean / 1,030 ms p95 (API, 12,321/66 tokens); warm CLI direct 843 ms mean / 889 ms p95 (12,020/84 tokens); 10/10 accuracy. | Local Ollama endpoint, no browser/device call; JPEG frames from a live managed-browser trace. A 24-token cap produced 10 honest model errors before JSON; 256 tokens succeeded. |
| Offline graph replay | Heuristic 2048 graph over a 4-state trace: 6.41 ms mean / 7.39 ms p95 (API), 5.74 ms mean (CLI); 4/4 action agreement, 4 ticks, 5 nodes, zero errors. | Local host, CPU only, no browser/device call; replay executor captures actions without input; per-node telemetry identical in shape to live graph trials. |
| Android screen transitions | Direct `device screen sleep` verified in 3.0–4.8 s across samples (`on` -> `off`), wake in 2.9 s; session `screen`/`sleep` action passed in 3.2 s and `wake` in ~3.0 s. Screen verification now uses 2 narrow ADB probes (`dumpsys power` + `dumpsys window`) instead of the ~13-probe full `ReadState`, and treats Dozing as off immediately instead of waiting ~8.4 s for `Display Power` to flip. | Live wireless Moto G7 (Android 10) on restarted API; includes CLI/HTTP/lease/audit/evidence overhead. Physical panel output still requires independent confirmation. |
| Held-out router evaluation | `benchmark evaluate-router --task-set simulated-context-holdout-v1 --benchmark 2048` over 2 training / 2 holdout experiments and 2 held-out tasks | 19 ms end-to-end CLI+HTTP+persistence; 4 policies evaluated; live `2048` simulated configs (`max_moves=40` metric 32 vs `max_moves=120` metric 128): global/exact/nearest/oracle gap 0, rules-selected smaller config mean gap 96 (relative 0.75), oracle gap 0 |
| Runtime policy route | `benchmark route-policy 2048 --task-set simulated-context-holdout-v1 --policy context-nearest --context platform=linux --context app=chromium` | 0.08 s CLI+HTTP (0.02 s warm for global/rules), routed `sim-large` (`simulated-policy:640ba6909925`, training median 128 tile, 2 trials); rules-selected `sim-small` median 32; impossible kind constraint returned `routed:false` |
| Learned router evaluation | Default `evaluate-router --task-set simulated-context-holdout-v1 --benchmark 2048` (6 policies incl. `context-tree`/`context-linucb`) | 0.08 s CLI+HTTP+persistence over 2 training/2 holdout experiments, 2 tasks; tree root leaf depth 0 selecting held-out winner (gap 0), LinUCB 4 feature pairs gap 0; `route-policy` tree/LinUCB 0.02 s each with fitted model returned |
| Online router feedback | `benchmark route-policy` 0.02 s; `benchmark route-feedback` 0.02 s/outcome; `benchmark router-state` 0.02 s over 10 outcomes | Live restarted scenario: rules-small decision selected `sim-small`; five bad outcomes (metric 32) produced gap 96 / relative 0.75 / reward 0.25 / regret 0.75, five good outcomes (metric 128) produced gap 0 / reward 1 / regret 0; state reported mean regret 0.375, cumulative regret 3.75, recent regret 0, previous regret 0.75, regret drift -0.75, drift `improving`; live LinUCB feedback returned a refitted model version 1 with 2 samples in 0.02 s |
| Graph-topology optimization | `benchmark optimize --space graph-guard-live-warm.json --benchmark 2048` (2 nested-path candidates, `max_moves=2`) | Live restarted scenario over managed browser + local `mistral-nemo:12b-instruct-q4km`: both arms metric 4; guard `true` skipped `policy.ollama` on 2 ticks (0 calls/tokens, 159 ms); guard `false` executed it twice (2 calls, 201 input / 12 output tokens, 654 ms); winner `cascade-001`; earlier cold-model arm timed out at 60 s and was rerun warm |
| Studio `/benchmarks` live browser qualification | Headless Chrome against live Studio; UI proxy headers; route-decision run | Same-origin playground iframe loaded (`reaction-time`) with zero console/page errors; API/UI header shows `X-Frame-Options: SAMEORIGIN` and `frame-ancestors 'self'`; Run selected config completed experiment `606d7766...` with feedback `49204609` reward 1/regret 0. |
| Live graph runtime rules probe | Live Moto G7 `android-open-settings` experiment `de6cce56-f32e-45dc-9078-94e1cb6f4890`, route decision `4866436d-f98f-4536-9170-6c0dc99f631b`, route-bound session run | Graph rule topology passed in 5,000 ms with one tick (53 µs graph time; world/plan/verify each 1 execution), `direct_route_steps=0`, `graph_used_gateway=false`; route-bound session run passed in 4,148 ms and captured feedback `a7fcf280-...` reward 1/regret 0. |
| Detached local VLM abrupt API-restart reattach | Local VLM start (`context_size=4096`, `min_free_gpu_mib=3400`), SIGKILL API pid 368202, scenario stop/start, local-vlm status, direct `/v1/chat/completions`, stop | Supervisor pid 545946 and llama-server pid 545999 plus claim `clm-25e8f4ffee0d973cf602d44bfc99b0c1` (3.32 GiB granted / 4.01 GiB observed) survived abrupt API death; restarted API reattached same pids/claim/context_size 4096; chat completion returned `OK`; stop removed processes/claim/state and restored 4,501 MiB free GPU. |
| Live graph visual grounding (`detector.visual`) | Live Moto G7 session `28034dfb-971b-4d50-b0f7-008171c58723`, run `999c62bc-e352-4101-8f10-2ec83a3432b6` (supersedes earlier `ff069829...` qualification), image-only 8-node graph, `expect_foreground_package=com.android.settings` | Passed in 29.69 s, `goal_verified=true`, 1 action attempt/completion, 2 planner calls/ticks, `inference_calls=1`; `detector.visual` executed once with `calls=1` in 20.0 s (`qwen3.5:4b`, provider `ollama`, 1 provider call, 759 input / 44 output tokens, outcome `selected`, 19.998 s latency, `graph_used_gateway=true`). |
| Live graph OCR/typing with focused text bridge | Live Moto G7 Chrome local test page, session `9d0c5a70-a17c-46ec-9d6f-561342c3ce27`, run `804fcb24-61a1-46ab-a760-b0040bc152aa`, image-only 8-node graph (`observer.world/policy.rules/observer.frame/observer.ocr/policy.text/bridge.plan/select.first/verifier.action`) | Passed in 10.35 s, `goal_verified=true`, 2 action attempts/completions (normalized focus tap, then text), 3 planner calls/ticks, 2 OCR executions (192.9 ms total), 0 inference calls, 0 node errors; resulting input screenshot OCR read `HELLO`. |
| Local host-desktop live graph (D-138) | Local signed desktop helper (default consent disabled), session `0a3c7ab1-a127-454b-b27b-1c3e1f2ed28d`, graph `observer.frame → policy.rules ArrowUp → verifier.action` | Passed in 4,407 ms, `goal_verified=true`, 1 action attempt/completion, 2 planner calls, 0 inference calls; no Agent Manager run/turn/share prompt required; surface returned `driver=idle` after run and no live lease remained. |
| Approved signed desktop live graph (D-137) | Private Xvfb display with real signed helper + reviewed `DesktopAgentTurn`; graph `observer.frame` → `policy.rules` normalized tap → `verifier.action` | Passed in **37 ms**, `goal_verified=true`, 1 action attempt/completion, 2 planner calls, 0 inference calls; `xdotool` confirmed pointer at `X=320 Y=240`. No-turn and foreign-run authorizer denial fail closed. |
| Live managed-browser semantic graph (D-136) | Managed browser target `a9e1ede6-c4c3-4a87-8448-39c84402a23f`, session `fc2c191d-0253-4254-a7d5-2b25333fd3ea`, semantic-only graph (`observer.world/policy.rules/observer.semantics/policy.semantic/select.first/verifier.action`) | Passed in 114 ms, `goal_verified=true`, 1 action attempt/completion via `@bas-ref:` accessibility activation, 2 planner calls, 0 inference calls/errors; semantics observation exposed 1 actionable button; frame OCR after action read `Done`/`ACTIVATED`. After API restart + page reload run `7fbe2d22-98c3-4157-a708-8f7d4cdafa30` passed in 118 ms with the same result. |
| Live managed-browser graph session (D-135) | Local managed browser target `a9e1ede6-c4c3-4a87-8448-39c84402a23f` (800x600 page), session `00ed2397-5f4d-42f7-a82c-0d868d6df951`, image-only 8-node graph (`observer.world/policy.rules/observer.frame/observer.ocr/policy.text/bridge.plan/select.first/verifier.action`) | Passed in 335 ms, `goal_verified=true`, 2 action attempts/completions (focus tap then text), 3 planner ticks, 2 OCR executions (177.1 ms total), 0 inference calls/errors; frame OCR of the input read `HELLO`. After API restart/resume the same session reopened the target at its saved URL and passed run `af9239d4-cdd3-44f0-8f0d-32c7280c3682` in 400 ms with the same two actions. |
| Live frame graph session (pixel bridge) | Live Moto G7 `agent-session run` with `observation-preference=image-only`, 8-node graph (`observer.world`, `policy.rules`, `observer.frame`, `detector.blob`, `policy.reactive`, `bridge.plan`, `select.first`, `verifier.action`), expect foreground `com.android.settings` | Run `5e458dd5-a2f1-479d-ab5c-218318936479` passed with `goal_verified=true`, 1 action attempt/completion, 1 planner call, 0 inference calls, 11,356 ms; detector found the Settings icon and bridge emitted a normalized tap; device foreground confirmed Settings before returning home. |
| Local VLM supervised live start/stop under contention | Restarted scenario, `benchmark local-vlm start --context-size 4096 --min-free-mib 3400`, direct `/v1/chat/completions`, API status, stop | Healthy local CUDA llama-server pid 4185989 / supervisor 4185861 with claim `clm-af6e85fe17a779bdfbdd6df7c3556d54` (3.32 GiB granted / 4.01 GiB observed); chat completion returned `OK`; clean stop removed processes/claim/state and restored 4,577 MiB physical free GPU. |
| Route runtime planner limits + live navigation probe | Live Moto G7 `android-open-settings` experiment `0aa575df-73aa-42e9-a16b-855e8d1e1705`, route decision `a9861344-a9e6-4453-ad52-9353b3bcd50e`, route-bound session run; headless Chrome Studio `/benchmarks` | Experiment passed in 4,598 ms with `planner_timeout_ms=12000`, `planner_max_output_tokens=128`, `navigation_memory=disabled` in evidence; route-bound run applied all fields and captured feedback `b4f1ba15-...` reward 1/regret 0 (4,462 ms); Studio showed Planner limits and zero console/page errors. |
| Studio live cancellation + multi-arm polling | Headless Chrome on live Studio while a 2-arm reaction-time experiment ran (400 max trials) | Running row updated from 5 to 6 trials per arm via 1 s polling; clicked **Cancel experiment**; row switched to `cancelled` with no console/page errors; API marked both arms `context_cancelled`. |
| Live Android settings expansion | 11 direct `agent-session` tasks on Moto G7, 1 trial each; experiment `671d479e-ace1-4bdc-803f-327c72b86ce1` | All 11 passed with top-bar page-title proof (`goal_verified=true`): Settings 10,173 ms (lease contention), Wi‑Fi 5,222 ms, Display 3,553 ms, Accessibility 6,058 ms, Sound 3,939 ms, Battery 3,432 ms, Storage 3,882 ms, App info 3,595 ms, Security 6,349 ms, Location 3,485 ms, About phone 3,495 ms. |
| Live Android settings benchmarks | Four `agent-session` tasks on Moto G7, direct plan, semantic-only, 1 trial each; experiment `475db0ed-1a27-4253-82e2-7ad94aed868e` | Settings 3,908 ms; Wi‑Fi 5,002 ms (2 semantic observations); Display 6,477 ms (long unrelated label clipped); Accessibility 4,853 ms; all terminal assertions independently verified, 1 direct action each. |
| Local VLM detached supervisor / API-restart reattach | Detached helper-process lifecycle tests (`-race`); socket-fallback test; live restarted scenario | Fresh manager reattached to the surviving supervisor/claim after simulated API restart and released once on stop; socket-loss stop killed supervisor+child; live API-binary supervisor mode denied under contention with no leftover state/socket/claim/process. |
| Local VLM capacity arbitration | Live `benchmark local-vlm start` under contention; `vrooli capacity list`; benchmark/control/handler/CLI tests | Start denied before spawn with shared ledger verdict (needs 4.49 GiB, 3.66 GiB free), zero local-vlm claims and no port-11555 process left; fake-arbiter tests prove hold/reuse/release/failure cleanup. |
| Live device benchmark + telemetry feedback | `android-open-settings` × `agent-session` on Moto G7; `benchmark route-run`; route-bound agent session without `--route-metric` | Trial passed in 4,471 ms (action 2,418 ms, verification 139 ms); route-run passed in 4,559 ms; route-bound verified session auto-derived `wall_ms=4753` and recorded reward 1 / regret 0 (model v3). Tests: API benchmark/control/handler suites, CLI tests, UI BenchmarksPage tests/lint/build. |
| Route runtime mapping | `go test ./internal/routecapture ./internal/benchmarks ./internal/control ./handlers/control`; CLI `go test ./...`; `pnpm test`; live `agent-session run --route-decision` | All API/CLI packages pass (last run: 30.6 s benchmarks, 66.4 s control, 3.4 s handlers); full UI suite 62 files / 445 tests pass; affected files ESLint, selector/strings checks and production build (4.75 s) pass. Live fail-closed route rejection returned `route_runtime_not_applicable` before run creation; no timing claim. |
| Studio routing visibility | `pnpm test`; `pnpm exec eslint src/pages/BenchmarksPage.tsx src/api/benchmarks.ts src/pages/BenchmarksPage.test.tsx`; `pnpm build`; live curl `/benchmarks` | 4 page tests pass; full UI suite 62 files / 445 tests pass; affected files lint clean; selector/strings checks pass; Vite production build completed in 4.95 s; served `dist-live` asset contains routing controls and `/benchmarks` returns HTTP 200. |
| Route-bound benchmark execution | `benchmark route-run <decision-id> --max-trials 1 --seed 7 --route-note "route-run live verification" --no-watch`; `benchmark get <exp>`; `benchmark router-feedback <id>` / `router-state` | Live restarted build: decision `ad01dc28-2a2c-474b-a441-3b511204a116` selected `sim-small` (`simulated-policy`, `max_moves=40`); experiment `dc31d54d-8705-4833-988e-028e5b75b961` completed one trial with median metric 64 and auto-captured feedback `84a116bb-1624-4e2f-8ae7-89e79cea5f89` (`source=benchmark-experiment`, wall 247 ms, actions 40, reward 0.5, regret 0.5, model version 2); router-state: 2 observations/successes, cumulative regret 1, mean reward/regret 0.5, model version 2; missing decision failed before creating an experiment. |
| Automatic route outcome capture | `benchmark route-policy 2048 --policy context-linucb --context platform=linux --context app=chromium --json`; `flow run --device android-6affcac615a281a2 --route-decision <id> --route-metric 64`; `benchmark router-feedback <id>` / `router-state` | Live restarted build: route decision `b25167a5-e255-4970-84c3-6b57ae2bd185`; one-step DPAD flow passed and auto-captured feedback `5d3c011d-f1f0-4dab-9e8f-c8f3c2a6a350` (source flow, run `7050b01a-22f9-4c50-a9a0-4c21db78f7e6`, metric 64, wall 3,099 ms, actions 1, reward 0.5, regret 0.5, model version 1); router-state: 1 observation/success, cumulative regret 0.5, mean reward 0.5, model version 1. Missing decision failed with `route_decision_not_found` before device execution. |
| Managed local VLM lifecycle | `benchmark local-vlm start` then `benchmark run aim-trainer --graph aim-vlm-point-graph.yaml --backend openai --endpoint http://127.0.0.1:11555 ...`, then `benchmark local-vlm stop` | Live restarted scenario: auto-discovered CUDA llama-server, preflighted 5,049 MiB free GPU, started pid 1800284 healthy; aim point 3/3 trials 10 hits/0 misses, 2.58–2.78 targets/sec, 10 calls, 5,910/219–220 tokens, zero node errors in 4.10–4.29 s (experiment `569c96f8-82ce-42e4-9cdf-5952249785f8`); stop cleared state and released server. |
| GPU llama-server VLM reaction graph | `benchmark run reaction-time --graph reaction-vlm-graph.yaml --backend openai --model qwen3.5:4b --endpoint http://127.0.0.1:11555 --max-tokens 256 --thinking false --trial-timeout-ms 45000` | Live restarted scenario: 3/3 successes, median **275.2 ms** (343.5/275.2/203.9), 10–17 calls, 5,660–9,622 input / 60–102 output tokens, zero node errors; experiment `641e41f1-ecda-4cf2-8103-6a4fa744e92a`. Direct CUDA llama-server with `--jinja --reasoning off --reasoning-budget 0`; bypasses Ollama CPU projector fallback. |
| GPU llama-server VLM point aim graph | `benchmark run aim-trainer --graph aim-vlm-point-graph.yaml --backend openai --model qwen3.5:4b --endpoint http://127.0.0.1:11555 --max-tokens 256 --thinking false --trial-timeout-ms 45000` | Live restarted scenario: 3/3 trials, 10 hits / 0 misses, accuracy 1.0, 10 actions/calls, 5,910 input / 219–220 output tokens, zero node errors, **2.55–3.79 targets/sec** (2.97–4.34 s); experiment `2a1f10b3-411a-47d1-b68f-432dee004a0b`. ~20× faster than CPU-Ollama 0.14 targets/s. |
| VLM reaction graph (qwen3.5) | `benchmark run reaction-time --graph reaction-vlm-graph.yaml --model qwen3.5:4b --max-tokens 2048 --timeout-ms 60000 --trial-timeout-ms 90000` | Live restarted scenario: success, 1 click, 2 ticks, 2 inference calls, 2,635 input / 16 output tokens, zero node errors, reaction 14,423.6 ms (experiment `4b72c590-c1bd-4b87-8afb-c450da4853a5`). |
| VLM point aim graph | `benchmark run aim-trainer --graph aim-vlm-point-graph.yaml --model qwen3.5:4b --max-tokens 256 --thinking false --trial-timeout-ms 180000` | Live restarted scenario: 10 hits / 0 misses, accuracy 1.0, 10 actions/calls, 5,900/219 tokens, zero node errors, 0.14 targets/s (81.9 s; experiment `7e29823f-20bb-4970-bf23-51584c10f417`). VLM ~7–8 s/image; refinement converts 0–1000 model grounding to pixel-accurate blob centers. |
| VLM reaction graph | `benchmark run reaction-time --graph reaction-vlm-graph.yaml --model qwen3-vl:4b --max-tokens 256 --timeout-ms 75000 --trial-timeout-ms 90000` | Live restarted scenario over managed browser: success with 1 click, 2 ticks, 3 inference calls, 3,640 input / 270 output tokens, zero node errors, reaction 30,352 ms. Bottleneck: Ollama llama-server runs `qwen3-vl:4b` with `--no-mmproj-offload`; direct 800x600/400x300/320x240 visual requests all took ~20.4 s/image on CPU. Default 15 s protocol timeout timed out with zero actions before the override. |
| Pong continuous-control frame graph | `benchmark run pong --graph pong-control-graph.yaml --poll-ms 5` (dual blob/tracker chains, horizon 100 ms, policy.control deadband 14/cooldown 25) | Live restarted scenario over managed browser: 10/10 serves (100%), zero misses, 321 key actions, 1,592 ticks/observations in 19.2 s, zero node errors and zero inference calls |
| Dino continuous-control frame graph | `benchmark run chrome-dino --graph dino-control-graph.yaml --poll-ms 5` (green runner + leftmost brown obstacle blobs, policy.control deadband 10/max_delta 120/trigger positive/cooldown 80) | Live restarted managed browser, 3/3 trials: 6/6 obstacles, scores 767–777, 5.6–5.9 s, 472–506 ticks, 26–29 actions, zero node errors/inference (experiment `0bbc43b3-c5d8-4f11-a586-b63d0a402a85`) |
| Flappy continuous-control frame graph | `benchmark run flappy-bird --graph flappy-control-graph.yaml --poll-ms 5` (blue bird blob + green gap detector, bird tracker horizon 80 ms, actuator predicted, deadband 53/trigger negative/cooldown 60, ArrowUp) | Live restarted managed browser, 3/3 trials: 6/6 obstacles, 9.9–10.6 s, 854–893 ticks, 19–23 actions, zero node errors/inference (experiment `9fe2956f-cd20-4489-9814-315525b3e085`) |
| OCR typing-test frame graph | `benchmark run typing-test --graph typing-ocr-graph.yaml --poll-ms 5` (frame → OCR ROI → text policy/focus → executor) | Live restarted scenario over managed browser, seeds 1–4: accuracy 1.0, one tick, 2 actions, zero node errors/inference; OCR 111–114 ms/frame, 10,762–12,468 WPM, ~218 ms wall on first run |
| Pixel-only aim-trainer graph | `benchmark run aim-trainer --graph aim-visual-graph.yaml --poll-ms 5` (blob → tracker → tracker-policy, stride 6, cooldown 80) | Live restarted scenario over managed browser: 10 hits / 0 misses, 13.46 targets/sec, 10 actions, 62–68 ticks, 0.78 s wall, zero node errors, zero inference calls; without cooldown 10 hits / 48 misses exposed stale repaint frames |
| Structural graph search | `benchmark optimize --space aim-structural-space.yaml --benchmark aim-trainer` (variants direct vs tracked) | Live restarted scenario: space size 2 / 2 candidates; direct 13.34 targets/s and tracked 13.26 targets/s, both 10 hits / 0 misses and zero errors; winner `aim-visual-001` |
| Visual frame graph | `benchmark run reaction-time --graph reaction-visual.yaml --poll-ms 5` and `whack-a-mole --graph whack-visual.yaml --poll-ms 5` | Live restarted scenario over managed browser: reaction-time visual graph 62.6 ms, 1 action, 113 ticks/observations, zero errors, zero inference calls; whack-a-mole 9 hits / 0 misses, 6.44 hits/sec, 1.61 s wall, 151 ticks, zero errors/inference |
| Closed-loop fixture simulation (policies) | `heuristic-2048` over seeds 1-3: 250 steps/trial, median 256 tile, 3.50 ms mean / 3.68 ms p95 decision latency; total wall ~2.7 s for three trials. Other fixtures (seeds 1-2): snake 15 ms, chrome-dino 5 ms, flappy-bird 8 ms, pong 10 ms, tetris 10 ms, rhythm 2 ms total wall with zero errors. | Local host, CPU only, deterministic Go fixture models; no browser/device call. Latency measures policy decision only, not model observation materialization. |
| Closed-loop trace replay parity | Live 2048 trace seed 108057 (241 entries) replayed 241/241 states at 1.0 agreement with matching metric 512/outcome; live minesweeper trace seed 108274 matched 2/2 states and metric 0.0185. | Local host, CPU only; traces recorded by live scripted-browser trials after fixing two 2048 fixture bugs (D-097). Continuous fixture traces may still diverge where wall-clock tick sampling is not reproducible. |
| Offline simulated-policy experiment | Two `simulated-policy` arms (`max_moves` 5 vs 10) ran two trials each through the experiment engine with no managed browser; medians 8 vs 16 tile, arm stop reason `max_trials`, evidence marks `simulated: true`. | Local host, CPU only; seeds handled by the existing experiment engine. |
| Offline state replay across games | Six scripted games replayed with zero errors and 1.0 agreement: snake 43/43, pong 512/512, tetris 53/53, chrome-dino 77/77, flappy-bird 19/19, rhythm 8/8; decision replay latency ≤0.03 ms mean. | Local host, CPU only, no browser/device call; traces from live managed-browser trials (pong exercised the bounded 512-entry trace cap). |
| Physical Android session projectors | Moto G7 wireless ADB, screen off: state 1.10 s, logs 134 ms (8 lines), semantics 1.64 s, screenshot 1.87 s honest unavailable (locked). With screen on, semantics returned 7 actionable controls. | Live `agent-session observe` on `android-6affcac615a281a2`; includes ADB transport round trips, no browser/desktop proxy. Screen sleep readback reported unverified once despite later state showing off. |
| [Retained page](../../api/acceptance/surface_test.go) | 8 h 5 min away, one page load and two accepted clicks | Local fixture with a fresh control lease after return. No viewer traffic during the gap. |
| Desktop WebRTC | First displayed change 959 ms, reconnect 460 ms, changed pixels median 67.5 ms and p90 81 ms | Ten inputs on an isolated X11 display through a loopback relay. Lock during held input cleared the view within 20 ms in that trial. |

Keep browser revision, host load, display geometry, reduced motion, capture method, relay and sample counts with the measurements. The figures describe fixtures. Mobile networks, real desktops, idle-tab throttling, sleep and provider starts require separate measurements.

## Known Constraints

- An agent holds a place in its own turn's queue while Chrome executes. [Frames and human takeover](../../api/browser/automation/browsertargets/concurrency_test.go) still need to progress. The provider interrupts paced input before the next character, fences the previous scope, waits for instruction settlement and only then grants control. A late reply cannot update the next turn.
- Navigation waits for the document's DOMContentLoaded event. A commit notification alone missed six consecutive immediate interactions on a delayed-script fixture. Waiting for all images would stall the same fixture. Test both navigation and reload.
- A viewer can skip stale frames. A recording must report gaps or interruption. Preserve native encoded video and apply flow control independently to each audience.
- Choose semantic or device-native input before requesting a screenshot and inference. Verification needs an observable result. An animation is never proof of delivery.
- Browser startup and rebuilding the Go closure can dominate cold tests. Reuse a running test instance where the measurement permits. A mutable source tree invalidates build evidence.
- Persistent profiles and checkpoints consume I/O. Keep release of control independent of optional preview generation and distinguish a failed restore from a new session.

## Regression Procedure

Run only on a dedicated, empty **longevity** variant. From the repository root, after provisioning the variant and checking its scope, use a new fixture per measurement.

```sh
cd scenarios/device-control/api
export VROOLI_VARIANT=longevity VROOLI_VARIANT_DEPENDENCIES=device-control
export DEVICE_CONTROL_SURFACE_PROBE=1
go test -race ./browser/automation/browsertargets -run '^TestViewerAndTakeoverDoNotQueueBehindAgentInput$'
go test -v ./acceptance -run '^TestControlAfterNavigation$' -count=1
go test -v ./acceptance -run '^TestBrowserStreamLatency$' -count=1 -timeout=100s
DEVICE_CONTROL_VIEWER_SLEEP=8h5m go test -v ./acceptance \
  -run '^TestPageSurvivesViewerSleep$' -count=1 -timeout=12h
```

The stream probe checks exactly forty delivered clicks, a single first frame and the p95 decoded budget. One first frame cannot establish a percentile. The viewer sleep probe leaves the page untouched while the viewer is absent. Run it only for lifecycle qualification. A keepalive directed at the target, a browser refresh or a simultaneous load probe invalidates the sleep experiment.

For renderer regressions, use a repeatable color change behind the cursor and read the canvas on animation frames. Measure pointer, held input, touch and human takeover separately. Place the slow consumer on its own connection. Record misses, duplicates, timeouts and transport failures alongside successful samples.

## Device performance observation

The budgets above are host-side. A separate capability measures the *device*
itself. `POST /api/v1/devices/{id}/performance` returns one bounded, read-only
`PerformanceSnapshot` (CPU, memory, storage, thermal, per-process load), a
device-agnostic `triage` with a verdict, and, when a baseline snapshot is
supplied, a `comparison` of the measured change. The vocabulary lives in
`strategy.PerformanceSnapshot` and the triage in `internal/performance`; the
Android collector is `strategy/androidadb.ObservePerformance`. `device-control
device performance "<id>"` is the CLI entry point, and the
`device-performance-optimize` skill runs the measure/triage/act/re-measure loop.

Two traps this capability exists to prevent:

- **A high load average is not saturation on an embedded SoC.** A TV keeps tens
  of vendor driver threads in uninterruptible (D) sleep; they count toward load
  and consume no CPU. The snapshot reports `uninterruptible_threads` next to
  `load1` so the triage explains the number instead of flagging it.
- **An unobserved metric is not zero.** Every field is a pointer; a field named
  in `unavailable` was not observed on that transport and must never be read as
  a healthy default.

The first physical baseline (Hisense `SmartTV 4K`, serial `AE70A4D38B`,
20 December 2026) is kept under `docs/internal/performance-evidence/2026-12-20-tv/`.
It found the device idle-healthy: about 6% CPU busy, roughly 600 MB memory
available, and a load average near 56 explained by 54 D-state driver threads.
The real pressures were storage (about 72% full) and swap churn, not CPU.

## Android input delivery

Measured 2026-12-22 on Moto G7 (`android-6affcac615a281a2`, Android 10/API 29) over wireless ADB at `192.168.1.179:5555`. Samples used reversible `KEYCODE_DPAD_DOWN` / `KEYCODE_DPAD_UP` key steps only; no screen or media capture. Do not combine these figures with the browser or desktop samples above.

| Path | Sample | Result |
| --- | --- | --- |
| `adb shell input keyevent` one-shot | 10 sequential calls | 4.367 s total, ~2.3 actions/s, ~437 ms per action |
| Persistent on-device input bridge, warm | adapter probe after 599 ms startup | 10 actuations in 804 ms total, ~20 ms per action |
| `device-control flow run`, 10 key steps | 2 runs | 2.704 s and 2.344 s; a 10-step wait-only flow took 2.073 s, so roughly 2 s is fixed request and flow overhead |
| `device-control flow run`, 30 key steps | 2 runs | 3.038 s and 2.567 s, 9.9 and 11.7 actions/s end-to-end including CLI, HTTP, lease, audit and evidence |

The persistent bridge stages the pinned input archive once per burst, runs `InputBridge` under the already-authorized shell UID over its owning ADB pipe, and closes after five seconds idle. It serves key, tap, swipe and text. Inputs outside the bridge bounds and devices below API 26 or without `/system/framework/input.jar` keep the ordinary `adb shell input` path. A failure after a command is sent is uncertain and is never replayed through the fallback. The flow wall clock still carries a fixed ~2 s setup, audit and evidence cost; device-side input is no longer the dominant term for a sequence of at least ten keys.

## Local playground benchmark baseline

Measured 2026-12-23 on this host through the managed browser target service and
the fixed 800x600 playground with the `scripted-browser` harness baselines.
These are scripted controller measurements (oracle or declared-state policies),
not vision/language-model scores; do not combine them with device or desktop
latency claims. Each row is one live trial from the experiment records.

| Benchmark | Result | Actions | Wall time | Notes |
| --- | --- | ---: | ---: | --- |
| `2048` | 256 tile | 250 | 7.785 s | 32.1 actions/s with expectimax depth 2 |
| `snake` | 20 segments (goal) | 38 | 19.819 s | 110 ms tick bounds wall time; 1.9 actions/s |
| `chrome-dino` | 775 points (6 obstacles) | 6 | 5.870 s | jump timing policy |
| `flappy-bird` | 6 obstacles | 17 | 10.471 s | gap-center flap policy |
| `pong` | 100% returned | 76 | 19.221 s | 10 serves with arrow-key paddle steps |
| `tetris` | 3 lines | 51 | 0.422 s | 120 actions/s on discrete placement |
| `rhythm` | 8.54 ms mean timing error | 8 | 7.101 s | 20 ms state publish cadence |
| `minesweeper` | 1.0 completion | 40 | 0.712 s | 8x8, 10 mines, deduction solver |

The experiment layer also records actions/s, observation calls, p95, cost and
the Pareto frontier. A managed browser claim is renewed every 20 s while a long
trial runs, so trials longer than the one-minute claim TTL retain their lease.

Local model policy baseline (2026-12-23, `ollama-browser` with
`mistral-nemo:12b-instruct-q4km` on the RTX 4070 Ti SUPER):

| Benchmark | Budget | Result | Model calls | Tokens in/out | Wall |
| --- | --- | --- | ---: | --- | ---: |
| `2048` (warm) | `max_moves=5` | 8 tile (failed target) | 5 | 484 / 30 | 1653 ms |
| `minesweeper` | `max_moves=8` | 0.0185 completion, mine on move 2 | 2 | 461 / 30 | 983 ms |

A cold `mistral-nemo:12b-instruct-q4km` load took ~16.4 s; a first live trial
with `timeout_ms=30000` timed out before the model finished loading, while the
warm trial completed ~330 ms per decision. The default per-decision timeout is
now 60 s to cover cold loads.

## Configuration search and routing qualification

Measured 2026-12-23 on this host through the restarted live API and the managed
browser playground. These are scripted harness measurements, not vision/model
scores; do not combine them with the Android bridge figures above.

| Path | Configuration | Result |
| --- | --- | --- |
| `benchmark optimize` (search space `live-reaction-search`, grid, 2 candidates) | `reaction-time`: frame vs oracle observation, 1 trial each | Frame 95.7 ms (1 action, 42 observation calls, 1.422 s wall); oracle 6.5 ms (1 action, 263 observation calls, 1.331 s wall); both stopped `target_met` after one trial; summary persisted `space_size=2`, `candidate_count=2`, winner `reaction-time/scripted-browser-002` |
| `benchmark route reaction-time --max-wall-ms 1500 --require-target` | hard wall cap after aggregation across stored experiments | Routed the frame configuration at median 59.15 ms because the faster oracle aggregate averaged 1600.3 ms per trial and was rejected with that reason; `metric_gap=52.55` ms (`relative_gap=7.96`) to the best measured configuration |
| `benchmark route reaction-time --allowed-kinds ollama-browser --max-cost-micros 0` | impossible constraints | `routed=false`, 4 measured configurations, 4 rejected; no fallback invented |
| `ollama-browser` on `2048` | warm local `mistral-nemo:12b-instruct-q4km`, `max_moves=2`, `prompt_style=guided`, `history=1` | 2 inference calls, 230 input / 12 output tokens, 785 ms, evidence recorded `prompt_style=guided` `history=1`; cold model load was ~31.6 s in the same session and a first cold-guided trial exceeded the 60 s trial timeout honestly |

## Graph runtime qualification

Measured 2026-12-23 on this host through the restarted live API and managed
browser playground; graphs are declarative `graph-browser` controllers and all
rows are one live trial. These are scripted/heuristic and local-model harness
measurements, not vision scores; do not combine them with Android bridge
figures.

| Configuration | Budget | Result | Calls / tokens in-out | Wall | Per-node evidence |
| --- | --- | --- | --- | ---: | --- |
| Heuristic 2048 graph (`observer`→`project`→`policy.heuristic`→`verifier`→`executor`) | target 128 | 256 tile, target met | 0 calls | 7.70 s (250 ticks) | `policy.heuristic` 690 ms; `executor.browser` 6.98 s; project/verify/state <5 ms total |
| Cascade 2048 graph (heuristic → `router.rule` → guarded `policy.ollama` → `select.first`) | `max_moves=12` | 16 tile, max moves reached | 0 calls | 0.42 s (12 ticks) | `policy.ollama` skipped 12/12; heuristic 61 ms; executor 334 ms |
| Model 2048 graph (`memory.recent` max 4 + guided `policy.ollama`) | `max_moves=4`, warm `mistral-nemo:12b-instruct-q4km` | 4 tile, max moves reached | 4 calls, 483 / 24 | 13.0 s (4 ticks) | `policy.ollama` 12.91 s and all 4 calls/tokens; executor 116 ms |
| Cascade minesweeper graph (heuristic confidence route + guided model) | `max_moves=8`, warm model | 0.0185 completion, mine on move 2 | 2 calls, 506 / 30 | 0.85 s (2 ticks) | `policy.ollama` called on both uncertain turns, 809 ms; heuristic 21 µs |

The graph engine attributes work to the exact component: a guarded model node
is recorded as skipped rather than hidden, and a model node's calls and tokens
belong to that node's stats while the trial/arm totals still aggregate them.

## Interactive session and context-routing qualification

Measured 2026-12-23 on the restarted live API/CLI. These are control-plane and
managed-browser verification runs, not physical-device performance claims.

| Path | Input | Result |
| --- | --- | --- |
| Context-scoped experiment | `benchmark run reaction-time --observation oracle --context platform=linux --context app=chromium`, 1 trial | completed, persisted context `{app: chromium, platform: linux}`, median 4.9 ms, `target_met` |
| Context-scoped route (matched) | `benchmark route reaction-time --context platform=linux --context app=chromium` | `routed=true`, selected `scripted-browser`, `metric_gap=0`, eligible 1 |
| Context-scoped route (unmatched) | `benchmark route reaction-time --context platform=android` | `routed=false`, eligible 0, reason names `context platform=android` |
| Interactive session lifecycle | `agent-session` on refreshed `host-desktop`: create (`state,semantics`), observe, act two `wait` actions, steer, pause/refused act, resume, take-over, release, cancel | two actions passed with distinct run ids under one lease; state/semantics reported honest unavailable reasons on this transport; pause produced 409 `agent_session_state`; automation toggled false/true through take-over/release; events monotonic to sequence 13; lease released |

## Durable sessions, stale protocol and compact projections

Measured 2026-12-23 on the live API against `host-desktop` (whose
state/semantics/input are honestly unsupported) and the fixture CDP/log/property
paths in tests. These are control-plane and protocol checks, not physical-device
semantics latency claims.

| Path | Input | Result |
| --- | --- | --- |
| Stale action rejection | `POST /agent-sessions/{id}/act` with `expected_revision` older than the session | HTTP 409 `agent_session_stale` in 1 request, no device call or action history entry |
| Compact observe | `state`, `semantics`, `logs --package com.example.app`, `property` | One response with honest `unavailable` reasons per unsupported channel on `host-desktop`; session selection updated and revision advanced |
| Bounded action batch | Two `wait` actions under one session lease with current `expected_revision` | Both passed, distinct run ids, revision advanced, lease released |
| Delegated run | `POST .../run` dry_run on `host-desktop` | HTTP 202 with active run id; one background planner iteration finished and recorded `run_started`/`run_iteration`/`run_finished`, then cleared `active_run_id` |
| Fixture projectors | logs (3 lines), property (2 values), screenshot (2×2 PNG evidence + inline data URL), CDP console (fake DevTools server) | All `available` with bounded projections; logs without package reports `needs_argument` |

## Cross-References

[Observation and logging](../operations/OBSERVABILITY.md) · [Desktop acceptance](TESTING.md#desktop-acceptance) · [Privacy](SECURITY.md)
