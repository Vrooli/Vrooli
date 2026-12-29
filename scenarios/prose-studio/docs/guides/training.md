# Train and try a private writing voice

Open **Training** to create a set for one type of writing. A weekly letter and a short reply can have very different rhythms. Keep them in different sets if you want to compare them independently. You can keep writing with samples as references even when training is unavailable.

## Gather and review samples

Add text, stage an export or open collection from a set. A shared browser source requires an explicit offer for that tab. Review authorship and omissions before including anything. Reposts, quotations, coauthored work and other people's replies do not become yours because they appeared on your page. A partial collection can leave gaps. Keep an export of your originals.

For **X archive**, choose original posts or replies. In the browser, select `account.js` and the tweet files from your extracted archive. Check the numeric account ID and date range. The CLI can read a ZIP directly. Review skipped posts, missing thread context and quotations. Direct messages stay outside the import. A changed archive cannot prove authorship.

For **Substack**, offer one article tab at a time. Verify the author, publication and URL before each read. A signed browser worker and compatible extension are required. When access is unavailable, stage a local export instead. An import leaves every sample excluded until you review it. The [collection runbook](../operations/RUNBOOK.md) covers file limits, interrupted batches, checkpoints and cancellation.

The CLI and browser use the same set ID and revision. Commands return JSON. Replace uppercase placeholders with the response values. Send stable idempotency keys when retrying a write after a lost reply.

```sh
prose-studio corpus create --name "Garden letters"
prose-studio corpus show SET_ID
prose-studio corpus sample list SET_ID --limit 50 --offset 0
prose-studio corpus import SET_ID --jsonl garden.jsonl --dry-run --idempotency-key garden-01
```

Each line of the file is a JSON object. For example, this invented sample starts excluded.

```json
{"sourceKind":"manual","sourceId":"garden-2025-04","authorId":"editor","title":"April","text":"First light on the bean poles. A wren has found the twine."}
```

To resume, repeat the preview with the same file and key. Review the staged counts and digest. Commit only the reviewed digest. If another editor changes the set, refresh and review the new state. Never put credentials in a sample, note or evidence field.

```sh
prose-studio corpus import SET_ID --commit DIGEST --if-revision REVISION
prose-studio corpus sample list SET_ID --use exclude
prose-studio corpus sample show SET_ID SAMPLE_ID
```

For each approved row, record an author, ownership or explicit permission, evidence and permission for local inference. Choose **train** for examples of your voice or **holdout** for independent checks. Preserve the same source document ID and thread ID across related passages. Keep one document, thread and shared passage on one side of the split. A text change requires fresh review.

```sh
prose-studio corpus check SET_ID
prose-studio corpus build SET_ID --if-revision REVISION
prose-studio training recipes
prose-studio training readiness
```

Build scans whole originals for sensitive material before splitting long documents, then checks the exact members of the Forge dataset. A flagged span needs a corrected source and a fresh review. Check the manifest before preparing a job.

## Plan and authorize a run

Select a reviewed local base from readiness. Both local recipes teach continuation from prose. Supervised rewriting pairs remain unavailable. Start with LoRA (`lora-sft`). For a smaller training memory request, select `qlora-sft` in the recipe field below. This uses a four-bit base during training. It requires a qualified local Forge PEFT trainer and a matching CUDA bitsandbytes library with native NF4 support. If the preflight fails, preparation stops without changing recipes.

The planner measures tokens and steps, checks the pinned tools and estimates required resources on a single GPU. Evaluation reloads the original base. For QLoRA the preview's `evaluationCapacity` adds the full weight file sizes to the training RAM and VRAM estimates. These figures help check fit. Forge can still hold a job when other work needs the device.

```sh
prose-studio training prepare --request-json '{"file":"MANIFEST_PATH","base":"BASE_ID","recipe":"lora-sft"}'
prose-studio training preview --request-json '{"jobId":"JOB_ID"}'
```

Read the preview before submitting. Submission needs the exact reviewed plan digest, your duration estimate, permission to step idle servers down and the confirmation below. Choose **As soon as capacity is available** to use current capacity or **Wait for a quiet period** to consider forecast demand. Both options queue a durable job, respect maintenance windows and require a grant before execution. Changing the timing clears the approval. In the CLI, `startNow` defaults to false for unattended work. Set it to true for an operator-requested start. Omit `after` in that case. Optional `after` and `by` bounds govern when a background job can start. They do not end a running trainer. Submit only if these conditions are acceptable.

```sh
prose-studio training submit --request-json '{"jobId":"JOB_ID","planSha256":"REVIEWED_SHA256","runEstimate":"DURATION","startNow":true,"allowReclaim":true,"confirmation":"I reviewed the plan and authorize training"}'
prose-studio training status JOB_ID
prose-studio training watch JOB_ID --wait 5m
prose-studio training receipt JOB_ID
```

Use a duration such as `45m` based on a comparable run. A watch timeout ends observation. Training can continue while the browser is closed. After a lost reply check status, `vrooli capacity queue --json` and `resource-model-forge jobs get --json JOB_ID` before considering another submission. Look for queue ID `model-forge:JOB_ID`. The supervisor reports a stale running job after 20 minutes without a ledger update. For interruption verify the checkpoint, plan, rights and installed runtime with Forge before resuming. Studio does not automatically restart an interrupted trainer.

To stop, run `prose-studio training cancel JOB_ID --request-json '{"reason":"Stopping for review"}'`. A stop remains unverified until the queue and ledger agree. Check for released capacity before assuming the machine is free.

