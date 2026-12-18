# Device Control · Design B, second pass

Open [Devices](devices-v2.html) in a browser. This offline interaction study uses sample data and in-memory state. Refresh to reset. No services, discovery, credentials, permissions, input capture, recording or automation run. Do not enter secrets. The bundled dashboard image demonstrates the last-screenshot treatment. Other device images are procedural artwork. Numbers in the prototype are illustrative.

## Walkthrough

| Start here | Try this | Production behavior still required |
|---|---|---|
| [First launch](devices-v2.html#welcome) | Try an emulator or explore samples | Keep examples separate from real inventory. Distinguish empty, discovery pending, offline and permission denied. |
| [Connection](devices-v2.html#connect) | Compare browser, display, phone, TV and emulator routes. Try trouble recovery. | Resolve available host and OS, eligibility, missing dependencies, download size, progress, cancellation, permission denial and reconnect. Never prompt for desktop access to connect a tab. |
| [Emulator](devices-v2.html#emulator) | Choose a profile, image and name, then review access | Check hardware acceleration, disk space, image license and host availability. Preserve snapshots. Never wipe user data implicitly. |
| [Devices](devices-v2.html) | Use the ellipsis to switch cover modes. Resume a stopped emulator. | Redact previews before storage. Label stale images with time. A static illustration cannot indicate a live stream. Private covers should survive reconnection. |
| [TV](devices-v2.html#tv) · [Gamepad](devices-v2.html#gamepad) · [Mappings](devices-v2.html#hardware) | Switch input modes, pair a simulated controller, remap and test a button | Scope mappings to controller and surface. Detect disconnects, stuck keys, focus loss and unsupported operations. Show local input feedback separately from confirmed device response. Remote-only devices need an art cover. |
| [Live](devices-v2.html#live) | Take control, record, stop, inspect stream health and network interruption | Verify authority before any dispatch. A disconnect cancels held input. Resume the existing session and wait for a current frame before enabling control. |
| [Review](devices-v2.html#review) | Inspect the changed checkout button, open a repair draft and test it | Synchronize real video, actions and semantic evidence. Retain the failed run. Require review before risky replay. |
| [Programs](devices-v2.html#programs) · [Editor](devices-v2.html#editor) | Insert a branch, add a parameter, test and save a version | Preserve existing BAS and Device Control formats. Support multiple surfaces, secrets by reference, validated runs, schedules, rollback, shared ownership and source review. |
| [Settings](devices-v2.html#settings) | Explore 11 groups, including privacy and agent access | Resolve scope and inherited policies. Clearly separate organization, host, device and personal preferences. Support deletion, export and access review. |

## Design boundaries

The four main destinations stay stable. Desktop has a persistent side panel during control. Phone uses bottom navigation and stacks the remote beneath the preview. Test a collapsible preview for TV and gamepad use before implementation. Keep technical diagnostics secondary. Provide keyboard focus, screen-reader names, reduced motion and accessible large targets in production.

The design demonstrates selected scenarios. Sample recordings use fixed imagery and templates. Settings illustrate controls without applying policies. Controller mapping uses simulated input. Android is the detailed mobile setup path. iOS pairing, enterprise roles, real identity and billing, CI configuration and multi-surface orchestration need separate designs. Do not infer a working capability from a visual affordance.
