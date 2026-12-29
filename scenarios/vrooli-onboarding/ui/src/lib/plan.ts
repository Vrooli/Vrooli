import { type Change, ChangeKind, type PlanChangeResponse, type Step, StepState, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

/** A drive can hold several apps. Peak is a conservative sum of the
 * individual commitments. Leave the largest reserve free once per drive. */
export function costsOf({ changes, blockedSpace }: PlanChangeResponse) {
  const drives = new Map<string, {
    drive: string; free: bigint; peak: bigint; retained: bigint; recovery: bigint; reuse: bigint;
    reserve: bigint; allowance: bigint; estimated: boolean; uses: Set<string>;
  }>();
  for (const { space } of [...changes, { space: blockedSpace }]) {
    for (const volume of space) {
      const cost = drives.get(volume.id) ?? {
        drive: volume.drive, free: volume.freeBytes, peak: 0n, retained: 0n, recovery: 0n, reuse: 0n,
        reserve: 0n, allowance: 0n, estimated: false, uses: new Set<string>(),
      };
      cost.free = cost.free < volume.freeBytes ? cost.free : volume.freeBytes;
      cost.peak += volume.peakBytes;
      cost.retained += volume.retainedBytes;
      cost.recovery += volume.recoveryBytes;
      cost.reuse += volume.reuseBytes;
      cost.reserve = cost.reserve > volume.reserveBytes ? cost.reserve : volume.reserveBytes;
      cost.allowance += volume.allowanceBytes;
      cost.estimated ||= volume.estimated;
      for (const use of volume.uses) cost.uses.add(use);
      drives.set(volume.id, cost);
    }
  }
  return [...drives.values()];
}

/** A brand new app can have an empty data plan. An existing copy or an
 * unprotected write always needs its own explanation. */
export function usesExistingData({ data, keptReleases }: Change): boolean {
  return keptReleases.length > 0 || Boolean(data && (!data.copyFirst || data.bytes > 0n || data.copies.length > 0));
}

/** A single ordinary addition can describe its mode, room and footprint in
 * one paragraph. Keep the full review for mixed plans and any data change. */
export function ordinaryAddition(plan: PlanChangeResponse, wishes: Wish[]): Change | undefined {
  if (!plan.desktop || wishes.length !== 1 || plan.lifts.length || plan.blockers.length || plan.warnings.length) return;
  const request = wishes[0]?.wish;
  if (request?.case !== "addApp" || request.value.mode !== undefined || request.value.tryAgain || request.value.withoutCopy) return;
  if (plan.changes.some((one) => one.subjectId !== request.value.appId || one.lasting || usesExistingData(one) ||
    ![ChangeKind.ADD_APP, ChangeKind.SET_MODE, ChangeKind.SET_ROOM].includes(one.kind))) return;
  const added = plan.changes.filter((one) => one.kind === ChangeKind.ADD_APP);
  const [item] = added;
  if (item && added.length === 1 && item.space.length && item.downloadBytes !== undefined) return item;
}

/** A download a person should see before saying yes. */
const LARGE_DOWNLOAD = 500 * 1024 * 1024;

/** These always wait for a yes, also when the library has no warning. */
const ALWAYS_ASK: readonly ChangeKind[] = [ChangeKind.CHANGE_COMPUTER, ChangeKind.REMOVE_APP, ChangeKind.RESET_APP, ChangeKind.INSTALL_PART, ChangeKind.STOP_PART, ChangeKind.REMOVE_PART, ChangeKind.GO_BACK];

/** What was made with the app is touched, and no copy of it is made first. */
const hasNoCopy = ({ data }: Change): boolean => data !== undefined && !data.copyFirst;

/** Changes without a copy that the plan itself does not warn about. The page then says it. */
export const silentNoCopy = ({ changes, warnings }: PlanChangeResponse): Change[] => (warnings.length ? [] : changes.filter((one) => hasNoCopy(one) && one.kind !== ChangeKind.REMOVE_APP && one.kind !== ChangeKind.RESET_APP));

/** An absent transfer size on a package or shared tool is unknown.
 * Setting a preference or giving an existing app a room transfers nothing. */
const MAY_DOWNLOAD = [ChangeKind.ADD_APP, ChangeKind.UPDATE_APP, ChangeKind.INSTALL_PART, ChangeKind.CHANGE_COMPUTER];

export function downloadOf(changes: Change[]): { bytes: bigint; complete: boolean } {
  let bytes = 0n;
  let complete = true;
  for (const change of changes) {
    if (change.downloadBytes !== undefined) bytes += change.downloadBytes;
    else if (MAY_DOWNLOAD.includes(change.kind)) complete = false;
  }
  return { bytes, complete };
}

/** A desktop installation always gets a review and a separate confirmation. */
export function goesStraight(plan: PlanChangeResponse): boolean {
  const { bytes, complete } = downloadOf(plan.changes);
  return !plan.desktop && complete && !plan.blockers.length && !plan.warnings.length && bytes < LARGE_DOWNLOAD &&
    !plan.changes.some((one) => one.lasting || hasNoCopy(one) || ALWAYS_ASK.includes(one.kind));
}

/** A fresh server-side identity or changed costs require fresh consent. Free
 * space is measured again on apply and only changes the decision if it no longer fits. */
export const contentOf = ({ changes, warnings, blockers, lifts, desktop, planDigest }: PlanChangeResponse): string =>
  JSON.stringify([
    desktop ? planDigest : "",
    changes.map(({ kind, subjectId, sentence, broughtAlong, downloadBytes, lasting, data, version, included, reused, space }) =>
      [kind, subjectId, sentence, broughtAlong, downloadBytes, lasting, data?.copyFirst, version, included, reused,
        space.map(({ id, drive, uses, peakBytes, retainedBytes, recoveryBytes, reserveBytes, allowanceBytes, estimated, reuseBytes }) =>
          [id, drive, uses, peakBytes, retainedBytes, recoveryBytes, reserveBytes, allowanceBytes, estimated, reuseBytes])]),
    warnings, blockers, lifts.map(({ sentence }) => sentence),
  ], (_, value: unknown) => typeof value === "bigint" ? value.toString() : value);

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
