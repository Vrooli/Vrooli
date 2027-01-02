---
id: prose-studio
version: 5.0.0
name: Prose Studio
description: Illustrated library, writing desk and private training sets.
colors:
  primary: "#ffbd69"
  secondary: "#9ddbc7"
  neutral: "#141832"
  surface: "#181d38"
  on-surface: "#f9efdb"
  error: "#dc2626"
  success: "#16a34a"
  warning: "#d97706"
typography:
  body-md:
    fontFamily: Archivo
    fontSize: 16px
    fontWeight: "400"
    lineHeight: 1.5
    letterSpacing: 0em
  body-sm:
    fontFamily: Archivo
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.45
    letterSpacing: 0em
  label-md:
    fontFamily: Archivo
    fontSize: 14px
    fontWeight: "600"
    lineHeight: 1.25
    letterSpacing: 0em
  manuscript:
    fontFamily: Literata
    fontSize: 14px
    fontWeight: "400"
    lineHeight: 1.5
    letterSpacing: 0em
rounded:
  sm: 0.375rem
  md: 0.5rem
  lg: 1rem
  full: 9999px
spacing:
  unit: 0.25rem
  touch: 44px
  sidebar: 20rem
  panel-gap: 1rem
---
# Prose Studio

The reference is [Web Studio V5](https://web-studio.itsagitime.com/preview/prose-studio-writing-and-review--v5/index.html), source digest `a03ef6e14e5135e5edd3663043487bfbc81312ddf45258ea71277c1c846039ea`. The React surfaces live in `ui/src/v5`. Scope styles to the studio shell. Keep both OFL notices beside the variable fonts.

## Recognize a piece

Lead with the last open thread, then filters, then the shelf. Give each object a stable silhouette and title. A book has a spine, a letter an envelope, a script loose pages. Save appearance independently of the manuscript. Keep a text alternative below every illustration, with the format, review state, title and destination. Grid and list share filters. On phones keep two objects across while titles fit. At high zoom allow a single column. Never use color alone to signal an open issue.

## Work through a change

Use Literata for the manuscript and headings, Archivo for controls and details. Night uses an ink blue ground with warm ivory text and amber actions. Day uses cream paper, deep teal and burnt orange. Keep feedback beside the piece title. Show a selected passage before sending feedback. Keep the original visible during comparison and identify additions and deletions with text decoration. Place checks in the margin and chapters in the rail. On phones give the active task the available width and return focus to what opened it.

## Establish trust

Library contains review. Training starts with a set, then its sources, permissions, build and evaluation. Settings houses connected services and their account boundaries. Place the reason for an unavailable action next to the action. Show progress only from the owner of the operation. State what will leave the installation and the maximum cost before requesting consent.

Use native buttons, links and dialogs. Give icon controls accessible names and visible focus. Escape dismisses a dialog. Respect reduced motion. Check the shelf, editor, comparison, set and settings with keyboard, touch, long text and 200% zoom. Inspect both themes at 1440, 390 and 320 CSS pixels.

## Intent

A writer returning tomorrow should recognize the work, find the question left open and see exactly what changed. Keep the object title and active piece visible during comparison. Return the writer to the same place after a side task.

## Feedback & State

Display Draft, Changed, Open notes, Pending and Reviewed in words. Preserve note counts when another state takes precedence. Confirm saving only after the server acknowledges a generation. For a failed save keep the editable buffer and offer retry and download. For a stale save show both copies before asking the writer to reconcile them. On a failed training job show the last confirmed step and the next action available on that machine.

## Request Lifecycle

Flush local edits, capture the base and show the selected scope. Keep feedback even when inference fails. A late proposal belongs to the original base. Recompute the preview against current text and require the writer to choose again if the base moved. Keep the earlier revision accessible after applying changes. Only an explicit decision for the linked deliverable can affect its external review.
