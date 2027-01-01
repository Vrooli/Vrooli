# Browser asset inventory

## Shared contract

The build script stages the HTML entry point, the app subtree and the iframe bridge. Changes belong in source. A rebuild replaces generated assets.

## Scenario details

ui/index.html bootstraps the app. Under ui/src/app the script module controls navigation, workspace handles HTTP and revisions, and agent, strategy, planning, results and settings render their respective workflows. Keep test helpers in ui/src outside the served subtree. See [browser modules](../concepts/UI-ARCHITECTURE.md).
