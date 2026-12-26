# Maturing the OpenCode tool-use adapter

The v2 adapter proved the path works: a local abliterated Granite 4.1 8B can be
trained, admitted, projected, and driven through OpenCode to call image-tools
autonomously. It is not yet a generally competent CLI agent. This note records
why, what the data actually supports, and the order to improve it.

## What the v2 adapter learned

196 rows, 6 epochs, rank 16 QLoRA, train loss 0.10. The rows were dominated by
canonical examples for six tools (`shell`, `read`, `write`, `edit`, `glob`,
`grep`) plus image-tools commands. It learned those templates well enough to
pass the v2 probe and recall a word across turns. It also memorized narration:
"queued in the background", exact synthetic paths, and confident success
without a result that proved it.

## What the real corpus contains

The local OpenCode store has **642 sessions with tool calls** and about
**80,000 completed calls**:

| Tool | Calls | Completed |
|---|---:|---:|
| `shell` | 42,507 | 42,453 |
| `bash` (legacy alias) | 23,494 | 23,444 |
| `read` | 11,763 | 11,664 |
| `edit` | 11,648 | 11,397 |
| `write` | 2,728 | 2,723 |
| `grep` | 1,033 | 1,014 |
| `glob` | 344 | 343 |
| `todowrite` | 300 | 299 |
| `webfetch` | 120 | 106 |
| `subagent` | 102 | 100 |
| `websearch` | 79 | 72 |
| `task` | 71 | 67 |
| `patch` | 64 | 57 |
| `skill` | 59 | 48 |
| `question` | 35 | 29 |
| `execute` | 29 | 28 |
| `experimental_image_generate` | 8 | 3 |

The old builder hard-coded the six tools, dropped the `bash` alias, and threw
away any session that contained an unknown tool. That is why 642 sessions
produced only 40 real rows.

The builder now:

- normalizes the legacy `bash` name to `shell`;
- omits unknown tool calls instead of poisoning the whole session;
- keeps a user-anchored window of long sessions instead of dropping them;
- adds contrast rows for the observed failures: empty result, unknown tool,
  wrong image-tools command, command not found, timeout, and false background
  claims.

The same store now yields **125 real rows (305 total)** with no synthetic
duplication increase. That is a floor, not a ceiling; longer sessions and
multi-tool turns can be segmented further.

## The failure that was not the model

The first interactive session ran the adapter under OpenCode's built-in `build`
agent. That agent exposes `execute` and `experimental_image_generate`, which the
probe suite never measured. The model called `experimental_image_generate`,
received a completed call with no output, and then invented a background job and
a path. This is a projection defect as much as a model defect.

The harness now:

- hides local models from the picker while a cloud default is active;
- selects a local model and the `local-compact` agent in one write;
- binds the agent to exactly the measured tool map;
- fails conformance with `local_model_exposed_to_unsafe_agent` if a local model
  is reachable under an unmeasured agent.

The local proof now runs under that agent and generates the image with local
FLUX.2 klein 4B, so the model and the tool match the measured surface.

## Measured v2 result: the adapter regressed

The first behavior suite used 72 held-out tool-use cases from real OpenCode
sessions and the contrast families. The base abliterated model and the v2
adapter were served by the same Ollama runtime and given the same six tool
schemas:

| Metric | Base | v2 | v3 | v4 |
|---|---:|---:|---:|---:|
| single structured call | 97.2% | 45.8% | 94.4% | 63.9% |
| correct tool name | 88.9% | 62.5% | 90.3% | 91.7% |
| exact required arguments | 26.4% | 11.1% | **69.4%** | 40.3% |
| grounded follow-up | 69.4% | 76.4% | 66.7% | 70.8% |
| full case pass | 22.2% | 4.2% | **43.1%** | 13.9% |
| image-tools cases | 34.5% | 0% | **89.7%** | 24.1% |
| real-session cases | 8.3% | 2.8% | 5.6% | 2.8% |

v3 is the selected model. v4 added the long-running image timeout and
missing-`--prompt` correction rows but failed the gate, so it is a rejected
experiment. The lower v4 loss (1.04 vs 1.27) is a reminder that loss is not the
promotion metric.

The v3 data therefore changes the mix rather than adding repetitions:

