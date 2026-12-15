# Token ownership

[`templates/design/_base/tokens.css`](../../templates/design/_base/tokens.css) is the shared token authority. The design-token generator writes consumer projections; `ui/src/app-tokens.css` owns app-local geometry. Verify generated parity with `node ui/scripts/design-token-generate.mjs --check`.

See the [asset update flow](../guides/asset-update-flow.md#edit-rebuild-and-look) for draft publication and [style ownership](style-ownership.md) for application boundaries.
