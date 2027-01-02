# Conversation portrait

The local v7 study export comes from prompt-manager-rive/study7/agent.riv. Treat this artwork as a development fixture pending an editable master and release clearance. The Rive runtime license covers the runtime. Public license notices live under public/licenses.

The renderer consumes one boolean from the conversation. The text status remains authoritative. Motion.active uses the study's legacy input API in bindActivity. Replace that binding when an approved view model is available. Keep the binary length and SHA-256 checks paired with the pinned export and Canvas package. Never fetch a remote substitute.

Run `node scripts/world-smoke/portrait.mjs /tmp/pm-portrait` from the UI directory with local Chrome. The isolated browser checks painted pixels, offscreen cleanup, reconnect, repeated mounts, reduced motion, `?motion=off`, and missing or damaged resources. It simulates run state. A single mounted canvas does not establish a memory budget.

## World integration

The selected island actor and the verified profile use the same portrait as chat. Covered world surfaces release the player while dialogs are open. A retained or uncertain owner gets resting artwork. Working poses require live execution evidence for the selected membership. Settings → Appearance controls portrait motion and the landscape for this browser. System reduced motion and forced colors take precedence.

Run `node scripts/world-smoke/portrait-world.mjs <private-directory>` from the UI with the scenario running. Set PM_UI_PORT to use a known local port. The check uses the first live island member, so it requires a healthy stream and a member with an accessible profile and chat. It opens chat without sending anything. Keep live roster captures private.
