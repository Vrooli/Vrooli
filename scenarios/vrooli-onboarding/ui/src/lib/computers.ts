import type { HouseSpec, IslandSpec } from "@vrooli/house-world";
import { type ComputerCard, JoinUse, Level, Presence } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { t } from "../i18n";
import { worldChoice } from "./house";
import { plainMomentOf } from "./words";

export const LEVELS = [
  { level: Level.LOOK_ONLY, name: "level.look", hint: "level.lookNote" },
  { level: Level.RUN_JOBS, name: "level.jobs", hint: "level.jobsNote" },
  { level: Level.ANYTHING, name: "level.anything", hint: "level.anythingNote" },
] as const;

export const levelWord = (level: Level): string => {
  const known = LEVELS.find((one) => one.level === level);
  return known ? t(known.name) : t("level.nothing");
};

export const isAsleep = ({ presence }: ComputerCard): boolean => presence === Presence.ASLEEP;
export const isHereCard = ({ presence }: ComputerCard): boolean => presence === Presence.HERE;
export const isReachable = (card: ComputerCard): boolean => isHereCard(card) || card.presence === Presence.ONLINE;
/** Somebody set a limit on purpose, here or there. */
export const isLimited = (card: ComputerCard): boolean => !isHereCard(card) && card.level !== Level.UNSPECIFIED && card.level !== Level.ANYTHING;

/** What the agreed privilege covers, in words. */
export const scopeOf = (level: Level): string =>
  level === Level.LOOK_ONLY ? t("computers.scopeLook")
    : level === Level.RUN_JOBS ? t("computers.scopeJobs")
      : level === Level.ANYTHING ? t("computers.scopeAnything") : t("computers.scopeNothing");
/** Its apps can be changed from here, now. */
export const mayWorkOn = (card: ComputerCard): boolean => card.hasHouse && isReachable(card) && (isHereCard(card) || card.level === Level.ANYTHING);

/** One line about a computer. What costs money says so first. */
export function noteOf(card: ComputerCard): string {
  const { os, presence, rental, level, hasHouse, waitingCount, lastHeardAt } = card;
  const first = isHereCard(card) ? t("computers.here")
    : rental ? (rental.costPerHour ? t("computers.anHour", { cost: rental.costPerHour }) : t("computers.costs"))
      : presence === Presence.ASLEEP ? (lastHeardAt ? t("computers.asleepSince", { moment: plainMomentOf(lastHeardAt) }) : t("computers.away"))
        : !isReachable(card) ? t("computers.unknownPresence")
          : !hasHouse ? (level === Level.LOOK_ONLY ? t("computers.mayLookInfo") : t("computers.noHouse"))
          : level === Level.ANYTHING ? os || t("computers.mayAnything") : t(level === Level.RUN_JOBS ? "computers.mayJobs" : "computers.mayLook");
  return waitingCount ? `${first}. ${t("computers.waits", { count: waitingCount })}` : first;
}

/** The short word at the end of its row. */
export function sideOf(card: ComputerCard): string {
  if (isHereCard(card)) return t("computers.hereShort");
  if (card.rental?.costSoFar) return card.rental.costSoFar;
  if (isAsleep(card)) return t("computers.off");
  if (!isReachable(card)) return "";
  if (!card.hasHouse && card.level === Level.LOOK_ONLY) return t("computers.on");
  if (card.level === Level.LOOK_ONLY) return t("level.look");
  return card.appCount === undefined ? t("computers.on") : t("computers.apps", { count: card.appCount });
}

/** As many islands as can be told apart in the sky. The list names them all. */
const MOST_ISLANDS = 8;
export const islandsOf = (cards: ComputerCard[], target: string): IslandSpec[] =>
  cards.filter((card) => card.target !== target && !card.group && (card.hasHouse || isAsleep(card))).slice(0, MOST_ISLANDS)
    .map((card) => ({ id: card.target, name: card.name, world: worldChoice(card.world), glow: isAsleep(card) ? "asleep" : "on", rooms: card.appCount ?? 0 }));

/** What a new computer can be for, and the building that stands for it. */
export const USES: { use: JoinUse; shape: HouseSpec["shape"]; name: string; note: string }[] = [
  { use: JoinUse.OPEN_FROM_HERE, shape: "door", name: "join.door", note: "join.doorNote" },
  { use: JoinUse.LEND_POWER, shape: "shop", name: "join.shop", note: "join.shopNote" },
  { use: JoinUse.SOME_APPS, shape: "cabin", name: "join.cabin", note: "join.cabinNote" },
  { use: JoinUse.OWN_HOUSE, shape: "house", name: "join.house", note: "join.houseNote" },
];
