import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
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

type ActionStoryArgs = Omit<OverlayActionBarProps, "actions"> & {
  actions: ActionArgs[];
  previewContext?: "standalone" | "drawer";
};

/**
 * The actions carry `onSelect` callbacks, which JSON args cannot. Args hold the
 * data of each action and the specimen adds a no-op handler. The cast is the
 * point of the adversarial stories: they hand the bar more actions, longer
 * labels or a missing id than its type allows, to exercise the runtime
 * usage-contract advisory.
 */
export function Actions({ args }: { args: ActionStoryArgs }) {
  const { actions, previewContext = "standalone", ...rest } = args;
  const handled = actions.map((action) => ({
    ...action,
    icon: action.icon ? <span data-story-icon>{action.icon}</span> : undefined,
    onSelect: () => undefined,
  }));
  const actionBar = (
    <OverlayActionBar
      {...rest}
      actions={handled as unknown as OverlayActionList}
    />
  );
  if (previewContext !== "drawer") return actionBar;

  return (
    <FullPageDrawer
      open
      title="Review workspace changes"
      closeLabel="Close drawer preview"
      contentPadding="comfortable"
      footer={actionBar}
    >
      <section data-story-drawer-body>
        <h3>Changes are ready to review</h3>
        <p>
          Choose an action to continue. The footer keeps the next step in reach.
        </p>
      </section>
    </FullPageDrawer>
  );
}
