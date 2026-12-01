import { EntitlementErrorCard, type EntitlementErrorCardProps } from "./EntitlementErrorCard";

/** The manage button only exists when the caller supplies its handler, so this forwards args and adds one. */
export function Manageable({ args }: { args: EntitlementErrorCardProps }) {
  return <EntitlementErrorCard {...args} onManage={() => undefined} />;
}
