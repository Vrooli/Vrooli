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

Run `luau tools/roblox-production/test_cinematic_take.luau` from the repository
root to check the delayed-render slate transition, rehearsal input, and cuts.
