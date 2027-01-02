import { InkSwatch, ProvenanceInk } from "./ProvenanceInk";

type InkArgs = Pick<Parameters<typeof ProvenanceInk>[0], "ink" | "children">;

/** ProvenanceInk is a module of helpers rather than one component; the chip is its rendered subject. */
export function Ink({ args }: { args: InkArgs }) {
  return <ProvenanceInk {...args} />;
}

/** The legend glyph is the module's second rendered part: the digit 8 in one ink. */
export function Swatch({ args }: { args: Pick<Parameters<typeof InkSwatch>[0], "ink"> }) {
  return <InkSwatch {...args} />;
}
