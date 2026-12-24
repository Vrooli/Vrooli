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
