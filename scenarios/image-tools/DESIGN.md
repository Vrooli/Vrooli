# Tarazed design

A photograph is the starting point. On a new computer the first question is where the photos are. On subsequent visits the newest day is already in view. The same photograph opens in the viewer and in Studio, with its history attached.

## The frame

- Photos, Collections, Make, Toolkit and This computer share the navigation rail. The desktop rail also contains Activity and Settings. On a phone the primary places fit in a bottom bar. Activity and Settings remain available in the page controls.
- The viewer and Studio fill the window. Both dim the surrounding controls so the picture sets the light level. Returning restores the scroll position and focus when the original tile still exists.
- Sheets hold a single task. Move focus into the sheet, keep keyboard navigation inside it, allow Escape when dismissal is safe, and restore focus to the opener when it survives.
- A real link can open a photo, album, person or edit. Guest view exposes Photos and albums only. Refuse the underlying data request even if someone types a hidden URL.

## What belongs on screen

| Place | First action | Secondary detail |
|---|---|---|
| Photos | Search or open a photo | Change time scale, select, import or make |
| Collections | Open a named group or album | Correct a match, tidy, restore or empty trash |
| Viewer | Look closer, browse adjacent pictures or edit | Details, favourite, review, private and export |
| Studio | Try an idea on this picture | Area, step settings, comparisons and dependencies |
| Make | Describe the result | Supply a pose, sketch, photo, collage or learned subject |
| Toolkit | Find a tool by purpose | Inspect inputs, compare makers and manage downloads |
| This computer | Check capacity and current work | Choose limits, pause and resume |
| Activity | Find a result or continue interrupted work | Review a hold, retry or rate |
| Settings and Rules | Set owner preferences | Inspect the reason for a decision or enter guest view |

## Preserve the work in front of the user

- A change of screen must leave an address for a pending job. Open the same receipt from the original control, Activity or the small status indicator. Use one observation of the queue. Show known progress, explain a hold and say when the connection is lost. Avoid assigning a percentage to an unknown wait.
- Treat a missing tool, a refusal, a spending limit and a license requirement separately. Help the owner find a local option when possible. Ask for a purchase only where an installed edition requires the license and the shop has supplied a valid offer. Leave the free action and an existing license within reach.
- A draft belongs to the person editing it. After a lost connection, check access again before uncovering the library. Preserve the draft if access is unchanged. When two devices set different limits, show the current value beside the new amount and let the owner choose.
- One confirmation belongs to one operation. Reusing steps must preserve the target's existing work and ask again before downloading, spending or sending a picture. A batch result distinguishes changed, skipped and held photos. Undo cannot replace a newer edit.

## Visual language

The v4.1 reference lives in Web Studio under `image-tools-redesign`. [The shell styles](ui/src/app/home.css) own the palette, type scale, rail and sheet dimensions. Use local Mona for Latin text and system fallbacks for other scripts. The default size is 16 px. All four sizes scale type without shrinking touch controls. Pages use a white or charcoal surface, fine separators and low-contrast fields. Near-black buttons carry primary actions. Ruby marks the active place, chosen result, favourite and destructive controls. Pair colour with a name, shape or pressed state.

Justify thumbnails by aspect ratio within date groups. Reserve their space before decoding. A small public preview may appear while a thumbnail loads. Never show it in place of a cover. Keep captions and tool controls outside the pixels. At 759 CSS pixels and below, move navigation and editing controls within thumb reach. Respect safe areas, right-to-left layout, reduced motion, text preferences and the user's theme.

## Claims are data

The prototype used illustrative face crops, album counts, skies, masks, models and wait times. In the application, these come from the selected library, revision and installation. Keep a missing model's cost visible. Show a paper or clipboard action only when the browser supports it. Explain a refusal and show a path forward when one exists. Avoid decorating an empty library with sample pictures.

## Acceptance

Use [the browser checks](docs/internal/TESTING.md) at 1440 × 906 and 390 × 790, then inspect narrow layouts at the largest text size, night theme and both directions. Compare the same state with v4.1, excluding Web Studio's editor toolbar. Inspect the recording through crop, history and export. Verify the downloaded pixels, format and decision separately. A simulated phone cannot establish Safari behaviour on a physical phone.
