import { VersionRow } from "./VersionRow";

type Args = Parameters<typeof VersionRow>[0];

/** Selection only exists when the caller supplies a handler, so this forwards args and adds one. */
export function Selectable({ args }: { args: Args }) {
  return <VersionRow {...args} onSelect={() => undefined} />;
}
