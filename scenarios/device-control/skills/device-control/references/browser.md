# Browser surfaces

Read this after choosing browser work. For website research or a local scenario,
check capabilities first:

```bash
device-control browser capabilities --json
prompt-manager skill read browser-agent-access
```

`browser-agent-access` covers element references, personal Chrome sharing,
human handoff and browser harnesses. For a website verification report, load
`prompt-manager skill read verify-website`.

## What the browser owns

- **Managed browser** — an isolated target the agent can create and drive. Use
  it for ordinary research, local scenario checks and repeatable workflows.
- **Shared / personal tab** — requires the person's explicit sharing and consent.
  Never substitute a personal tab for an unavailable isolated target.
- **Browser events** — console and network are first-class live modalities.
  For a managed session or consented selected tab:

  ```bash
  device-control browser events --session <id> --modality console --modality network
  ```

  The driver or Vrooli Chrome extension 1.9+ attaches its own read-only CDP
  session; raw CDP is never exposed. A selected tab's lease, view permission,
  URL scope, consent, private-content guard and human takeover are rechecked.
  Console, exceptions and browser log arrive on `console`; requests, responses
  and load failures arrive on `network`.

## Live device observation tied to browser work

For a debug-enabled Android WebView, attach it and follow the device stream:

```bash
device-control device webview attach ...
device-control device follow <id> --modality console --modality network
```

On the local desktop, a running Chrome/Chromium/Edge/Brave started with remote
debugging is discovered automatically from its loopback `DevToolsActivePort`
or process flags. You can also pass an explicit loopback endpoint with
`--cdp <ws-url-or-http-origin>`. The stream reads CDP read-only (no evaluate,
no navigation). A non-loopback endpoint is refused and remote devices never
inherit a local browser session.

## Related surfaces

A task that must act in both a browser and a device uses
`program-runtime.cross-surface-task` with the current browser session and its
independent assertion, exact `device_id`, actor, device goal, terminal assertion
and explicit `device_dry_run`. The browser runs even in device dry-run mode.
Device access requires verified browser success and its own Agent Manager grant.
Respect the selected inference policy and spend limit.

See also `docs/reference/cli-commands.md` for exact browser commands and
`docs/concepts/BENCHMARKS.md` for the local benchmark playground and browser
experiments.
