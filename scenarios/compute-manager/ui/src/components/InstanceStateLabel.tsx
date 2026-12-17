import { InstanceState } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Labels = typeof strings.pages.dashboard;
const stateLabels: Partial<Record<number, Labels[keyof Labels]>> = {
  [InstanceState.UNSPECIFIED]: strings.pages.dashboard.unknown,
  [InstanceState.REQUESTED]: strings.pages.dashboard.requested,
  [InstanceState.CREATING]: strings.pages.dashboard.creating,
  [InstanceState.RUNNING]: strings.pages.dashboard.running,
  [InstanceState.DRAINING]: strings.pages.dashboard.draining,
  [InstanceState.DESTROYED]: strings.pages.dashboard.destroyed,
  [InstanceState.ORPHANED]: strings.pages.dashboard.orphaned,
  [InstanceState.UNKNOWN]: strings.pages.dashboard.unknown,
} satisfies Record<InstanceState, string>;

export function InstanceStateLabel({ state, provider }: { state: InstanceState; provider?: string }) {
  const { t } = useTranslation();
  if (provider === "adopted-vps" && state === InstanceState.DESTROYED) {
    return <span>{t(strings.pages.dashboard.detached)}</span>;
  }
  return <span>{t(stateLabels[state] ?? strings.pages.dashboard.unknown)}</span>;
}
