import { type FileChange, type GetJobRunResponse, JobState, type Repeat } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { t } from "../i18n";

/** "3 broke. 3 fixed." Counted by the project's own tests, and left out when nobody counted. */
export function outcome({ before, after, files }: GetJobRunResponse): string {
  if (!before) return t("job.finished");
  const say = (word: string, count: number): string => t(`job.${word}`, { count });
  if (!before.failed) return before.passed ? say("allPass", before.passed) : t("job.finished");
  if (!after) return say("broke", before.failed);
  const fixed = Math.max(0, before.failed - after.failed);
  if (after.failed > before.failed) return `${say("broke", before.failed)} ${say("nowBroken", after.failed)}`;
  return `${say("broke", before.failed)} ${fixed ? say("fixed", fixed) : files.length ? t("job.noneFixed") : ""}`.trim();
}

/** "4 minutes". Seconds only when there is nothing larger. */
export function tookTime({ startedAt, finishedAt }: GetJobRunResponse): string {
  if (!startedAt || !finishedAt) return "";
  const seconds = Math.max(1, Math.round((timestampMs(finishedAt) - timestampMs(startedAt)) / 1000));
  return seconds < 90 ? t("job.seconds", { count: seconds }) : t("job.minutes", { count: Math.round(seconds / 60) });
}

export const linesOf = ({ linesAdded, linesRemoved }: FileChange): string => `−${linesRemoved} +${linesAdded}`;

const DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;
export const WORKDAYS: string[] = DAYS.slice(0, 5);

const isNight = (at: string): boolean => at < "06:00" || at >= "21:00";

/** "every night at 02:00", "on Monday and Friday at 02:00". */
export function whenOf({ at, days }: Pick<Repeat, "at" | "days">): string {
  if (!days.length || days.length === DAYS.length) return t(isNight(at) ? "repeat.nightly" : "repeat.daily", { at });
  if (days.length === WORKDAYS.length && WORKDAYS.every((day) => days.includes(day))) return t("repeat.workdays", { at });
  return t("repeat.on", { days: days.map((day) => t(`day.${day}`)).join(", "), at });
}

export const isOver = (state: JobState): boolean => state !== JobState.WORKING && state !== JobState.UNSPECIFIED;
