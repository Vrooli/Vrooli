# Surface catalog partial-source recovery

Portal composes terminal, desktop, attached-device, and compute references from
their owners. Listing is read-only: a reference is not a session grant or
permission to control a device. See the integration contract in
[`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md).

Each owner reports `ready`, `partial`, `unavailable`, or `invalid` separately.
The catalog keeps the last complete inventory per owner. A partial response
shows its current rows and retains last-complete rows that were omitted, with
their capability facts set to `unknown` and reason `source_partial`. A current
row replaces its stale copy by exact owner-scoped reference. On provider error,
the last complete rows remain visible as `unknown` with reason
`source_unavailable`; the next list or resolve requests the owner again.

Callers can resolve a saved exact `SurfaceRef` while its source is partial or
unavailable. The reference remains stable, but `unknown` capability means the
destination owner must revalidate before admission or action. A label can match
multiple surfaces; present every match and require the caller to retain the
selected exact reference. Do not retry a side effect from a catalog read.

The owner package route is `POST
/vrooli.portal.v1.surfaces.SurfaceCatalogService/List`; `Resolve` accepts the
same exact reference returned by `List`. Owner-level coverage runs through the
production Connect module and HTTP transport. The local Portal service may
report other owners unavailable independently; that does not imply those
devices or providers are globally unsupported.
