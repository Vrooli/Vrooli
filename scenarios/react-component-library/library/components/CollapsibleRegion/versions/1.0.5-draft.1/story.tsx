import { CollapsibleRegion } from "./CollapsibleRegion";

export function Populated() {
  return (
    <CollapsibleRegion open>
      <span>Recent changes are available for review.</span>
    </CollapsibleRegion>
  );
}

export function Closed() {
  return (
    <CollapsibleRegion open={false}>
      <span>Recent changes are available for review.</span>
    </CollapsibleRegion>
  );
}

export function Empty() {
  return <CollapsibleRegion open />;
}
