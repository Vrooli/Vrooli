# Quickstart

```bash
cd scenarios/web-studio
make start
web-studio works list
web-studio capture lpbs-landing v4
web-studio metrics lpbs-landing
```

For a design or redesign, follow [managed folders](managed-folders.md) and [revision feedback](REVISION-FEEDBACK.md). Run `web-studio templates` to choose a starting point. Use `web-studio inputs compose` before generating each design to retain its source text. Record only reviewable material.

For a direct import, open a folder or image, or upload an archive.

```bash
web-studio work open /path/to/folder --title "Landing concept" --project "Design work" --entry index.html --label v1
web-studio work open /path/to/screenshot.webp --title "Hero study" --artifact image --scope page --label v2
web-studio versions upload landing-concept /path/to/landing-v2.zip --label v2 --notes "Tighter hero proof"
```

Or drop work into the inbox and let Web Studio resolve it:

```bash
# one folder per work under ~/.vrooli/data/vrooli/web-studio/works/<work-id>/
web-studio works submit ~/Downloads/landing-export --title "Pricing page redesign" --project "Growth"
web-studio works sync              # amend changed drafts and register new labels
web-studio works sync --watch      # keep syncing on drop so edits go live without a manual step
```

`works sync` resolves the main page (`work.json` `entry`, else `index.html`, else the first `.html`, else the first image), so the landing page of a work is one resolved entry rather than a folder of files.

Review:

```bash
web-studio findings add pricing-card-component v1 --title "Pricing note is illustrative" --severity medium --facet Truth
web-studio feedback record pricing-card-component v1 --verdict Promising --notes "Close; fix the footer note."
# In the UI version workspace: Input / Results / Feedback tabs, draw directly on the live preview,
# send notes/drawings/files from the bottom composer; verdict can be cleared and ratings stay optional.
web-studio decisions request lpbs-landing v4 --template ux-redesign \
  --question "Keep the Rive motion layer on the canonical landing?" \
  --recommendation "Keep motion, lazy-loaded behind the hero." \
  --rationale "Capture: 3,797 KiB JS with Rive vs 0 KiB static." \
  --send --dry-run
web-studio decisions sync <decision-id>
web-studio quality
```

Data lives under `~/.vrooli/data/vrooli/web-studio` (variant-aware). Remove that directory to reset the store; the next start auto-seeds again from available workspace assets.


## Unified Reviews desk

Review queue and Decisions are one **Reviews** surface (`#/reviews`): filters All / Needs answer / In review / Decided, search, master-detail live preview focus panel and compact quick answer options. Decision versions reuse the same review workspace and thread: only **Input** and **Decision** tabs (no Results/Feedback, no capture), a pinned ask card, answer choices in the composer alongside notes, drawings, ratings and files, and delivery/provenance tucked into a collapsed disclosure. Image versions use **Input / Feedback** with findings in a collapsible disclosure; full HTML versions keep **Input / Results / Feedback**.
