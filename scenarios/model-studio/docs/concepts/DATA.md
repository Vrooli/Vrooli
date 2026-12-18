# Data

Model Studio owns no model state.

| Data | Owner |
|---|---|
| Job ledger, plans, receipts | `resources/model-forge` |
| Datasets, splits, rights | `resources/model-forge` |
| Experiments and comparisons | `resources/model-forge` |
| Adapter catalog | `resources/model-forge` |
| Variant catalog and serving projections | `resources/model-forge` |
| Serving policy | the serving resource |
| Routing order | AI Gateway |

The studio reads the transformation data root through the resource CLI. It never
copies weights, rewrites a manifest, or deletes an artifact.
