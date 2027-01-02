import { useEffect, useState, type ComponentType } from "react";
import { MorphingIcon, type MorphingIconProps } from "./MorphingIcon";

type StoryProps = { args: Omit<MorphingIconProps, "children"> };

const svgProps = {
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 2,
  strokeLinecap: "round",
  strokeLinejoin: "round",
  "aria-hidden": true,
} as const;

/** Icons are module-scope components, as every icon library builds them: the swap keys off that identity. */
function BubbleIcon() {
  return (
    <svg {...svgProps}>
      <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
      <path d="M13 8H7" />
      <path d="M17 12H7" />
    </svg>
  );
}

function TerminalIcon() {
  return (
    <svg {...svgProps}>
      <path d="m7 11 2-2-2-2" />
      <path d="M11 13h4" />
      <rect width="18" height="18" x="3" y="3" rx="2" ry="2" />
    </svg>
  );
}

function SunIcon() {
  return (
    <svg {...svgProps}>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2" />
      <path d="M12 20v2" />
      <path d="M2 12h2" />
      <path d="M20 12h2" />
      <path d="m4.93 4.93 1.41 1.41" />
      <path d="m17.66 17.66 1.41 1.41" />
      <path d="m6.34 17.66-1.41 1.41" />
      <path d="m19.07 4.93-1.41 1.41" />
    </svg>
  );
}

/** One icon component as children: no registry entry, no geometry table. */
export function Glyph({ args }: StoryProps) {
  return (
    <MorphingIcon {...args}>
      <BubbleIcon />
    </MorphingIcon>
  );
}

/** The icon changes from one component to another right after mount, so the settled fixture shows the swap. */
function Swap({
  args,
  from: First,
  to: Second,
}: StoryProps & { from: ComponentType; to: ComponentType }) {
  const [flipped, setFlipped] = useState(false);
  useEffect(() => setFlipped(true), []);
  return <MorphingIcon {...args}>{flipped ? <Second /> : <First />}</MorphingIcon>;
}

/** A compatible pair, measured at 0.862: comfortably above the morph threshold. */
export function CompatibleSwap({ args }: StoryProps) {
  return <Swap args={args} from={BubbleIcon} to={TerminalIcon} />;
}

/** An incompatible pair, nine strokes against three, so it crossfades instead. */
export function IncompatibleSwap({ args }: StoryProps) {
  return <Swap args={args} from={SunIcon} to={BubbleIcon} />;
}
