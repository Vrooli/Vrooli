# Choosing a surface

| Need | Surface |
|---|---|
| See the whole plane | Model Studio dashboard |
| Script a read | `model-studio report --json` |
| Compare or promote | Studio action or `resource-model-forge` |
| Inspect lineage/receipts | `resource-model-forge jobs report` |
| Run training | `resource-model-forge jobs run` |
| Apply a serving policy | serving owner's CLI |
| Route traffic | AI Gateway |

Use the studio when you want a visual overview and a safe button. Use the
resource CLI when you need a precise command, a long-running job, or a receipt
path.
