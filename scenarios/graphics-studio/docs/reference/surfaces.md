# Surface records

The catalog owns surface geometry, permitted placements, safe zones, export
formats, alpha support, DPI, and source authority as data. Safe-zone boxes use
normalized top-left coordinates; a text box must fit inside one declared zone
in full. Inspect the current records from a running scenario:

```bash
graphics-studio surfaces list --json
```

Do not copy the inventory into documentation. Before producing a store asset,
check that its record has a current `confirmed_on` date and cited authority;
product geometries are scenario choices, while store requirements come from
the cited platform source. Seed records are under
`api/internal/catalog/seed/`.
