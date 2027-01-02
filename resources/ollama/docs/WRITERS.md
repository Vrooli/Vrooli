# Writer roles

`model-policy.json` names the local models that serve the `write.*` roles. Those
choices are policy, and a policy that was never measured is a guess. This note
records how the long-form writer was measured, what the measurement found, the
two platform defects found along the way, and the decisions that follow.

## The roles

| Role | Model | Purpose |
|---|---|---|
| `write.default` | `gemma4:12b` | Commercial local prose: blog, marketing, technical, creative. |
| `write.human.local` | `amkemma-write:3.3-q4` | Human-voice short-form (Apache-2.0). |
| `write.cadence` | `cadence:9b-nc` | Noncommercial writing experiments only (CC BY-NC 4.0). |

`mistral-nemo:12b-instruct-q4km` (Apache-2.0) is installed and measured but is
**not** wired to a role yet; see the gateway defect below.

## How a writer is chosen

Run the bake-off against the candidate models and read the table:

```bash
# Fitted detector calibration from fit_detector.py; the shipped prior otherwise.
PROSEDETECT_BIN=packages/prosedetect/prosedetect \
PROSEDETECT_CALIBRATION=/path/to/calibration.json \
python resources/model-forge/tools/bakeoff_writers.py \
  --models gemma4:12b,mistral-nemo:12b-instruct-q4km,cadence:9b-nc,amkemma-write:3.3-q4 \
  --prompt-file resources/model-forge/tools/prompts/longform_section.txt \
  --facts ./facts.json
```

The tool scores each writer on the same long-form prompt with:

- `mean_ai_likelihood` — the mean `prosedetect` AI-likelihood. This is the same
  metric the `detector` evalrun grader promotes on, so the bake-off and the
  promotion gate agree by construction.
- `slop_per_100w` — density of the shared anti-slop lexicon.
- `repeats` — duplicated long shingles (a degenerate loop).
- `fact_coverage` — how much of the supplied source the output restates in its
  own words. An invention scores low here even when it reads well.

## Measured result (2026-12-18)

Same section prompt, fitted calibration (AUROC 0.94), two long-form sections:

| Model | mean ai_likelihood | slop/100w | repeats | licence |
|---|---|---|---|---|
| `mistral-nemo:12b-instruct-q4km` | 0.90 | 0.63 | 0 | Apache-2.0 |
| `gemma4:12b` | 0.93 | 1.08 | 0 | Gemma |
| `cadence:9b-nc` | 0.45 | 0.00 | 67 | CC BY-NC 4.0 |
| `amkemma-write:3.3-q4` | 0.98 | 0.39 | 0 | Apache-2.0 |

Read together with the samples: `gemma4:12b` is fluent but inflated
("cornerstone", "profound symmetry", "moves the needle"); `cadence:9b-nc` is
concrete and reads human but **invents facts** (it claimed "Lean uses an AI
model called Isabelle") and repeats a paragraph; `amkemma-write` rambles;
`mistral-nemo` is the best measured commercially-licensed writer and is ~5x
faster (about 6s vs 33s per 250-word section) with a 128k context, but it is
verbose and it also invented a wrong prime-counting bound.

Every installed commercial local writer is slop-heavy. The measurement does not
find a publishable local writer; it rules candidate models in or out and it
records why the role is what it is.

## Defect 1 — the registry is unreachable from the resource network

`ollama pull` fails from the managed daemon:

```
lookup registry.ollama.ai on 127.0.0.53:53: read udp ... connection refused
```

The daemon runs in a `rootlesskit`/`slirp4netns` network created with
`--disable-host-loopback`, and its `resolv.conf` points at the host stub
`127.0.0.53`, which is unreachable inside that netns. The launch flags live in
the control-plane binary, not this repository, so the fix belongs upstream
(give the netns a resolver it can reach — slirp's `10.0.2.3` gateway, a copied
`resolv.conf`, or no `--disable-host-loopback`).

The supported workaround is to download the GGUF on the host (HuggingFace is
reachable) and import it over the daemon's loopback endpoint, which needs no
registry DNS:

```bash
curl -L -o model.gguf "https://huggingface.co/<repo>/resolve/main/<file>.gguf"
sha=$(sha256sum model.gguf | cut -d' ' -f1)
resource-ollama models import-gguf --file "$PWD/model.gguf" \
  --name repo:tag --sha256 "$sha" --license Apache-2.0 --rights-source <hf-url>
```

Then add a `models` entry (rights + matching `runtime_identity`) and a
`resources/ollama/resource.json` claim rung whose bytes equal
`round(vram_gb_estimate * 1024^3)`, keeping the rungs in footprint-descending
order. `mistral-nemo` was installed this way.

## Defect 2 — the gateway's Ollama path breaks chat-template models

AI Gateway executes Ollama text generation through
`resource-ollama gateway generate` (`POST /api/generate`, a raw prompt). A model
whose template is chat-only — `mistral-nemo`'s is — receives no `[INST]`
framing, echoes, and stops. Reproduced with the exact section prompt:

- `resource-ollama gateway generate --prompt-stdin < section` → ` ``` ` (1 word)
- `resource-ollama gateway chat --prompt-stdin < section` → 262 words

`gemma4:12b` survives the raw path, which is why it stays `write.default`
despite measuring slightly worse. The fix is to route chat roles through
`gateway chat`; it is not a one-line swap because `gateway generate` also
carries `--format` schema/grammar decoding that structured roles depend on.

## What follows

- `write.default` stays `gemma4:12b`: it is the only installed local writer the
  resource's gateway serves correctly. Its provenance is now
  `measured`/`measured_profile` instead of an unmeasured guess.
- `cadence:9b-nc` is the most human-sounding writer but cannot be the default:
  CC BY-NC forbids commercial use, and it hallucinates, so it must run behind
  the grounding gate.
- The publishable lane is hosted: `prose-studio/blog-publish` sets
  `locality: quality_first`, so AI Gateway ranks a credentialed hosted writer
  ahead of the local fallback. Verified 2026-12-18: a `blog-publish` document
  routed to `openrouter` / `google/gemini-3.7-flash` and read as factual,
  coherent, slop-free prose (prosedetect band "human", 0.045) on the same
  outline the local writer rendered formulaically.
- The open gaps are a fix for Defect 2 (which would make `mistral-nemo` and
  other chat writers usable locally) and a better commercially-licensed local
  writer, trained and measured back through this same tool.
