import { type Change, ChangeKind, type PlanChangeResponse, type Step, StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

/** A download a person should see before saying yes. */
const LARGE_DOWNLOAD = 500 * 1024 * 1024;

/** These always wait for a yes, also when the library has no warning. */
const ALWAYS_ASK: readonly ChangeKind[] = [ChangeKind.CHANGE_COMPUTER, ChangeKind.REMOVE_APP, ChangeKind.STOP_PART, ChangeKind.REMOVE_PART, ChangeKind.GO_BACK];

/** What was made with the app is touched, and no copy of it is made first. */
const hasNoCopy = ({ data }: Change): boolean => data !== undefined && !data.copyFirst;

/** Changes without a copy that the plan itself does not warn about. The page then says it. */
export const silentNoCopy = ({ changes, warnings }: PlanChangeResponse): Change[] => (warnings.length ? [] : changes.filter((one) => hasNoCopy(one) && one.kind !== ChangeKind.REMOVE_APP));

export const downloadOf = (changes: Change[]): number => changes.reduce((sum, one) => sum + Number(one.downloadBytes ?? 0), 0);

/** Nothing is lost, nothing is in the way, nothing large, nothing for good: the yes was already given by pressing. */
export const goesStraight = (plan: PlanChangeResponse): boolean =>
  !plan.blockers.length && !plan.warnings.length && downloadOf(plan.changes) < LARGE_DOWNLOAD && !plan.changes.some((one) => one.lasting || hasNoCopy(one) || ALWAYS_ASK.includes(one.kind));

/** Everything a person reads in a plan, as one text. Its number and its age are not part of that. */
export const contentOf = ({ changes, warnings, blockers, lifts }: PlanChangeResponse): string =>
  JSON.stringify([changes.map(({ kind, subjectId, sentence, broughtAlong, downloadBytes, lasting, data }) => [kind, subjectId, sentence, broughtAlong, String(downloadBytes ?? ""), lasting, data?.copyFirst]), warnings, blockers, lifts.map(({ sentence }) => sentence)]);

/** Names that come along without being asked for, each once. */
export const broughtAlong = (changes: Change[]): string[] => [...new Set(changes.filter((one) => one.broughtAlong).map((one) => one.subjectName))];

export interface SubjectProgress {
  id: string;
  name: string;
  state: StepState;
  kinds: ChangeKind[];
  /** The step that did not work. */
  failed?: Step;
}

const WEIGHT: Record<StepState, number> = {
  [StepState.FAILED]: 5,
  [StepState.WORKING]: 4,
  [StepState.BLOCKED]: 3,
  [StepState.WAITING]: 2,
  [StepState.UNSPECIFIED]: 1,
  [StepState.DONE]: 0,
};

/** One row for each app or part, however many steps it takes. A person counts apps, not steps. */
export function bySubject(steps: Step[]): SubjectProgress[] {
  const rows = new Map<string, SubjectProgress & { started: boolean }>();
  for (const step of steps) {
    if (!step.change) continue;
    const { subjectId, subjectName, kind } = step.change;
    const key = subjectId || step.change.id;
    const row = rows.get(key) ?? { id: key, name: subjectName, state: StepState.DONE, kinds: [], started: false };
    row.kinds.push(kind);
    row.started ||= step.state === StepState.DONE;
    if (WEIGHT[step.state] > WEIGHT[row.state]) row.state = step.state;
    if (step.state === StepState.FAILED) row.failed ??= step;
    rows.set(key, row);
  }
  return [...rows.values()].map(({ started, ...row }) => ({
    ...row,
    // Between two steps an app is still being worked on.
    state: row.state === StepState.WAITING && started ? StepState.WORKING : row.state,
  }));
}
