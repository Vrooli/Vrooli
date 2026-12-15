# Vega signal, revision 1

This is a local qualification of one archived design. The original source and export are in the operator’s private Vega work folder, archive/rive-lab-v7.zip. The source art.js has SHA-256 77dd5a4e543b23447e24d7aa2b58ac0aa60cff0766061a4afad933d83a389cb4. Its signal scene contains vector geometry and animation tracks only. No external assets, fonts, scripts or output events are required. Keep the source archive private. Distribution rights and a reusable library master still require review.

The installed @rive-app/canvas 2.55.1 package supplies both JavaScript and WASM. The runtime license is in public/licenses/rive-canvas.txt. The approved byte lengths and SHA-256 hashes in signal.ts are checked before loading. Run the signal.test.ts regression against installed assets after any change. Replace the runtime, hashes and art together.

ResourceFocus owns the exact reading, warning line, text and SVG. The optional canvas is clipped to the same percentage. The signal artboard has a Motion state machine with a single legacy Boolean input named active for elevated speed. Retire this adapter when an authored data-bound export replaces the archive. No motion event changes monitoring or authorizes an action.

Use the gauge motion control in Tools or Controls to disable playback. A fresh launch with ?motion=off starts without requesting motion assets. Reduced motion, forced colors, unavailable integrity checking and failed loads preserve the independent SVG. Re-entering the viewport or remounting the page retries failed loads.

Visible ambient playback rests on its last frame after 15 seconds without interaction. Pointer, keyboard, wheel, focus, resize and transitions into or out of elevated status resume it. The DOM reading, SVG arc, clipping mask and sampling remain live. The renderer uses one inactivity timer. Hidden, covered and reduced-motion views still release the player.
