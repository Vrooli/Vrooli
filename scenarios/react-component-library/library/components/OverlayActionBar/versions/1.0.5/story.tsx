import {
  OverlayActionBar,
  type OverlayActionBarProps,
  type OverlayActionList,
} from "./OverlayActionBar";

type ActionArgs = {
  id?: string;
  label: string;
  primary?: boolean;
  tone?: string;
  disabled?: boolean;
  pending?: boolean;
  pendingLabel?: string;
  icon?: string;
};

/**
 * The actions carry `onSelect` callbacks, which JSON args cannot. Args hold the
 * data of each action and the specimen adds a no-op handler. The cast is the
 * point of the adversarial stories: they hand the bar more actions, longer
 * labels or a missing id than its type allows, to exercise the runtime
 * usage-contract advisory.
 */
export function Actions({
  args,
}: {
  args: Omit<OverlayActionBarProps, "actions"> & { actions: ActionArgs[] };
}) {
  const { actions, ...rest } = args;
  const handled = actions.map((action) => ({
    ...action,
    icon: action.icon ? <span data-story-icon>{action.icon}</span> : undefined,
    onSelect: () => undefined,
  }));
  return <OverlayActionBar {...rest} actions={handled as unknown as OverlayActionList} />;
}
