# Scripted camera takes in Roblox Studio

`CinematicTake.luau` shares the camera, pose timeline and on-screen slate from
The Third Knock. Its full-window pre-roll keeps the first picture hidden until
the camera and actor poses have rendered at scene time zero. This avoids the
early trim point observed with the first pre-roll implementation. [Vrooli agent rules R8 and R10](../../docs/agent-system/RULES.md)

Copy `CinematicTake.luau` next to your episode's LocalScript and map both under
`StarterPlayerScripts` in the episode's Rojo project. Keep that copy with the
episode so its source can be rebuilt independently.

```json
{
  "name": "Episode",
  "tree": {
    "$className": "DataModel",
    "StarterPlayer": {
      "StarterPlayerScripts": {
        "Episode": { "$path": "episode.client.luau" },
        "CinematicTake": { "$path": "CinematicTake.luau" }
      }
    }
  }
}
```

After creating the set and actors, hand the take to the module.

```luau
local CinematicTake = require(script.Parent:WaitForChild("CinematicTake"))
local V = Vector3.new

CinematicTake.mount({
    {
        endsAt = 2.2,
        eyeFrom = V(2.15, 2.84, -2.50),
        eyeTo = V(1.97, 2.72, -2.71),
        targetFrom = V(.99, 2.48, -4.77),
        targetTo = V(1.01, 2.49, -4.80),
        verticalFov = 41,
    },
}, function(sceneSeconds, shotIndex, easedFraction)
    -- Update actor poses and practical effects for this exact scene time.
    -- Return a Vector3 here if a cue should offset the camera eye.
end)
```

Each shot ends at an absolute scene time in seconds. The next shot begins
at that same boundary with its own opening keyframes. The last boundary is the
take's length and switches the picture to black. Inside each shot the camera
uses smoothstep interpolation. Use the same `sceneSeconds` for actors, lighting,
and other story cues. The callback runs during render, so create and load scene
assets before mounting and keep the callback synchronous.

Build with `rojo build default.project.json --output /tmp/episode.rbxlx`, open
the place in Studio, enter Play, and focus the viewport. Press **P** to start
or restart from the opening frame. Press **R** to return to the pre-roll slate.
For the timing settings used by [the viewport recorder](README.md#align-a-take-to-a-visual-slate),
hold the slate for at least half a second after recording starts, then press
**P** once. Pass the full Play viewport to the recorder's `--viewport`.
By default the slate follows the recorder's centered `--portrait` crop. For
a full viewport take, omit `--portrait` and pass `{ portrait = false }` as the
third argument to `mount`. Use `slate-trim` to get the take's first picture timestamp.
If Studio moves the picture within a manual viewport crop, inspect a slate frame
and pass `--sample-region WIDTHxHEIGHT+X+Y`. Choose a horizontal stripe whose
left and right halves are fully inside the magenta and cyan tiles.

Run `luau tools/roblox-production/test_cinematic_take.luau` from the repository
root to check the delayed-render slate transition, rehearsal input, and cuts.

## Repeatable capture without a gameplay keypress

Pass `{ rollAfterSeconds = 8 }` to `mount` in a capture build. Start
recording before Play. The slate stays visible for the delay, then the first
clear rendered frame starts the scene clock. Press **P** to roll sooner or
**R** to cancel the automatic start and reset to the slate. The default
interactive build waits for **P**.

## A clean two-shot on Wine

One Red Umbrella exposed three failure modes in Play.

* A Ball part can collapse a broad, shallow canopy into separate round beads. For an ellipsoid use a block Part sized to the bounding box with a SpecialMesh of type Sphere. Test the assembled silhouette from above and below.
* The upper left of the viewport can accept chat input even when the HUD looks hidden. Click the center of the picture once to focus. Park the mouse outside the capture but inside the viewport before R and P. Studio can draw its own cursor even with FFmpeg mouse capture disabled. If a chat message or cursor appears, reset and record a new take.
* Follow both characters and the prop through the edges of the final crop. If the portrait cut loses a reaction, widen the camera or retain a wider take for a square release. When recording more than the intended crop, pass the slate's measured rectangle within the recorded image to slate-trim --sample-region. Trim before cropping away the marker.

File → Open can start a second Wine process. If the previous place is still rendering, stop its Play session and close the place you own before opening another. Retain any user sessions. Verify the place name and viewport geometry again after a relaunch.

## When the renderer misses frames

A 30 fps capture can contain repeated pictures when Studio renders more slowly. Record the same rehearsal twice and compare the motion. For the slower take pass `{ playbackSpeed = 1/3 }` as the third argument to `mount`. Supported values are greater than zero and at most one. The default is one. This scales the shared camera and pose clock. It leaves the pre-roll delay and slate alone.

For a 78-second short, record at least 234 seconds of scene time in addition to the slate and a few seconds of handles. Drive rain, gestures, moving lights and other cues from the callback time. Independent Roblox physics, animations and sound continue at their normal rate. Add the normal-speed sound and captions in post.

For a 30 fps source recorded at one-third speed, preserve the first clear frame and take every third picture. Reset timestamps to 30 fps. Measure the slate before cropping it away. The example assumes the slate matches the default sample coordinates.

```bash
start=$(./slate-trim slow.mp4) || exit 1
ffmpeg -n -ss "$start" -i slow.mp4 -i mix.wav -t 78 \
  -vf "select='not(mod(n,3))',setpts=N/(30*TB)" \
  -c:v libx264 -crf 16 -pix_fmt yuv420p -c:a aac -b:a 224k aligned.mp4
```

Compare identical final crops and durations. Run the following on each clean cut and compare the retained frame count. It estimates picture changes and can count compression noise or omit subtle motion. Inspect the fastest gestures, distant faces and edits separately. Check sound sync again near the end.

```bash
ffmpeg -hide_banner -i aligned.mp4 -vf mpdecimate -fps_mode vfr -an -f null -
```

Use the recorder's `--recoverable` flag for long captures. One Red Umbrella's first 242-second recording was interrupted after about 175 seconds, before the MP4 index was written. The retained footage required a separate recovery pass. On this cut the 30 fps motion comparison retained 1,133 of 2,340 pictures at real-time speed and 2,106 after the slower capture and edit. The latter includes a nine-second section from the original capture. Match the whole performance again on a short test before budgeting a full retake.