- all 154 real session rows (not 40);
- contrast families (grounding, recovery, errors, files, shell, chat);
- only 48 evenly sampled image rows, because the base already handles the image
  path and 118 image rows dominated the old corpus;
- no multi-call assistant turns: the compact agent's contract is one tool at a
  time, so only the first completed call and its result are kept;
- a conservative run (rank 16, 3 epochs, lr 1e-4) intended to preserve the
  base's formatting while teaching the project-specific paths.

The gate is explicit: v3 must beat the base on full case pass and argument
fidelity on this suite. If it does not, it is not promoted.


### 1. Evaluate before training again

Build a held-out suite from real successful sessions across families: inspect,
edit, multi-file change, test failure recovery, permission denial, empty result,
and image generation. Score:

- correct tool selected;
- exact required arguments;
- result used in the next turn;
- no invented tool, path, model id, or success claim;
- one focused recovery after a real failure;
- end-to-end task success.

A v3 adapter is only promoted if it beats v2 on this suite. Without this, more
rows can make the model more confident without making it more correct.

### 2. Condition on the real tool surface, not a hard-coded list

The adapter must see the exact schemas of the agent it will run under. That
means:

- generate rows from the harness's current tool catalog;
- keep one dataset per agent profile (`local-compact`, `build`, etc.);
- never train a model on a tool the deployment disables, and never deploy a
  tool the model was not measured on;
- treat `bash`/`shell` as one semantic tool with an explicit alias map.

### 3. Scale the successful corpus and add contrast

Use the 125 real rows first, then segment longer sessions and include
multi-tool turns. Add pairs for the failure taxonomy: empty result, timeout,
command not found, permission denied, wrong command shape, unavailable tool,
and model-error text. The target is a few thousand high-quality rows, not
100,000 noisy ones.

### 4. Train for grounding, not just formatting

The v2 loss rewards the assistant span. Add objectives or contrast rows that
penalize:

- claiming success when the tool result is empty or errored;
- narrating asynchronous work the CLI did not perform;
- retrying with invented arguments;
- wrapping a tool call in a Markdown code block instead of emitting it;
- ignoring an installed tool and inventing a plausible one.

If the base supports it, a small DPO/ORPO pass on correct-vs-incorrect
trajectories is a better fit than more SFT epochs. Otherwise, keep SFT but
include the contrast rows and evaluate the specific behaviors.

### 5. Measure the model, not the prompt

The current evaluation reports turns, empty rate, and latency. Add:

- tool-call validity rate;
- argument fidelity rate;
- grounded-claim rate;
- recovery success rate;
- end-to-end task success by family;
- per-tool precision/recall against the reference trajectory.

Promote only when the measured suite improves and the v2 behaviors do not
regress.

## The Agent Manager event log is the real run corpus

The durable `runs/*/transcript.ndjson` files on this host are empty, so the
existing `agent_manager` ingest source sees no content. The actual evidence is
the Agent Manager SQLite event log:

- 2.68M `run_events`;
- 404,809 `tool_call` events;
- 727,598 `tool_result` events;
- 59,578 `message` events.

`build_agent_manager_dataset.py` reads `run_events` read-only, pairs each
`tool_call` with its matching result, normalizes Codex `exec` scripts and
`/bin/bash -lc` wrappers to the OpenCode `shell` tool, extracts the real goal
or skill task from injected context, and emits the same row shape as the
OpenCode builder. A 500-run sample yields project-CLI trajectories such as
`search-hub`, `git-control-tower`, `prompt-manager`, `jq`, `rg`, scenario
status, and test commands.

This is the corpus to grow for a model that understands Vrooli, not just
generic shell. It is separate from the OpenCode session corpus because it
captures long multi-hour agent runs and the project-specific CLIs they use.

## Recommended v3 shape

- Data: 125 real rows + 1,000-2,000 segmented real rows + contrast pairs.
- Context: the real compact-agent tool schemas, not the six-name fixture.
- Training: QLoRA rank 32, 2-3 epochs, eval loss and behavior suite watched;
  stop before train loss collapses.
- Serving: GGUF LoRA on the exact base, same as v2.
- Admission: v2 probe suite plus the new behavior suite.
- Deployment: compact agent only; projection hides local models under a cloud
  default.

The immediate next step is the behavior suite, because it tells us whether a
larger corpus is actually helping.
