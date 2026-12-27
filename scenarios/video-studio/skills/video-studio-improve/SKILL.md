---
name: "video-studio-improve"
description: "Run Video Studio's self-improvement loop from the routed worklist: turn open film findings, untrusted film critics and unassessed cuts into a fixed generation route, edit decision or new master."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "film", "improve", "review", "assessment", "hillclimb", "self-assessment"]
  icon: "film"
  status: "active"
  revision: 1
  createdAt: "2026-12-17T00:00:00Z"
  updatedAt: "2026-12-17T00:00:00Z"
  requires:
    scenarios: ["video-studio", "prompt-manager"]
    commands: ["python3 tools/assessment/assessment.py", "video-studio", "prompt-manager skill read"]
  origin:
    kind: "authored"
---
## Practice focus: Video Studio improvement

Improve the film and the capability that made it. `tools/deliverable-records` owns every judgement; `tools/assessment`
turns those into one number per master and a worklist routed to the owner to change. Read
[the assessment model](../../../../tools/assessment/README.md) once.

### Focus and scope

Start with `video-studio review-queue --purpose concept --json`. Pick a standalone film and its exact cut, then check the worklist for the same version. A style showcase can improve the route. A comparison, raw capture or opening can answer a question. Neither counts as another film or an advance of its master. Keep revisions under the same concept ID. Supply `--purpose concept`, `--purpose showcase` or `--purpose supporting` when creating a work. Record the responsible producer and generation manifest with each cut, including known models by task in the manifest. Leave unknown attribution explicit.

Change the owner a finding names: a `skill` (the craft-review guidance), the `video-studio` engine and its quality
resolution loop, or the `process` that composed the film. Do not re-edit a master by hand when the finding is about the
route that produced it. Improve the film and the route.

Before planning a production revision, run `video-studio quality prompt --production ID` and follow its research setting and creative posture independently. Keep local research offline. When research is disabled, flag gaps in the supplied materials. Save research evidence and decisions in `guidance.references` with the cut. Use library examples to inform the commissioned film.

For library batches and revisions across styles, captions, kits, skills, studies and formats, follow [video-studio-library](../video-studio-library/SKILL.md). For a format-only showcase commission, run `video-studio showcases --count 3 --json`. Follow the batch action on each format. Request review for unscored exercises and revise weak cuts on the same work. Use `video-studio quality prompt --posture adaptive --format KEY` for the next brief. Inspect the cited exact versions before reusing a choice. Record task-to-model credits using `create-version --models` and refresh the quality snapshot with `video-studio quality sync --version-id ID`. Report showcase coverage and concept progress separately.

### Production assets and game films

For an original game story select the Video Studio kit at commission time with `--game minecraft` or `--game roblox` on `video-studio productions create`. Inspect the game skill in the resulting prompt. For a new game route, prove the recording method on one scene and retain the editable world, camera directions and take IDs. A prior example can demonstrate a tool even when the operator rejected the film.

For each film retain the clean picture, timed layer manifest, editable caption cues and separate cover artwork. Label extracted frames as storyboard evidence or cover candidates. Identify each overlay's asset, timing, anchor, style and destination overrides. Verify one crop by tracking a source landmark and a second by checking caption bounds and word timing. Review the downloaded composite with sound, compare it to the preview and check for duplicate burned-in text. Preserve exact source and export digests. Evaluate covers at feed size independently of the film. Test changes to caption style, voice and story separately.

### Setpoint

Every active master carries a confident number, and every unassessed cut has a critic run on it. A run that graduates
no new master and changes no route file has moved nothing.

### Sensors

```sh
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> worklist --json
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> assess --json
python3 tools/assessment/assessment.py --runtime-home ~/.vrooli index --json          # every managed video, by owner
python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run  # run the declared checks
python3 tools/review/review_reader.py --studio video-studio list                    # the reviewable masters, with their numbers
```

The worklist is the sensor. `run` executes the declared mechanical checks (the bytes floor; the studio's own captions,
duration and audio checks when it declares them) and records their readings, so a cut moves off *unassessed* with no
operator. A film critic is `critic:film-viewer-v1`; the technical checks record the measured conformance as their
`score` and `pass_at`.

### The loop

0. Run the declared mechanical checks first so the worklist reflects them:
   `python3 tools/assessment/assessment.py --topic ~/.vrooli/research/topics/<topic> run`.
1. Read the worklist. Take the highest `severity` row whose owner you may change.
2. If the finding is `operator open problem`, produce a new cut and register it, then record the owner disposition with
   `applied_version`.
3. If the finding is `mechanical check failed`, fix the check's owning route (the timeline builder, the caption pass,
   the audio pass) so the next master passes.
4. If the finding is `candidate has no sensor number`, run the film critic or the technical checks and register the
   result as a `critic:` verdict with an `aspect` such as `story`, `pacing`, or `sound`.
5. If the finding is `critic below the trust floor`, calibrate on operator orderings or planted defects.
6. Re-run the worklist. A row that remains is evidence, not success.

### Curation moves

- A recurring craft defect belongs in the craft-review skill or the quality resolution loop, not in one film's cut.
- Keep the master and its playback copy pinned; a review reads the recorded digests, not a re-encode.
- A new format or genre is data: add a `kind`, a sensor and an owner before the first master.
- To raise the studio's whole capability (reference channels, styles, formats, kits, adapters),
  use [video-studio-capability](../video-studio-capability/SKILL.md); that loop changes the
  records that generate films, not one film's cut.

### Evidence and stop rules

- Evidence is a new registered master, a changed route file with its diff, or a declared sensor.
- The maker never marks its own fix verified: re-running the worklist re-derives the state.
- A climb in a research topic reads the same records through `model_collectors/deliverables.py`; do not write a second
  ledger. When the fix belongs to another scenario, route it there and stop.
