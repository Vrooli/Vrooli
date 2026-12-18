import { useState } from "react";
import { IconButton, type IconButtonProps } from "./IconButton";

type IconStoryArgs = Pick<
  IconButtonProps,
  "surface" | "shape" | "size" | "selected" | "pending" | "pendingLabel" | "disabled"
> & { label: string };

type StoryProps = {
  args: IconStoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/**
 * Icons are declared as distinct module-scope components, which is how every
 * icon library builds them. The swap detection keys off that identity, so
 * declaring them inline would defeat the thing the swap story demonstrates.
 */
function CloseIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </svg>
  );
}

function BubbleIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
      <path d="M13 8H7" />
      <path d="M17 12H7" />
    </svg>
  );
}

function TerminalIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="m7 11 2-2-2-2" />
      <path d="M11 13h4" />
      <rect width="18" height="18" x="3" y="3" rx="2" ry="2" />
    </svg>
  );
}

/** The control with every story arg applied; the icon is the only fixed part. */
export function Icon({ args }: StoryProps) {
  const { label, ...props } = args;
  return (
    <IconButton {...props} aria-label={label}>
      <CloseIcon />
    </IconButton>
  );
}

/** A 2.x call site, unchanged. It must still compile and still look right. */
export function LegacyVariant() {
  return (
    // The story exists to prove the legacy prop still resolves, so using it is
    // the point rather than an oversight.
    // eslint-disable-next-line @typescript-eslint/no-deprecated
    <IconButton aria-label="Legacy secondary" variant="secondary">
      <BubbleIcon />
    </IconButton>
  );
}

/**
 * The view toggle this component was rebuilt for. Nothing here asks for motion:
 * the icon simply changes, and the control animates it.
 */
export function IconSwap({ log }: StoryProps) {
  const [terminal, setTerminal] = useState(false);
  return (
    <IconButton
      aria-label={terminal ? "Show messages" : "Show terminal"}
      surface="soft"
      onClick={() => {
        setTerminal((value) => !value);
        log("toggle");
      }}
    >
      {terminal ? <TerminalIcon /> : <BubbleIcon />}
    </IconButton>
  );
}
