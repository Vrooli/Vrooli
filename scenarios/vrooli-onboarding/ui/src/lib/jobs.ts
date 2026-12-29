import { type FileChange, type GetJobFormResponse, type GetJobRunResponse, JobState, type Repeat } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import type { Choices } from "../api/jobs";
import { sentencesOf } from "./paragraph";
import { t } from "../i18n";
import { isRecord } from "./values";

/** What the page of a running job needs to offer the same again. */
export interface AskedJob {
  appId: string;
  jobId: string;
  choices: Choices;
}

export function jobFromHistory(data: unknown): AskedJob | undefined {
  if (!isRecord(data) || typeof data.appId !== "string" || typeof data.jobId !== "string" || !isChoices(data.choices)) return undefined;
  return { appId: data.appId, jobId: data.jobId, choices: data.choices };
}

const isChoices = (value: unknown): value is Choices =>
  isRecord(value) && Object.values(value).every((choice) => typeof choice === "string");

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

/** Start and Repeat describe and submit the same job. An agent that can add to a
 * bill must be chosen by the person, even if it is the computer's first choice. */
export function jobTerms(form: GetJobFormResponse, picked: Choices) {
  const { helpers, paragraph, rules } = form;
  const defaults = Object.fromEntries(rules.map((rule) => [rule.id, rule.value]));
  const choices: Choices = { ...defaults, ...picked };
  const report = choices.what === "tell";
  const helper = helpers.find((one) => one.id === choices.who);
  const chooseAgent = !report && !picked.who && helper?.costsExtra && !helper.missing;
  if (report) {
    delete choices.who;
    delete choices.ask;
  } else if (chooseAgent) {
    delete choices.who;
  }
  const question = report
    ? sentencesOf(paragraph).find((parts) => parts.some(({ piece }) => piece.case === "ruleId" && piece.value === "what")) ?? paragraph
    : paragraph;
  const shown = chooseAgent ? rules.map((rule) => rule.id === "who" ? { ...rule, label: t("job.agent"), value: "" } : rule) : rules;

  // The service supplies reasons for the initial selection and availability for
  // each alternative. Editing the project or approval rule cannot clear either.
  const original = choices.what === defaults.what && choices.who === defaults.who;
  const blockers = original ? [...form.blockers] : [];
  const what = rules.find((rule) => rule.id === "what")?.choices.find((one) => one.value === choices.what);
  if (!blockers.length && what && !what.available) blockers.push(what.detail || t("job.changed"));
  if (!blockers.length && !report && helper?.missing) blockers.push(helper.missing);
  if (!blockers.length && Object.entries(choices).some(([id, value]) => {
    const rule = rules.find((one) => one.id === id);
    return !rule || !value || (rule.choices.length > 0 && !rule.choices.some((one) => one.value === value && one.available));
  })) blockers.push(t("job.changed"));
  const cost = !report && !chooseAgent && helper ? helper.cost || (helper.costsExtra ? t("job.costUnknown") : "") : "";
  return { choices, question, rules: shown, blockers, report, cost, metered: helper?.costsExtra, chooseAgent, blocked: !!chooseAgent || blockers.length > 0 };
}
