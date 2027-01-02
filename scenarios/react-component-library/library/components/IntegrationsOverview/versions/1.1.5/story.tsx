import { useState } from "react";
import {
  IntegrationsOverview,
  type IntegrationGroup,
  type IntegrationItem,
  type IntegrationsOverviewProps,
} from "./IntegrationsOverview";

type ItemArg = Omit<IntegrationItem, "icon" | "action"> & {
  iconPath?: string;
  action?: { label: string };
};
type GroupArg = Omit<IntegrationGroup, "items" | "footer"> & { items: ItemArg[] };
type OverviewArgs = Omit<
  IntegrationsOverviewProps,
  | "groups"
  | "onRefresh"
  | "onSelectedIdChange"
  | "header"
  | "notices"
  | "decorateDependency"
  | "dependencies"
  | "strings"
  | "className"
> & {
  groups: GroupArg[];
};

const noop = () => undefined;

/** The fixture data is JSON, so an icon travels as an SVG path and an action as its label; the specimen adds the drawing and the callbacks. */
function toGroups(groups: GroupArg[]): IntegrationGroup[] {
  return groups.map(({ items, ...group }) => ({
    ...group,
    items: items.map(({ iconPath, action, ...item }) => ({
      ...item,
      icon: iconPath ? (
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d={iconPath} />
        </svg>
      ) : undefined,
      action: action ? { label: action.label, onRun: noop } : undefined,
    })),
  }));
}

/** The overview with its selection held in state, so a row can be opened and closed. */
export function Overview({ args }: { args: OverviewArgs }) {
  const { groups, selectedId: initial = null, ...rest } = args;
  const [selected, setSelected] = useState<string | null>(initial);
  return (
    <IntegrationsOverview
      {...rest}
      groups={toGroups(groups)}
      onRefresh={noop}
      selectedId={selected}
      onSelectedIdChange={setSelected}
    />
  );
}
