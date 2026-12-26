import { useSay } from "@vrooli/compute-ui";
import type { Saving } from "@vrooli/proto-types/compute-manager/v1/costs/costs_pb";
import { Archive, HardDrive, Network, Power, SquareArrowDownLeft, type LucideIcon } from "lucide-react";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

/** Why a saving is worth taking, from its own evidence. */
export function useWhy(): (saving: Saving) => string {
  const { t } = useTranslation();
  const { f } = useSay();
  return ({ kind, evidence }) => {
    switch (kind) {
      case "unused_computer": {
        const days = evidence.find((one) => one.days > 0)?.days;
        return days ? t(strings.costs.saveUnusedWhy, { count: days, shown: f.number(days) }) : "";
      }
      case "leftover": {
        const ended = evidence.find((one) => one.endedAt)?.endedAt;
        return ended ? t(strings.costs.saveLeftoverWhy, { month: f.month(ended) }) : "";
      }
      case "smaller": {
        const cpu = evidence.find((one) => one.kind === "cpu");
        return cpu ? t(strings.costs.saveSmallerWhy, { days: f.number(cpu.days), peak: f.number(cpu.peak), has: f.number(cpu.has) }) : t(strings.costs.saveSmallerWhyPlain);
      }
      default: return "";
    }
  };
}

/** What was left behind. The id is leftover:<provider>/<what>/<its own id>. */
type LeftTitle = (typeof strings.costs)["leftDisk" | "leftAddress" | "leftImage" | "leftOther"];
const LEFT: Record<string, { icon: LucideIcon; title: LeftTitle }> = {
  disk: { icon: HardDrive, title: strings.costs.leftDisk },
  address: { icon: Network, title: strings.costs.leftAddress },
  image: { icon: Archive, title: strings.costs.leftImage },
};

export interface SavingWords {
  icon: LucideIcon;
  title: string;
  why: string;
  action: string;
}

/** How each saving is offered. Undefined for a kind this app has no words for. */
export function useSavingWords(): (saving: Saving) => SavingWords | undefined {
  const { t } = useTranslation();
  const { f } = useSay();
  const why = useWhy();
  return (saving) => {
    const name = saving.subjectName;
    const said = { why: why(saving) };
    switch (saving.kind) {
      case "unused_computer": return { ...said, icon: Power, title: t(strings.costs.saveUnused, { name }), action: t(strings.one.choose) };
      case "leftover": {
        const { icon, title } = LEFT[saving.subjectId.split("/")[1] ?? ""] ?? { icon: HardDrive, title: strings.costs.leftOther };
        return { ...said, icon, title: t(title), action: t(strings.costs.saveLeftoverDo) };
      }
      case "smaller": {
        const at = saving.change?.action.case === "moveToSmaller" ? saving.change.action.value.startAt : undefined;
        return { ...said, icon: SquareArrowDownLeft, title: t(strings.costs.saveSmaller, { name }), action: at ? t(strings.costs.saveSmallerDo, { when: f.when(at) }) : t(strings.one.seeSaving) };
      }
      default: return undefined;
    }
  };
}
