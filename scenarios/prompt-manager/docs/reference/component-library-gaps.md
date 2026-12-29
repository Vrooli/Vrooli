# Prompt Manager component-library gaps

This product keeps its specialized workspace frame because the library shell does not
carry the simultaneous workflow regions described in the review record.

```shell-ejection
{"archetype":"navigated-console","reason":"Prompt Manager uses the shared Worlds shell with route-level editors, graph explorer and domain inspectors; AppShell/2 cannot own the simultaneous world, graph, editor and inspector contract without redesigning the product workspace.","files":["ui/src/components/graph/FlowShell.tsx","ui/src/components/ErrorBoundary.tsx","ui/src/components/editor/tabs/FilesTab.tsx","ui/src/components/editor/teamTabs/TeamFilesTab.tsx","ui/src/components/graph/GraphNodePopover.tsx","ui/src/components/shared/ViewOverlay.tsx"]}
```
