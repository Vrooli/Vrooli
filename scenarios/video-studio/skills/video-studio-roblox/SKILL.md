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
  revision: 3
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

Run `video-studio library-reviews --json` and match the kit, clip and revision before applying feedback.

The December 21 kit review says the characters and world failed to read as Roblox. The rejected cut already used Studio Play. Keep the capture path and replace the cast and staging. Treat the toolkit town as a camera test. Start with Studio avatar rigs (R15 or R6 as the story calls for), distinct hair and clothing silhouettes, expressive faces and articulated hands or arms. Stage a two-shot with a foreground clue, a reacting partner and a furnished background. Let one character notice the clue before the other. Light the eyes even in a night scene.

Before extending the shoot, run `python3 tools/media-production/game_rehearsal.py compare TARGET.png PLAY.mp4 sheet.png 1 3 5` (Python with Pillow). Choose actual setup, contact and reaction times. Use the topic's `knowledge/references/bellhollow-3260.png` for framing and a rights-appropriate complete story in the chosen format for motion. Compare the sheet at phone size. Can a viewer identify the game without labels, distinguish both people and follow the change in gaze? Restage any miss before dialogue or effects. Keep reference imagery private and out of deliverables.

1. Read `tools/roblox-production/README.md` and `tools/roblox-production/CINEMATIC-TAKE.md`. Check `resource-roblox-studio status`. Build an editable local place with Rojo and open it in a signed-in Studio session. If unavailable, deliver the place and identify the missing capture evidence.
2. Block an original cast and set. Record rig proportions, key poses, gaze targets, impact frames and reaction holds. For dialogue, audition two voice readings against one difficult acted exchange. Watch muted for intent and listen blind for believable turn-taking. Rework confusing beats before extending the scene.
3. Script camera marks in `CinematicTake.luau`. Rehearse in Play and verify sightlines across cuts. On the Wine desktop select the authorized viewport with the toolkit's `./record --check --portrait 0xWINDOW` for portrait footage. Confirm the selected crop excludes other windows. Capture with `./record`, retain raw takes and run `./slate-trim` per the guide. Check the first action and last reaction survive trimming.

Deliver editable sources, a clean master, separate timed text and asset overlays with frame or subject anchors, and a standalone cover. Inspect every crop at playback speed with audio and captions enabled. Decode the export with FFmpeg, check duration and streams with ffprobe, and attach take IDs, rights, timing, defects and exact-version evidence to the production. Keep the cut private for operator review.

For a kit showcase follow “Deliver a game kit film for private review” in `tools/media-production/README.md`. Run `python3 tools/media-production/kit_delivery.py --help` and check the registered clean version before attaching its screening, SRT and cover. Inspect the actual Library playback and prior sample ratings. Report any test you could not run.

For a wordless story, select `roblox-visual-story` and give each turn a visible choice and an audible consequence. Try the first exchange with environmental sound alone and with the theme entering early. Time SDH captions to the selected mix. Check both faces and the moving prop at the edges of every crop. For a two-shot with lateral movement, rehearse a square frame alongside portrait. See “A clean two-shot on Wine” in the take guide for ellipsoid meshes, chat focus and the in-game cursor. Inspect a decoded frame before trusting a recorder flag.

Check motion on a busy rehearsal and the final export with `python3 tools/media-production/game_rehearsal.py cadence take.mp4`. Inspect flagged gaps in context. See “Inspect motion before extending a take” in the media production README for recovery.

Check the clean motion before extending a software-rendered Play recording. If Studio repeats pictures, use the take guide's playbackSpeed option, the recorder's --recoverable mode and a matching post-production time conversion. Compare the decoded gesture, shot boundaries and audio sync against the original. Record any source substitutions with exact times.
