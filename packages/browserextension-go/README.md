# Browser Extension Contract

Shared Go contract for browser extensions owned or consumed by Vrooli scenarios.

It centralizes the parts every extension integration must agree on:

- stable Chromium extension identity derived from a manifest public key;
- the `vrooli-extension.json` source metadata contract;
- release manifests binding an artifact digest, manifest digest, version,
  channel, protocol versions, capabilities, permissions and store URLs;
- compatibility assessment between an installed extension and a server
  requirement;
- local installation description used by Device Control and Web Console;
- Chrome/Edge policy policy documents for managed force-install.

Product scenarios own their extension source and runtime authority. Build and
release systems consume this package to produce verifiable release records and
policy bundles without duplicating identity, digest or compatibility rules.

## Source metadata

An extension source directory may include `vrooli-extension.json`:

```json
{
  "schema_version": 1,
  "channel": "stable",
  "protocol_versions": ["1"],
  "capabilities": ["selected-tab-control"],
  "store_urls": {}
}
```

If the file is absent, the defaults are channel `dev` and protocol version
`1`. Store URLs are optional. Release tooling can supply store URLs at publish
time without editing extension source.

## Release rule

A release record is always derived from the digest-verified artifact. It
never accepts a caller-supplied extension ID, version, digest or manifest hash.

## Owner extension catalog

Each scenario-owned extension opts into the first-party catalog by shipping
`extension/vrooli-extension.json` with an optional `owner` object:

```json
{
  "owner": {
    "description": "Short owner-facing catalog summary",
    "icon": "owner-icon.svg",
    "interface": { "path": "/vault", "label": "Open Secrets Manager vault" }
  }
}
```

`manifest.json` remains the source of truth for extension identity, version,
permissions and popup entry points. `catalog_generated.go` is generated from
those scenario source files by `go generate ./...`; keep it in sync with
`go run ./cmd/cataloggen`. `OwnerCatalog` joins the generated allowlist with
the live scenario UI origin and the extension's icon without duplicating
per-scenario switch statements in Device Control or Web Console.

## Adding a toolbar extension

Give the scenario a stable Manifest V3 key and an `extension/vrooli-extension.json`.
Declare the popup in `action.default_popup`. A scenario link in
`owner.interface` is optional and opens the full app. The catalog reports
`popup` from the manifest even if the app is offline. Installation and
action availability come from the selected browser's inventory and worker.

After building a private release through scenario-to-extension, regenerate
the Go catalog and the Chrome bridge's companion IDs together.

```sh
cd packages/browserextension-go
go run ./cmd/cataloggen
go test ./...
```

For personal Chrome, the companion must allow the bridge's stable extension
ID in `externally_connectable.ids`. Its external message listener must check
the caller ID, reject page senders, and allow only supported
message types. Reply to `vrooli.extension.describe` with the runtime ID and
manifest version as `{id, version}`. For `vrooli.extension.openPopup`, reply with `{ok: true}` after
`chrome.action.openPopup()` succeeds. Keep the listener alive for the reply.
Without management permission, only responding companions can be reported. Silence leaves their status unknown.

For managed actions, the verified service worker may expose
`globalThis.vrooliExtensionAction({action, args, tabId})`.
Respond to `discover` with `{actions: ["example"]}`. Treat arguments as
untrusted, validate the target and return only agent-safe JSON. The runtime
supplies the active tab ID. Reserve `open_popup` and the `popup_` prefix for
browser controls. Do not expose arbitrary worker evaluation, credential
values or personal profile access. Credentials use the protected executor.

A managed release requires a verified build ID and matching artifact digest.
An extension that provides the personal browser connection itself can stay
Chrome-only. A profile running that bridge must never transfer its owner
authority into an agent workspace.

### Opening a popup from another device

A scenario link opens the full application. An owner popup request names an
installed extension on a particular browser. The catalog supplies its ID and
popup declaration. A host poll or managed session inventory supplies its live
availability.

In a shared Chrome tab, Web Console requests an inline panel from a host
advertising `inline-popup`. The selected Studio session ID or owner-bound
pane handle travels with every request to `/api/v1/browser/hosts/open-extension`.
The initial `popup_command` contains `{"action":"open"}`. The response includes
a `popup_state` with a title, a message and up to 32 actions with an ID and
label each. Only display text and opaque IDs belong here. Keep credentials,
form values, executable content and vault identifiers inside the extension.

A companion handles `vrooli.extension.inlinePopup` only from its trusted
bridge worker. Check the tab, window, origin and document before acting.
Return `{ok:true,popup_state}`. The bridge replaces action IDs with one-use
handles scoped to the live share. Reopen the panel after a navigation, timeout
or lost receipt. Never retry a fill automatically. Opening a panel does not
confer Chrome site access or unlock a vault.

Desktop-only launches still use `vrooli.extension.openPopup`. Chrome draws
that surface outside the shared page and controls its focus. Never downgrade
a failed inline action to an unbound desktop popup.

A bridge advertising `reload-studio` can resume a live owner share across
reload. Web Console holds a one-use key for up to 15 seconds, bound to that
host and update request. Chrome checks the same tab, document and unexpired
lease before reporting the share restored. An older worker cannot run the new
handoff until it has itself been updated. It may still ask to end a share.
Agent control, recording, navigation and pending approvals can delay an update.

Managed browsers render the popup in the owner view. An agent can ask to open
it or invoke actions returned by discovery. Opening the popup does not grant
access to its frames, keystrokes, owner approvals or saved passwords.
