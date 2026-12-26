import { useRef, useState } from "react";
import { FullPageDrawer } from "./FullPageDrawer";

const paragraph =
  "A drawer keeps the route and the source context while a page-scale task takes the screen.";

/**
 * The default rendered anatomy: the small-viewport sheet, flush with the
 * bottom edge, dismissed by its grabber.
 */
export function MobileSheet() {
  return (
    <FullPageDrawer
      open
      contentPadding="none"
      dismissAffordance="grabber"
      title="Workspace"
      closeLabel="Close drawer"
      headerExtra={<small>Layout and workspace behavior.</small>}
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** The sheet can claim the top safe edge when the grabber is swiped upward. */
export function ExpandableMobileSheet() {
  return (
    <FullPageDrawer
      open
      expandable
      dismissAffordance="grabber"
      title="Long plan"
      closeLabel="Close drawer"
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** At and above the medium breakpoint the drawer is an inset card with a close button. */
export function DesktopCard() {
  return (
    <FullPageDrawer
      open
      contentPadding="none"
      dismissAffordance="close"
      title="Workspace"
      closeLabel="Close drawer"
      headerActions={<button type="button">Save</button>}
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/**
 * A full-bleed band above the scroll region, with the caller owning the
 * content gutters. Oversized controls scroll independently so the results stay
 * reachable when a soft keyboard reduces the available height.
 */
export function FlushContentWithSubheader() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="grabber"
      title="Workspace"
      closeLabel="Close drawer"
      subheader={
        <div role="tablist" aria-label="Sections">
          <button type="button" role="tab" aria-selected="true">
            Sessions
          </button>
          <button type="button" role="tab" aria-selected="false">
            Input
          </button>
        </div>
      }
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** With a footer, the footer clears the bottom safe area and the scroll region does not. */
export function WithFooter() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="grabber"
      title="Workspace"
      closeLabel="Close drawer"
      footer={<button type="button">Continue</button>}
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** Overflowing content scrolls inside the drawer while the chrome stays put. */
export function LongBody() {
  return (
    <FullPageDrawer open dismissAffordance="grabber" title="Workspace" closeLabel="Close drawer">
      <div style={{ blockSize: 1600 }}>{paragraph}</div>
    </FullPageDrawer>
  );
}

/** Initial focus may be directed at a specific control rather than the first one. */
export function DirectedInitialFocus() {
  const target = useRef<HTMLInputElement | null>(null);
  return (
    <FullPageDrawer
      open
      dismissAffordance="grabber"
      title="Workspace"
      closeLabel="Close drawer"
      initialFocusRef={target}
    >
      <input ref={target} aria-label="Draft value" defaultValue="Preserved value" />
    </FullPageDrawer>
  );
}

/**
 * `comfortable` opts back in to a uniform gutter for the plain-prose case,
 * where the content carries no insets of its own. It is the non-default
 * branch: leaving the prop off hands the full content box to the caller.
 */
export function ComfortableContent() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="auto"
      contentPadding="comfortable"
      title="Share"
      closeLabel="Close sheet"
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** An open drawer with no content, distinct from a drawer that failed to load. */
export function EmptyDrawer() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="close"
      title="Empty workspace"
      closeLabel="Close drawer"
      contentClassName="empty-drawer-content"
    >
      {null}
    </FullPageDrawer>
  );
}

/** The drawer stays open while its content is loading. */
export function LoadingDrawer() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="close"
      title="Loading workspace"
      closeLabel="Close drawer"
    >
      <p role="status">Loading workspace data…</p>
    </FullPageDrawer>
  );
}

/** The drawer stays open and announces an actionable content failure. */
export function ErrorDrawer() {
  return (
    <FullPageDrawer
      open
      dismissAffordance="close"
      title="Workspace unavailable"
      closeLabel="Close drawer"
    >
      <p role="alert">Workspace could not be loaded.</p>
    </FullPageDrawer>
  );
}

/** Long content remains in the drawer's own scroll region. */
export function OverflowDrawer() {
  return (
    <FullPageDrawer open dismissAffordance="close" title="Long workspace" closeLabel="Close drawer">
      <div data-testid="drawer-overflow-story-body" style={{ blockSize: 1600 }}>
        Overflow content remains inside the drawer's scroll region.
      </div>
    </FullPageDrawer>
  );
}

export function CenteredNavigation() {
  const [open, setOpen] = useState(true);
  const close = () => setOpen(false);
  if (!open)
    return (
      <button type="button" onClick={() => setOpen(true)}>
        Open workspace
      </button>
    );
  return (
    <FullPageDrawer
      open
      onOpenChange={setOpen}
      dismissAffordance="navigation"
      title="Workspace"
      closeLabel="Close"
      centerTitle
      headerLeading={
        <button type="button" onClick={close}>
          Back
        </button>
      }
      headerActions={
        <button type="button" onClick={close}>
          Close
        </button>
      }
    >
      <p>{paragraph}</p>
    </FullPageDrawer>
  );
}

/** Footer context remains visible beside the shared action row. */
export function FooterContextAndActions() {
  return (
    <FullPageDrawer
      open
      title="Choose files"
      closeLabel="Close drawer"
      footer={<p data-testid="footer-selection-count">2 files selected</p>}
      actions={[
        { id: "attach", label: "Attach files", primary: true, onSelect: () => undefined },
        { id: "cancel", label: "Cancel", primary: false, onSelect: () => undefined },
      ]}
    >
      <p>Choose files from this workspace.</p>
    </FullPageDrawer>
  );
}
