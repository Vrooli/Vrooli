# System Monitor component-library gaps

The application frame and route navigation use RCL `AppShell/2.1.12`. Each
navigation href carries the selected machine so normal app routing and native
modified-link behavior preserve the same subject. Metric detail charts keep
their own positioned plot, SVG paths and time axis because
AppShell is a page shell and there is no RCL chart asset with this evidence and
scale contract. This exception covers only the shared chart renderer; it does
not exempt page layout, navigation, or other feature components.

```shell-ejection
{"archetype":"navigated-console","reason":"The positioned plot and axis in MetricDetailViews render data-specific SVG geometry, comparable signal scales and sample interaction; RCL AppShell owns application chrome, and no RCL chart asset can replace this visualization without changing its evidence contract.","files":["ui/src/features/metrics/components/MetricDetailViews.tsx"]}
```
