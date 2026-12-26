# Profiles

```bash
deployment-manager profiles list
deployment-manager profiles show "$PROFILE_ID"
deployment-manager profiles versions "$PROFILE_ID"
```

To create a desktop profile, run `deployment-manager profiles create "$NAME" "$SCENARIO" --tier 2`. Record the returned ID. To rename it, run `deployment-manager profiles update "$PROFILE_ID" --name "$NEW_NAME"`. Inspect the history after editing.

Use [target evidence](../guides/evidence-contract.md) to assess the resulting build.
