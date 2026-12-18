# Component-library gaps

`AppShell/2` owns the outer frame; the scoped local editor surfaces are listed below.

```shell-ejection
{"archetype":"navigated-console","reason":"AppShell/2 owns the RCL workbench's outer frame. These remaining exact files render contextual product controls inside routed pages: component inspection, catalog and coverage section navigation, start-page navigation, device/template previews, visual validation marks, outline-patch previews, and imported component slots. They coordinate page, capture, or canvas state rather than duplicate application destinations, so they remain local editor surfaces.","files":["ui/src/workbench/component/ComponentPageInspector.tsx","ui/src/workbench/component/DeviceFrame.tsx","ui/src/workbench/component/InContextCanvas.tsx","ui/src/workbench/pages/ComponentsCatalogSideRail.tsx","ui/src/workbench/pages/CoveragePage.tsx","ui/src/workbench/pages/StartPageRail.tsx","ui/src/workbench/pages/WorkspaceStudioPageContent.tsx","ui/src/workbench/studio/CaptureOutlinePatchDialog.tsx","ui/src/workbench/studio/RegionCaptureStage.tsx","ui/src/workbench/templates/TemplateNodeRenderer.tsx","ui/src/workbench/templates/node-renderers/media.tsx"]}
```
