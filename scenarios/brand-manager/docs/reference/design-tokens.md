# Brand design tokens

`BrandsService/GetTokens` is the stable read surface for downstream composition.
It accepts a brand id and returns named color tokens in deterministic order:
`$brand.primary`, `$brand.secondary`, `$brand.accent`, `$brand.background`,
`$brand.surface`, `$brand.text`, and `$brand.error`.

```sh
curl "$API_BASE/vrooli.brand_manager.v1.brands.BrandsService/GetTokens" \
  -H 'Content-Type: application/json' \
  -d '{"brand_id":"abc123"}'
```

The response also includes heading, body and mono font ids; mark and small-mark
URIs (`brand-manager://assets/{id}`); the container style id; and `complete`,
`missing_fields` and `completeness_note`. The small mark is optional. Consumers
resolve asset bytes through `AssetsService/DownloadAsset` and must not read
Brand Manager's database or maintain a second palette authority.
