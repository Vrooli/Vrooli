---
name: video-studio-minecraft
description: Direct and record an original Minecraft experiment or story in a Java client.
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "film", "minecraft"]
  icon: "film"
  status: "active"
  revision: 3
  createdAt: "2026-12-21T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["video-studio", "prompt-manager"]
    commands: ["video-studio", "ffmpeg", "ffprobe"]
  origin:
    kind: "authored"
---

# Direct a Minecraft film

Start from the requested topic, audience and destination. Sketch two distinct openings. For an experiment, write a prediction and the visible event that could disprove it. For a story, give the actor a choice with a visible consequence. Pick the opening whose first silent second makes the question clearest.

Run `video-studio library-reviews --json` and match the kit, clip and revision before applying feedback.

The December 21 kit review praised the setting and flagged flat delivery and awkward pauses. Preserve the world while testing sound. Before finalizing the cut, record two readings of the same setup and reversal against the same action. Try deadpan confidence interrupted by the failure and mounting excitement cut short by it. Keep the character consistent. Mark the visible surprise, stressed word and first reaction on one timeline.

Before mixing, run `python3 tools/minecraft-production/check_voice_joins.py placements.json` on each speaker’s ordered list of clips with `id`, `at` and post-trim `duration` in seconds. Review negative gaps against the picture. See the toolkit README for a worked reversal.

Run `python3 tools/media-production/game_rehearsal.py pauses dialogue.wav` (Python with Pillow) on each isolated voice stem. Listen across the reported gaps (at least 180 ms below −35 dB), including line tails joined to the next lead-in. Preserve anticipation that lets the viewer see a result. Reperform misplaced emphasis, clipped breaths or uniform line breaks. Compare blind at matched loudness, then replay with picture, music and effects on a phone. Retain the winning take ID, alignment, rejected alternative and a timecoded reason. Silence alone cannot measure acting.

1. Read `tools/minecraft-production/README.md` and `resources/pumpkin/README.md`. Use a private world with the matching Java client and a licensed session. Confirm the client sees the staged action before planning a long recording. If unavailable, retain a labeled rehearsal and report the missing prerequisite.
2. For grid experiments, run `python3 tools/minecraft-production/board_rehearsal.py EXPERIMENT.json` with the README's starts and checkpoints. Compare predicted events to the visible take. Inspect `record_chicken.py` and `record_village.py` in that toolkit for blocking and camera paths. Adapt them to new staging. Establish scale, preserve screen direction and hold the result long enough to count it. Review a continuous action at phone size before adding cuts.
3. Use the toolkit's `vertical_edit.py` for a portrait framing trial. Check first visible action against source frames because the server clock can lead the picture. Watch for HUD, stalls, occlusion and cues covering the actor. Reframe or reshoot when the action is ambiguous.

Under `~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/`, read `AV10/evidence/minecraft-cart-youtube-shorts-v2/cut-review.md` for timing and `AV10/evidence/minecraft-cart-tiktok-v1/caption-defect-review.md` for clipping. Those private tests establish neither footage rights nor a quality target.

Deliver editable sources, a clean master, separate timed text and asset overlays with frame or subject anchors, and a standalone cover. Inspect every crop at playback speed with audio and captions enabled. Decode the export with FFmpeg, check duration and streams with ffprobe, and attach take IDs, rights, timing, defects and exact-version evidence to the production. Keep the cut private for operator review.

For a kit showcase follow “Deliver a game kit film for private review” in `tools/media-production/README.md`. Run `python3 tools/media-production/kit_delivery.py --help` and check the registered clean version before attaching its screening, SRT and cover. Inspect the actual Library playback and prior sample ratings. Report any test you could not run.

Check motion on a busy rehearsal and the final export with `python3 tools/media-production/game_rehearsal.py cadence take.mp4`. Inspect flagged gaps in context. See “Inspect motion before extending a take” in the media production README for recovery.
