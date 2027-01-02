# Channel Manager requirements

[The product requirements](../PRD.md) assign stable target numbers. [The registry](index.json) imports modules for account operations, later capabilities, the approved Marketing release contracts and the campaign workspace. Keep each target in one module.

Map a behavior check to its exact identifier, for example `[REQ:CHANMGR-P0-029]` for workspace conflicts. Keep the manual acceptance case when a test covers only part of the target. A successful local write cannot establish a third party’s delivery or settlement. Use the [verification matrix](../docs/internal/TESTING.md) to interpret results.

Run `business-health validate scenario channel-manager` for registry diagnostics. Each operational target links to a requirement by `prd_ref`. Comprehensive Test Genie runs supply validation evidence for auto-sync.