## Judge the result and use it on one draft

The supervisor requests local capacity to compare the exported adapter with its base on the frozen suite. Until both outputs are available the voice remains untested. Read every pair against the original. Check names, dates, quantities and instructions yourself. New suites use Forge’s `rewrite_v2` screen. It looks for changed wording, selected numbers, dates, qualifications and inline code in the same order, and no flagged filler phrases. It also rejects changed menu paths, emphasized labels, links or privacy and consent sentences. At least half the words in each text must also occur in the other. Studio separately checks long copied spans against training data. Older pinned suites keep their original `rewrite_v1` grading rules.

These English checks can miss a changed menu item or a reversed instruction. A relative gain may still leave most rewrites unusable. Verify the task yourself before confirming facts. Votes lock on submission. A tie, rejection, missing metric, failed check, a failed `rewrite_v2` screen or unconfirmed facts keeps the candidate ineligible.

```sh
prose-studio training compare JOB_ID
prose-studio training vote JOB_ID --request-json '{"caseId":"CASE_ID","vote":"tie","facts":true,"notes":"Both readings preserve the date."}'
```

Private serving is off by default. The serving owner must first install the compatible derived model and expose its dedicated `prose.private.JOB_ID` role through one local Ollama binding in AI Gateway. Follow [Forge's adapter procedure](../../../../resources/model-forge/docs/ADAPTERS.md). Studio checks local route identity and an exact held-out response before private catalog promotion. It cannot install or redirect a serving runtime for you.

```sh
prose-studio training promote JOB_ID --request-json '{"confirmation":"I reviewed this voice and authorize private use"}'
prose-studio voice attach PIECE_ID --request-json '{"jobId":"JOB_ID","receipt":"PROMOTION_RECEIPT"}'
prose-studio voice show PIECE_ID
prose-studio voice detach PIECE_ID
prose-studio voice rollback PIECE_ID
```

Attach affects future feedback generation for that draft. Compare and accept changes in the editor. Detach leaves the text intact. Rollback checks the previous binding again. To withdraw permission use `prose-studio corpus sample withdraw SET_ID SAMPLE_ID`. Studio invalidates snapshots from that set, requests cancellation and detaches affected voices. Verify the queue separately. Withdrawal cannot undo generated writing. Restored backup samples require new permission.

## Installation controls

The installation owner can set `PROSE_STUDIO_COLLECTION=off` to disable browser collection, `PROSE_STUDIO_TRAINING=off` to prevent new training and `PROSE_STUDIO_EVALUATION=off` to suspend automatic evaluation. Set `PROSE_STUDIO_SERVING=on` only with an independently verified private runtime. Status, cancellation, withdrawal and detach stay available. No local training action purchases a rental or sends samples to a remote worker.

## Qualify a local installation

From `scenarios/prose-studio/api`, run this opt-in test on a machine with a reviewed base installed. It creates a disposable Forge workspace and synthetic garden prose. It checks the preflight, tokenizer, exact four-bit invocation, pinned plan, rejection of an untrained export and five-minute capacity forecast. It does not submit training by default.

```sh
PROSE_STUDIO_FORGE_TEST=1 PROSE_STUDIO_PLAN_TEST=1 \
PROSE_STUDIO_ADMISSION_TEST=1 PROSE_STUDIO_FORGE_RECIPE=qlora-sft \
go test ./internal/models -count=1 -run '^TestBuildCorpusWithForge$' -timeout 12m -v
```

Use `lora-sft` for the baseline. To authorize the short synthetic training pilot, prepend `PROSE_STUDIO_SYNTHETIC_TRAIN=1` to the command. A capacity hold skips training. The pilot never requests eviction. Check for the verified adapter SHA-256 in the log before counting a run as trained. A successful test exit alone includes skips. The workspace is removed afterward unless you set `PROSE_STUDIO_PILOT_DIR` to an existing absolute private directory. The pilot does not evaluate writing quality, promote a model or change serving.

### Check a retained local run

Use `TestPrepareReviewedPilot` with `PROSE_STUDIO_PILOT_DIR`, `PROSE_STUDIO_FORGE_RECIPE` and `PROSE_STUDIO_PILOT_SAMPLES` to audit, freeze and prepare a reviewed corpus without submitting it. The samples file contains a JSON array of individual sample fields including text, author ID, source ID, local permission, evidence and the train or holdout assignment. Use the same thread ID for passages from one document. The test uses the first reviewed local base and logs its identity. Inspect the pinned plan before authorizing execution.

To verify an evaluated or rejected job independently, use a fresh admitted process. Set `MODEL_FORGE_ROOT` to the retained root, `JOB_ID` to the exact job and the memory amounts to the byte counts from `evaluationCapacity`. Run from `scenarios/prose-studio/api`.

```sh
vrooli capacity run --owner prose-studio-evaluation --no-reclaim \
  --ram "$RAM_BYTES" --vram "$VRAM_BYTES" --cpu 2000 -- \
  "$MODEL_FORGE_ROOT/toolchain/venv/bin/python" -E -P internal/models/evaluate.py \
  "$MODEL_FORGE_ROOT" "$JOB_ID" --replay
```

Replay reloads verified weights, serves both arms on authenticated loopback, checks every text against the frozen comparison and reports counts and digests. It cannot authorize promotion or replace the original evaluation. The retained workspace includes the dataset, review evidence and weights. Keep it private and follow the original retention terms.
