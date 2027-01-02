# EX1 private gold-label workflow

This procedure freezes an already curated, privacy-cleared local correction corpus and prepares two independent human review packets. It does not decide eligibility, assign labels, or convert lexical/agent labels into truth. Existing candidate artifacts and their label files remain candidate evidence; do not regenerate them as gold or merge them into the output of this workflow.

All source rows, text, screenshot links, reviewer packets, decisions, mapping keys and row-level gold labels stay under `~/.vrooli/research/topics/experience-engineering/runs/<run>/private/`. The CLI rejects packet/review inputs and outputs outside that directory. Use only eligible first-party operator corrections; exclude client or third-party content, real user data/accounts, synthetic agent messages and unrelated product direction. Do not invoke capture or a remote service as part of this workflow.

## Freeze and packet preparation

The input corpus must already contain stable unique `instance_id` values and the approved `train` / `heldout_latest_30pct` split. Freeze records the exact source-byte SHA-256 and split counts, then makes a mode-0600 private copy and mode-0700 parent directory. The freeze is immutable: to correct corpus membership, curate a new run and freeze it separately. Never tune on the heldout rows.

```sh
python3 scenarios/ui-health/scripts/gold-corpus-workflow.py freeze \
  ~/.vrooli/research/topics/experience-engineering/runs/<run>/private/corpus.jsonl \
  --private-dir ~/.vrooli/research/topics/experience-engineering/runs/<run>/private

python3 scenarios/ui-health/scripts/gold-corpus-workflow.py packets \
  --corpus ~/.vrooli/research/topics/experience-engineering/runs/<run>/private/frozen-corpus.jsonl \
  --private-dir ~/.vrooli/research/topics/experience-engineering/runs/<run>/private \
  --reviewer-a <reviewer-one-id> --reviewer-b <reviewer-two-id>
```

Give each reviewer only their own `blind-<reviewer-hash>.jsonl` packet. Packets expose correction text and any already linked private screenshot references, while hiding source row IDs, split membership, suggested labels, previous labels and reviewer identity. Both packets use the same random case keys so results can be aligned; the private `blind-key.json` is needed to map cases back to source rows and must not be shared with reviewers. Reviewers must work independently and must not see one another's decisions before submitting.

Each reviewer returns a private JSON document with their exact ID and one entry for every case:

```json
{
  "reviewer_id": "reviewer-one-id",
  "labels": [
    {"case_id": "<opaque-case-id>", "labels": ["spacing_layout"]}
  ]
}
```

Choose one or more labels from the packet instructions/schema: `navigation_crowding`, `touch_target`, `typography_hierarchy`, `spacing_layout`, `safe_area_chrome`, `color_contrast`, `visual_polish`, `functionality_regression`, `design_system`, `no_observed_defect`, or `uncertain`. Use `no_observed_defect` when the correction does not establish one of these defect classes; use `uncertain` when evidence does not support a defensible decision. These are annotation choices, not labels inferred by the script.

## Adjudication

Agreement across both complete independent reviews becomes gold with its provenance recorded. Every disagreement requires a third, distinct adjudicator to choose the final label set and give a specific rationale of at least 20 characters. The CLI rejects missing/duplicate cases, unknown classes, reviewer identity mismatches, self-adjudication, unneeded adjudications and unresolved disagreements. It emits no label text or row IDs to stdout; the gold JSONL remains private.

```sh
python3 scenarios/ui-health/scripts/gold-corpus-workflow.py adjudicate \
  --private-dir ~/.vrooli/research/topics/experience-engineering/runs/<run>/private \
  --review-a ~/.vrooli/research/topics/experience-engineering/runs/<run>/private/review-a.json \
  --review-b ~/.vrooli/research/topics/experience-engineering/runs/<run>/private/review-b.json \
  --decisions ~/.vrooli/research/topics/experience-engineering/runs/<run>/private/adjudications.json \
  --adjudicator <third-reviewer-id>
```

`adjudications.json` contains `{"adjudications":[{"case_id":"<opaque-case-id>","labels":["spacing_layout"],"rationale":"Specific reason for resolving this disagreement."}]}` entries for disagreements only. The adjudicator must not be either primary reviewer. The output records the two independent reviewer identities and whether each row arose from agreement or adjudication.

This workflow validates annotation completeness and split provenance only. It does not certify source eligibility, reviewer independence, heldout leakage, label quality, model performance, false alarms per page, or UI Health calibration. Those require separate audits and evidence before any EX1 scorecard claim. Review packets and completed gold labels are never public evidence.

## Heldout critic measurement

