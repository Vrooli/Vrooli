# Extend the Trace interface

## 1. Decide

Identify the visitor decision and the evidence a user needs to make it. Put a new explanation next to its task before introducing another navigation destination.

## 2. Configure

Use the project context and existing page routing in ui/src/app/script.js. Keep access review distinct from task selection. Ensure the narrow-screen dock leaves all actions reachable.

## 3. Adopt

Reuse existing patterns for loading, empty states, retry and focus. A chart must offer a keyboard path and readable data alternative. Record missing component capabilities in the [gap register](../reference/component-library-gaps.md).

## 4. Build

Run `pnpm run build` in ui and exercise the served application with desktop and phone layouts. Verify project switching while a request is pending. Check the embedded UI as well as the direct origin.

## Cross-references

[Experience](../concepts/EXPERIENCE.md) · [UI assets](../reference/ui-manifest.md)
