---
name: video-studio-roblox
description: Direct an original Roblox Studio story with an editable cast, set, performance and camera plan.
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "film", "roblox"]
  icon: "film"
  status: "active"
  revision: 1
  createdAt: "2026-12-21T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["video-studio", "prompt-manager"]
    commands: ["video-studio", "ffmpeg", "ffprobe"]
  origin:
    kind: "authored"
---

# Direct a Roblox film

Read `runs/roblox-third-knock/README.md` and `knowledge/ROBLOX-CREATIVE-CONTROL-REVIEW-2026-12-08.md` under `~/.vrooli/research/topics/ai-video-production-and-funnels/` when available. The operator rated The Third Knock 1/10 for story, duration, voices and characters. Build a new story around the requested topic. Compare two openings and give the chosen one enough time to show motive, decision and consequence.

1. Read `tools/roblox-production/README.md` and `tools/roblox-production/CINEMATIC-TAKE.md`. Check `resource-roblox-studio status`. Build an editable local place with Rojo and open it in a signed-in Studio session. If unavailable, deliver the place and identify the missing capture evidence.
2. Block an original cast and set. Record rig proportions, key poses, gaze targets, impact frames and reaction holds. Audition two voice readings against one difficult acted exchange. Watch muted for intent and listen blind for believable turn-taking. Rework confusing beats before extending the scene.
3. Script camera marks in `CinematicTake.luau`. Rehearse in Play and verify sightlines across cuts. On the Wine desktop select the authorized viewport with the toolkit's `./record --check --portrait 0xWINDOW` for portrait footage. Confirm the selected crop excludes other windows. Capture with `./record`, retain raw takes and run `./slate-trim` per the guide. Check the first action and last reaction survive trimming.

Deliver editable sources, a clean master, separate timed text and asset overlays with frame or subject anchors, and a standalone cover. Inspect every crop at playback speed with audio and captions enabled. Decode the export with FFmpeg, check duration and streams with ffprobe, and attach take IDs, rights, timing, defects and exact-version evidence to the production. Keep the cut private for operator review.