After independent human gold labels exist, create a private prediction JSONL from a specific UI Health rules or vision build. Include one row for every non-`uncertain` row in the frozen heldout split. A prediction must say `evaluated: true` or `false`; an explicit false value is an abstention, never a clean result. Evaluated rows include a private `page_key` that groups the same served page and viewport, an `evidence_ref` to an existing screenshot copied under the private run, the screenshot's SHA-256 digest, and zero or more predicted defect classes. Rows grouped to one page key must reference the same screenshot bytes. The scorer currently accepts validated PNG screenshots only; it checks chunk CRCs, compressed pixel data, scanline filters and exact file bounds. Do not fabricate screenshots or use heldout cases during tuning.

Keep the evaluation manifest, predictions, gold labels, corpus, screenshots and exact engine configuration under the same mode-0700 private run directory. Hash the prediction JSONL, screenshot bytes and configuration file. For vision, include the local model and prompt version. The evaluator joins exact frozen and gold membership, verifies all input digests and human-review provenance, and publishes only aggregates: scored coverage, abstentions, defect-instance recall, per-class precision/recall, false-positive findings per evaluated page and the share of evaluated pages with any false alarm. It deduplicates repeated page/class findings before computing false alarms per page. It refuses unknown/missing rows, missing or digest-mismatched evidence refs, altered split membership and unsupported labels.

Prediction row shape (private JSONL):

```json
{"instance_id":"<frozen-id>","split":"heldout_latest_30pct","page_key":"<private-stable-page-viewport-key>","evaluated":true,"evidence_ref":"evidence/<opaque-capture-id>.png","evidence_sha256":"<screenshot-sha256>","categories":["spacing_layout"]}
```

Evaluation manifest shape (private JSON):

```json
{
  "schema":"ui-health.ex1-critic-evaluation.v1",
  "prediction_schema":"ui-health.ex1-critic-predictions.v1",
  "frozen_corpus":"frozen-corpus.jsonl",
  "freeze_manifest":"freeze-manifest.json",
  "gold_labels":"gold-labels.jsonl",
  "gold_labels_sha256":"<sha256>",
  "predictions":"heldout-predictions.jsonl",
  "predictions_sha256":"<sha256>",
  "human_reviewers":["reviewer-one","reviewer-two"],
  "human_adjudicator":"third-reviewer",
  "engine":{"name":"vision","build":"<exact-build>","profile":"local-only","configuration_file":"engine-config.json","configuration_sha256":"<sha256>","model":"<local-model>","prompt_version":"<version>"}
}
```

Run `python3 scenarios/ui-health/scripts/evaluate-gold-ux-critic.py <private-evaluation.json>`. The tool intentionally does not accept the current candidate-only annotations as gold. No measurement is currently available: the frozen heldout split has no screenshots and no independent human gold labels.

## Correction terminal dispositions

Keep the disposition manifest private beside the frozen corpus. It references the exact freeze and gold-label files, including the gold-label file digest, and contains one terminal record for every row whose gold labels confirm a UX correction. The validator joins all frozen IDs to all gold IDs first, so omitting a confirmed row cannot produce a passing trace. `no_observed_defect` counts as excluded; `uncertain` stays deferred; neither can receive a correction disposition.

```json
{
  "schema": "ex1.correction-dispositions.v1",
  "freeze_manifest": "freeze-manifest.json",
  "frozen_corpus": "frozen-corpus.jsonl",
  "gold_labels": "gold-labels.jsonl",
  "gold_labels_sha256": "<sha256 of private gold-label JSONL>",
  "human_reviewers": ["reviewer-one", "reviewer-two"],
  "human_adjudicator": "third-reviewer",
  "dispositions": [
    {
      "correction_id": "synthetic-opaque-id",
      "kind": "enforced",
      "checks": [
        {
          "rule_id": "standard_rule_name",
          "source": "scenarios/ui-health/api/internal/.../rule.go",
          "test": "scenarios/ui-health/api/internal/.../rule_test.go",
          "test_name": "TestRuleReportsTheViolation"
        }
      ]
    },
    {
      "correction_id": "synthetic-declined-id",
      "kind": "declined",
      "owner": "ui-health",
      "reviewed_on": "2026-11-15",
      "rationale": "The request conflicts with an approved shared interaction contract."
    }
  ]
}
```

Run `python3 scenarios/ui-health/scripts/validate-correction-dispositions.py <private-dispositions.json>`. It verifies corpus and gold-label completeness/digests, exactly one terminal outcome per confirmed correction, live source references, and an exact named regression test whose assertion compares the reported finding `Code` to that stable rule ID. A string mentioning the ID plus an unrelated assertion is rejected. It prints aggregate counts only; evidence IDs, source text, screenshots, and rationale never reach stdout. The fixture suite attacks omitted/duplicate rows, changed frozen inputs, proposed or vague dispositions, comment-only source/test references, and unrelated assertions.
