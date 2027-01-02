# Surface presentation

Studio and Web Console use `@vrooli/surface-presentation` to show a verified agent's actions to a spectator. The package owns the transparent canvas, motion and localized announcements. The viewer owns authorization, frames, controls, transport and turn changes. Animation never waits on, synthesizes or delays an input.

## Attach one layer to the observed turn

Position a separate canvas over the **displayed image**, inside any letterboxing and using the same transform. Keep its CSS width and height independent of the pixel buffer. Mount it only after an authorized frame has painted and while that agent controls the surface.

```ts
import { createPresentation } from "@vrooli/surface-presentation";

const display = createPresentation(overlay, {
  actor: t("agent"),
  labels: { click: t("click"), typing: t("typing"), key: t("key") },
  viewport: () => lastPaintedFrame?.size ?? null,
  onAnnouncement: text => { status.textContent = text; },
});
display.follow(signal => authorizedViewer.fetchActivity(signal));
```

Use a polite, atomic status region for `status`. Supply vetted UI strings for the actor and each supported action. Use one transport per layer. A viewer with an existing authenticated event stream can call `display.show(event)` directly. Clear it when that stream ends.

- Call `clear()` when the logical viewport changes. Ordinary layout and pixel density changes resize the canvas automatically.
- Call `destroy()` synchronously on takeover, a locked display, authority loss, a changed turn, a different target or unmount. This aborts any request, cancels drawing and clears the canvas and announcement.
- The observer suspends when the page or canvas is hidden. Returning to an interrupted visible turn opens a fresh subscription. An ended, invalid or denied stream is terminal until the host explicitly attaches a new one.

## Event boundary

The [Go event definition](../api-core/surfaceactivity/event.go) is the wire contract. Use an HTTP 200 response with `application/x-ndjson`, one complete event per line and blank heartbeats. The reader accepts split chunks, bounds a line to 512 bytes and ignores an unterminated tail.

```json
{"kind":"click","at":{"x":62,"y":18},"size":{"width":320,"height":640}}
{"kind":"swipe","at":{"x":160,"y":480},"to":{"x":160,"y":160},"size":{"width":320,"height":640}}
{"kind":"typing"}
```

Coordinates are nonnegative integer pixels within the reported viewport. When the provider has no size, use the current logical viewport. Missing or incompatible positions produce only a generic label. Only a swipe or drag can carry an endpoint. Typing, key, navigation and clear carry their kind alone. Never forward a raw command, key, character count, text, duration, selector, identity or address. The renderer never reads the displayed image or writes to the target.

## Motion and review

The typing badge uses the most recent click, tap or focus position if typing begins while that cue is visible. Consecutive typing events keep the same anchor. An intervening action, viewport change or expired cue returns the badge to a corner. The position is a visual hint inferred from the preceding contact.

Natural varies reach speed and curvature while preserving the destination. Demonstration slows travel and adds a brief tapered trail. Instant marks contacts in place. Auto uses Natural. The system's reduced-motion setting and the viewer's `reducedMotion` preference override animated modes. Off skips the subscription entirely.

For a local review diagram only, set `retain: true` and supply sanitized geometry through `show`. Clear the diagram at hidden steps and before nonconsecutive seeks. A paused review uses Instant. The layer holds only the current selection while outside the visible area. Stream observations never retain a history.

## Verify

Run `vrooli package build surface-presentation` at the repository root. From this directory, `pnpm test` builds and runs the focused Node checks for event validation, timing, exact contacts, responsive placement, accessibility and cancellation. Scenario setup installs the compiled package through its governed file dependency.
