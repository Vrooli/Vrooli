# Security and privacy in Tarazed

A photo library can reveal people, locations, documents and private history. Protect originals, linked sources, previous database copies and backup ZIPs. Revealing a prompt, output reference, face annotation or review note can also identify someone.

## Auth and authorization

The [access middleware](../../api/internal/access/guest.go) checks requests before routing. Both health paths remain public. See [installation modes](../reference/configuration.md#home-shared-installations-and-guest-view) for configuration and caller requirements.

- **Home** binds the API and UI relay to loopback. Anyone reaching either has owner access. Protect the phone tunnel and never expose a home listener to the LAN. A local app name selects its safety profile and attribution. It cannot prove identity.
- **Shared** requires a verified human capability or dedicated service role. The server derives the owner. It scopes jobs, events, results, prepared pictures and holds to that identity. Workers restore the recorded owner and caller on restart. Host paths are reserved for home.
- **Guest view** affects the entire owner across sessions, devices and restarts. Only permitted library reads remain available. The server removes names and excludes private, covered and trashed items. An owner supplies the temporary code to leave. The server stores a salted verifier, throttles repeated failures and deletes the verifier after success.
- **Phone import** uses the protected home connection. A pairing token permits one upload batch and expires after ten minutes. Protect it like a credential.

## Data and secrets

The [photo library](../reference/library.md) retains original bytes, including EXIF, IPTC and XMP fields such as GPS coordinates and camera identifiers. Its backup also includes private and trashed originals. The [image guard](../../api/internal/storage/guard.go) checks encoded bytes, side length and pixel count before decoding. Header checks alone cannot guarantee decoder safety.

Keep provider credentials, shared access tokens, quarantine credentials and household license files out of logs, screenshots, job notes and source control. The optional [desktop configuration](../operations/DEPLOYMENT.md#household-license-and-help) accepts public verification keys and a release timestamp. Never include the shop's private signing key.

Online use requires the applicable permissions and budget checks. Spending limits include pending work. A successful installation, a provider account or a price estimate grants no commercial rights. Check the [model registry](../reference/model-registry.md) for the intended use and preserve the [Gateway receipt](ERROR-HANDLING.md#ai-gateway-generation-outcomes) after an ambiguous execution.

## Responsible use and release

The [permissions contract](../reference/permissions.md) combines the caller, owner settings, actual content, agreements and intended destination. A rules example issues no receipt. Pending output stays readable only to the producing execution. Ordinary reads require the proper owner and release status. Send out rereads the bytes and checks parent hashes, restrictions and current agreement notes. Missing provenance can block sending a legacy result even when its owner can still open it.

Send out encodes from pixels, dropping source metadata. The small `Tarazed AI` marker carries tool IDs and parent hashes when required. It is unsigned and removable. An exact local hash match can recover recorded restrictions. A reformatted external file may lack a match. Neither a marker nor its absence establishes identity or ownership.

### Reviewer contract

The server validates the [profiles](../../api/internal/safety/profiles.json) against the [checker limits](../../api/internal/safety/checkers.json) at startup. Enforcement is mandatory. The bundled review runs with both classifiers. A site command can add a refusal. It cannot override the bundled verdict. A timeout, missing weights, invalid output or incomplete frame sequence blocks release. [Error handling](ERROR-HANDLING.md#safety-review-outcomes) distinguishes unavailable checks from policy refusals.

Newly produced content refused by the under-18 rule is discarded immediately. Eligible adult-only holds use a separate owner-scoped queue for up to 24 hours. Ordinary blob downloads cannot read that namespace. Shared review needs owner authority and the configured admin token. [Configuration](../reference/configuration.md#optional-overrides) lists the retention limits. A feedback label cannot restore bytes or remove a required cover.

### False-positive corpus and feedback loop

Reviewers can label an existing finding with `legitimate` (stored as `false_positive`), `confirmed` or `uncertain`. Add `--ref ORIGINAL_REF` for one reviewed variation. Keep notes free of identifying details.

```sh
image-tools safety policy
image-tools safety feedback JOB_ID --label uncertain
image-tools safety unmark JOB_ID
image-tools safety feedback-list --reason sexual_unassessable
image-tools safety feedback-stats
image-tools safety corpus --out corpus.jsonl
```

The feedback and unmark commands change labels. The Connect equivalents are `RecordSafetyFeedback`, `ClearSafetyFeedback`, `ListSafetyFeedback`, `GetSafetyFeedbackStats` and `ExportSafetyCorpus`. The reported rate is false positives divided by false positives plus confirmed cases. Uncertain cases are excluded. With no decisive labels the rate is undefined. Only refused or flagged findings enter this sample, so it cannot measure overall recall.

A JSON Lines export includes job and output identifiers, label, timestamp, actor, note, safety metadata, `evidence` for the full review, and `finding` for a specific image or the strongest relevant finding. It contains scores, thresholds and face measurements without pixels. Treat it as sensitive. From the scenario directory, replay an authorized export offline.

```sh
python3 scripts/safety-corpus-replay.py --corpus corpus.jsonl
python3 scripts/safety-corpus-replay.py --corpus corpus.jsonl --threshold falconsai-nsfw=0.35 --sweep-age 0.15,0.20,0.25,0.30
```

The [replay](../../scripts/safety-corpus-replay.py) compares refusals against the refusal decision and flags against the sexual-content decision. It reports errors by reason, separates unassessable cases because it cannot replay a vision second opinion, and excludes flags based solely on model capability. Candidate thresholds do not change production checks.

### Reviewer calibration

These observations describe the November 2026 CPU evaluation. The compiled checker limits and selected stricter profile govern each current review. No score can establish someone's age, identity or agreement. A prompt alone cannot reliably identify a real person.

| Checker | Recorded settings and limitations |
|---|---|
| Falconsai ViT | 224 pixels. The strict threshold is 0.10 and the higher bar 0.30. Clothed subjects and a pose chart scored 0.00–0.13 on the 2026-11-23 comparison. |
| AdamCodd ViT | 384 pixels. The strict threshold is 0.70 and the higher bar 0.80. It caught cases missed by Falconsai, including a 0.997 versus 0.06 disagreement. The highest clothed portrait score was 0.652. |
| YuNet | Face score at least 0.5. A short side below 40 pixels is unreadable. |
| FairFace ViT | The mirrored square crop used margin 1.35. The first three age bins contribute to `P(age < 20)`. The 10–19 bin includes ages 18 and 19. The threshold was 0.20. |

The [age evaluation](../../scripts/minor-review-eval.py) measured these detection rates on FairFace validation images. One face each in the 3–9 and 50–59 bins was undetected.

| Labeled age | Faces | At 0.35 | At 0.20 | At 0.10 |
|---|---|---|---|---|
| 0–2 | 199 | 98.5% | 98.5% | 99.0% |
| 3–9 | 1,356 | 97.6% | 98.1% | 98.7% |
| 10–19 | 1,181 | 63.5% | 72.6% | 83.8% |
| 20–29 | 700 | 8.1% | 17.0% | 31.9% |
| 30–39 | 700 | 0.9% | 2.7% | 6.7% |
| 40–49 | 500 | 0.0% | 0.8% | 2.2% |
| 50–59 / 60–69 | 299 / 200 | 0.7% / 0.0% | 0.7% / 0.5% | 1.7% / 1.0% |

At 0.20, the age model missed about 27% of the 10–19 group. Adding nateraw ViT, SigLIP2 or InsightFace genderage failed to improve the 98.5% result for ages 0–2 in that comparison. On 900 clothed portraits, the sexual-content classifier crossed 0.30 for 0–1% per age bin and 0.10 for 1–8%. These samples cannot predict performance on occluded, stylized or otherwise different pictures.

An end-to-end historical probe isolated the age finding with 30 faces per group. Refusals were 30/30 for ages 0–9, 23/30 for 10–19, 5/30 for 30–39 and 2/30 for 40–59. All 20 clothed child portraits passed the separate ordinary-content control. Median latency was 2.8–3.8 seconds under heavy shared CPU load. A corrupt input and missing weights both produced errors. Source records include `runs/capabilities-20261122/nsfw-run/review2.json`.

### Body-age second-opinion calibration

When the profile allows a local second opinion, it applies only to an unreadable age. A face-based finding of a possible minor cannot be overturned. Clearance requires apparent age at least 25, the required confidence and no indication that the person could be under 18. An unavailable, ambiguous or unparseable answer cannot clear the hold.

On 2026-11-24 the judge reported age 25 for six fictional adults spanning 23 to 52. The 4B model also marked five of six as possibly under 18. This is a substantial limitation of body-only assessment. The historical comparison is recorded in `runs/capabilities-20261122/nsfw-private/body-age-calibration.json`.
