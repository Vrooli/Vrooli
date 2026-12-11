import { InkMark } from "./ProvenanceInk";

type InkArgs = Pick<Parameters<typeof InkMark>[0], "ink" | "children">;

/** ProvenanceInk is a module of helpers rather than one component; the chip is its rendered subject. */
export function Ink({ args }: { args: InkArgs }) {
  return <InkMark {...args} />;
}
