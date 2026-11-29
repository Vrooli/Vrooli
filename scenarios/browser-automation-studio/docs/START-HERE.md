# Start Here

Browser Automation Studio owns visual workflow authoring, recorded browser interaction, deterministic replay evidence, and automated end-to-end validation for Vrooli scenarios.

## Set up browser capture locally

Run `vrooli scenario status browser-automation-studio`. If the scenario is
stopped, run `vrooli scenario start browser-automation-studio` and wait for a
healthy result. The scenario manages its Playwright driver and browser.

Capture a self-contained local page to verify that the browser can render and
produce a PNG. The capture uses an isolated browser session with network access
disabled for the local file.

```bash
capture_dir=$(mktemp -d)
cat > "$capture_dir/capture-smoke.html" <<'HTML'
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<title>BAS capture smoke test</title>
<h1>BAS capture smoke test</h1>
</html>
HTML
git-control-tower ux-capture --file "$capture_dir/capture-smoke.html" \
  --width 800 --height 600 --artifact-kind pixels \
  --artifact-output "$capture_dir/screenshot.png"
```

Open `screenshot.png` in that directory and confirm that it shows the heading.
The capture manifest also identifies the frozen HTML and structural outline.

For a running scenario page, use `git-control-tower ux-capture --scenario
<slug> --path /<route>`. Use `--wait-selector` when the target view needs time
to load. For page-load video, console logs, or other execution artifacts, use
`browser-automation-studio capture --help`. That workflow execution route
requires a BAS account or an authorized capture service identity. For access to
an existing browser tab, read `prompt-manager skill read browser-agent-access`
and follow the consent and grant requirements there.

## Capture quality before delivery

For screenshots taken during native video recording, read the
[screenshot/video capture guidance](nodes/screenshot.md#capture-quality-during-native-video).
A successful execution or decode does not establish stable viewport imagery or
successful destination playback. The linked procedure records the verified neutral
full-page capture defect and the limited viewport-only control.

## Rehabilitation

BAS rehabilitation runs as orchestrated epochs. Everything it needs lives in the
[goal home](internal/goal/): [goal](internal/goal/GOAL.md),
[queue](internal/goal/QUEUE.md), [epochs](internal/goal/epochs/),
[targets](internal/goal/TARGETS.md) and [feedback](internal/goal/FEEDBACK.md).
Verification is in [TESTING.md](internal/TESTING.md); open defects are in
[PROBLEMS.md](PROBLEMS.md). No Plan Manager plan.

## Initialization Protocol

Start the scenario with `make start` or `vrooli scenario start browser-automation-studio`; never launch API or driver binaries directly. Use `vrooli scenario test browser-automation-studio` for the server-owned suite and wait on its returned run once.

## Architecture Rules

The API owns workflow validation, persistence, and orchestration. The Playwright driver owns browser sessions and typed instruction execution. Proto definitions are the cross-language contract. UI code may not recreate retired legacy instruction shapes.

## Replacing The Example Domain

New browser capabilities begin as typed proto actions, then gain API compilation, driver execution, UI authoring, and deterministic coverage. See [Architecture](concepts/ARCHITECTURE.md) and [Domains](concepts/DOMAINS.md).
