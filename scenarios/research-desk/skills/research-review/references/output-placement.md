# Output placement and maturation

Where a thing lives follows its **outcome and owner**, not where it was first made. Research is the incubator; it is not the long-term store for managed product outputs.

## Decision tree

| Question | Place here | Owner / rule |
|---|---|---|
| Is it maintained source code or a reusable capability used beyond one research question? | Repository package, tool or scenario (`scenarios/<name>`, `packages/`, `tools/`) | Ecosystem-fit; R8. Research keeps a proposal/prototype and provenance, not a second maintained copy. |
| Would the operator review, rate, publish, sell or show it as a product/media output (book, workbook, video, film, copy, image, audio)? | The owning scenario's declared `data` storage via `api-core/storage`, and its `.deliverables` manifest + review surface | Scenario owner; deliverable-records. If no scenario fits, run ecosystem-fit before piling outputs into research. |
| Is it a one-off experiment, measurement, dataset or proof whose value is the evidence and method? | `~/.vrooli/research/topics/<topic>/runs/<run>/` plus distilled `knowledge/`, `model/` and `LEDGER.md` | Topic owner; topic-folder standard. Keep provenance pointers to any managed bytes. |
| Is it plan, portfolio, decision or line state? | Plan Manager / portfolio steward homes (`~/.vrooli/plan-artifacts`, `~/.vrooli/portfolio`) | Plan/steward owners; research links by reference. |
| Is it a reusable asset (3D bundle, image/font/model asset) that several outputs consume? | Asset Studio or the owning package/resource store | Asset/package owner; consumers reference it, never copy it into each topic. |
| Is it disposable scratch, cache, build output, rehearsal copy or transient run log? | `/scratch`, scenario `cache`/`test_runs`, or a declared rebuildable archive | Storage Manager; never unique work; promote it before keeping. |
| Is it a backup / recovery copy? | Data Backup Manager destination (off-host independent copy) | DBM; the research home is alarm-only evidence, not backup. |

## Maturation flow

1. **Experiment (research-owned).** Build and measure in a topic run. Bytes there are provisional evidence.
2. **Retained candidate.** Keep exact bytes, hashes, provenance and limits in the run; no product claim yet.
3. **Managed deliverable.** Promote bytes to the owning scenario's declared storage (content-addressed when immutable), register the exact version with `tools/deliverable-records` in that owner's `.deliverables`, and keep the run as a provenance pointer. Use `deliverable_records.py relocate` when moving an existing record preserves history.
4. **Reviewed decision.** The scenario's review surface or Notification Hub shows the exact version; verdicts and dispositions stay in the `.deliverables` records. Owner dispositions feed back to the topic ledger/model and the project line.
5. **Production / operations.** Publish, sell or use from the managed owner; plan and income lines point to the record, not to a research path.

A topic `.deliverables` record is appropriate for an output the topic itself owns (audit, report, research proof) or a product output whose scenario owner does not exist yet. Record the missing-owner gap and a migration trigger; do not let the research record become the permanent home.

## What the audit looks for

`scripts/output_audit.py` is read-only. It reports research/portfolio-owned records for kinds with an expected scenario pipeline, scenario pipelines missing a `.deliverables` owner store, deliverable integrity issues, and review-loop gaps. Run:

```bash
python3 -I scripts/output_audit.py --runtime-home ~/.vrooli
```

It never moves files or grants authority. A migration uses the owning scenario's storage writer and deliverable-records `register`/`relocate`; a missing owner pipeline is an owner-brief or ecosystem-fit proposal, not a bulk copy.
