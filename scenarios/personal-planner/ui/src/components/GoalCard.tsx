import { useEffect, useRef, useState, type Ref } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Slider } from "@vrooli/react-component-library/Slider/1.2.7";
import type { Milestone } from "@vrooli/proto-types/personal-planner/v1/goals/goals_pb";

import { completeMilestone, createMilestone, fetchGoalTargetDateHistory, fetchMilestones, updateGoalTargetDate, type PlannerGoal, type updateGoalProgress } from "../api/goals";
import { fetchWorkItemsForLinking } from "../api/work";
import type { GoalDrift, GoalVariance } from "../api/review";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function GoalCard({ goal, variance, drift, progressMutation, selection, mobile = false }: {
  goal: PlannerGoal;
  variance?: GoalVariance;
  drift?: GoalDrift;
  progressMutation: { mutate: (value: { goal: Parameters<typeof updateGoalProgress>[0]; progress: bigint }) => void };
  selection?: { locationKey: string; milestoneId: string | null };
  mobile?: boolean;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const milestones = useQuery({ queryKey: ["milestones", goal.id], queryFn: () => fetchMilestones(goal.id) });
  const targetDateHistory = useQuery({ queryKey: ["goal-target-date-history", goal.id], queryFn: () => fetchGoalTargetDateHistory(goal.id) });
  const work = useQuery({ queryKey: ["work-items", "linking"], queryFn: fetchWorkItemsForLinking });
  const [title, setTitle] = useState("");
  const [criteria, setCriteria] = useState("");
  const [dueDate, setDueDate] = useState("");
  const [linkedWorkItemId, setLinkedWorkItemId] = useState("");
  const [prerequisiteMilestoneIds, setPrerequisiteMilestoneIds] = useState<string[]>([]);
  const [progress, setProgress] = useState(() => Number(goal.progressBasisPoints));
  const [targetDate, setTargetDate] = useState(() => goal.targetDate ?? drift?.targetDate ?? "");
  const [targetDateReason, setTargetDateReason] = useState("");
  const detailHeading = useRef<HTMLHeadingElement>(null);
  const goalHeadingId = `goal-heading-${goal.id}`;
  const allMilestones = milestones.data ?? [];
  const hasMilestoneSelection = selection != null && selection.milestoneId !== null;
  const selectedMilestone = hasMilestoneSelection
    ? allMilestones.find((milestone) => milestone.id === selection.milestoneId && milestone.goalId === goal.id)
    : undefined;
  const orderedMilestones = selectedMilestone
    ? [selectedMilestone, ...allMilestones.filter((milestone) => milestone !== selectedMilestone)]
    : allMilestones;
  const waitingForMilestone = hasMilestoneSelection && milestones.isPending;
  const milestoneUnavailable = hasMilestoneSelection && !waitingForMilestone && !selectedMilestone;
  const focusKey = waitingForMilestone ? undefined : selection?.locationKey;
  useEffect(() => {
    const heading = detailHeading.current;
    if (focusKey === undefined || !heading) return;
    heading.focus({ preventScroll: true });
    heading.scrollIntoView?.({ block: "center", behavior: "instant" });
  }, [focusKey, selectedMilestone?.id]);
  const goalMeasure = goal.measure;
  const measureTarget = goalMeasure ? (() => {
    const formatter = new Intl.NumberFormat(undefined, { style: "currency", currency: goalMeasure.currencyCode });
    const divisor = 10 ** (formatter.resolvedOptions().maximumFractionDigits ?? 2);
    const amount = formatter.format(goalMeasure.targetAmountMinor / divisor);
    const frequency = goalMeasure.recurrence === "recurring" ? "per month recurring" : "one time";
    return `${amount} ${frequency} · after costs, before tax · by ${goal.targetDate}`;
  })() : null;
  useEffect(() => setProgress(Number(goal.progressBasisPoints)), [goal.progressBasisPoints]);
  useEffect(() => setTargetDate(goal.targetDate ?? drift?.targetDate ?? ""), [goal.targetDate, drift?.targetDate]);
  const createMutation = useMutation({ mutationFn: createMilestone, onSuccess: async () => { setTitle(""); setCriteria(""); setDueDate(""); setLinkedWorkItemId(""); setPrerequisiteMilestoneIds([]); await queryClient.invalidateQueries({ queryKey: ["milestones", goal.id] }); await queryClient.invalidateQueries({ queryKey: ["goals"] }); } });
  const completeMutation = useMutation({ mutationFn: completeMilestone, onSuccess: async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ["milestones", goal.id] }),
      queryClient.invalidateQueries({ queryKey: ["goals"] }),
    ]);
  } });
  const targetMutation = useMutation({ mutationFn: () => updateGoalTargetDate({ id: goal.id, targetDate, reason: targetDateReason, expectedRevision: goal.revision }), onSuccess: async () => { setTargetDateReason(""); await queryClient.invalidateQueries({ queryKey: ["goals"] }); await queryClient.invalidateQueries({ queryKey: ["goal-target-date-history", goal.id] }); await queryClient.invalidateQueries({ queryKey: ["goal-drifts"] }); await queryClient.invalidateQueries({ queryKey: ["goal-variances"] }); } });
  const focusGoal = selection != null && !selectedMilestone && !waitingForMilestone;
  const goalSummary = <div className="goal-card-main"><div className="goal-card-copy"><div className="goal-card-meta"><span className="card-kicker">{goal.status} · {goal.progressMethod}</span><span>{milestones.data ? `${milestones.data.filter((m) => m.status === "complete").length}/${milestones.data.length} proofs complete` : "Proofs loading"}</span></div><h2 id={goalHeadingId} ref={focusGoal ? detailHeading : undefined} tabIndex={focusGoal ? -1 : undefined}>{goal.title}</h2><p>{goal.purpose || "No purpose recorded yet."}</p>{measureTarget && <p className="goal-measure" aria-label="Measured goal target">{measureTarget}</p>}</div>
      <div className="goal-progress">{goal.measure ? <>
        <FormField label="Progress" control={<output aria-label="Progress unknown">Unknown until measured evidence is recorded</output>} />
        <p>Task and milestone completion do not establish this outcome.</p>
      </> : <>
        {goal.progressMethod === "milestones" ? <span className="card-kicker">{t(strings.goalMilestone.progress)}</span> :
          <FormField label="Progress" control={<Slider aria-label="Progress" min={0} max={10000} step={100} value={progress} onChange={setProgress} onChangeCommit={(value) => progressMutation.mutate({ goal, progress: BigInt(Math.round(value)) })} formatValue={(value) => `${Math.round(value / 100)}% complete`} showValue="none" />} />}
        <output aria-label={`${Math.round(progress / 100)}% complete`}>{Math.round(progress / 100)}%</output>
        <div className="goal-progress-meter" aria-hidden="true"><span style={{ inlineSize: `${Math.max(0, Math.min(100, progress / 100))}%` }} /></div>
      </>}</div>
    </div>;
  const milestoneSection = <section className="milestone-section" aria-labelledby={`milestones-${goal.id}`}>
      <div className="milestone-heading"><div><span className="card-kicker">Next proof</span><h3 id={`milestones-${goal.id}`}>Milestones</h3></div><span className="milestone-count">{milestones.data?.filter((m) => m.status === "complete").length ?? 0}/{milestones.data?.length ?? 0} complete</span></div>
      {waitingForMilestone && <p role="status">{t(strings.goalMilestone.loadingSelectedMilestone)}</p>}
      {milestoneUnavailable ? <p role="alert">{t(strings.goalMilestone.milestoneUnavailable)}</p> :
        milestones.isError && <p role="alert">Milestones are unavailable right now.</p>}
      <div className="milestone-list">{milestones.data?.length === 0 && <EmptyState className="planner-empty-state" title="No milestones yet" description="Add one proof point to make this outcome observable." />}{orderedMilestones.map((milestone) => <MilestoneRow key={milestone.id} milestone={milestone} allMilestones={allMilestones}
        headingRef={milestone === selectedMilestone ? detailHeading : undefined}
        linkedWorkTitle={work.data?.find((item) => item.id === milestone.linkedWorkItemId)?.title}
        onComplete={() => completeMutation.mutate(milestone)} />)}</div>
      <form className="milestone-form" onSubmit={(event) => { event.preventDefault(); createMutation.mutate({ goalId: goal.id, title, criteria, dueDate, linkedWorkItemId, prerequisiteMilestoneIds }); }}>
        <FormField label="Milestone title" required control={<Input aria-label="Milestone title" value={title} onChange={(event) => setTitle(event.target.value)} placeholder="A proof point" />} />
        <FormField label="Completion criteria" control={<Input aria-label="Completion criteria" value={criteria} onChange={(event) => setCriteria(event.target.value)} placeholder="What makes it true?" />} />
        <FormField label="Due date" control={<Input aria-label="Due date" type="date" value={dueDate} onChange={(event) => setDueDate(event.target.value)} />} />
        <FormField label="Linked work" control={<Select aria-label="Linked work" value={linkedWorkItemId} onChange={(event) => setLinkedWorkItemId(event.target.value)} options={[{ value: "", label: "No work linked" }, ...(work.data?.map((item) => ({ value: item.id, label: item.title })) ?? [])]} />} />
        {milestones.data && milestones.data.length > 0 && <fieldset><legend>Prerequisites</legend>{milestones.data.filter((milestone) => milestone.status !== "complete").map((milestone) => <Checkbox key={milestone.id} className="milestone-prerequisite" label={milestone.title} checked={prerequisiteMilestoneIds.includes(milestone.id)} onCheckedChange={(checked) => setPrerequisiteMilestoneIds((current) => checked ? [...current, milestone.id] : current.filter((id) => id !== milestone.id))} />)}</fieldset>}
        <Button type="submit" variant="secondary" disabled={createMutation.isPending} pending={createMutation.isPending} pendingLabel="Adding…">Add milestone</Button>
      </form>
    </section>;
  return <article className={`goal-card ${mobile ? "goal-card-mobile" : "goal-card-desktop"}`} aria-labelledby={goalHeadingId}>
    {mobile && <div className="goal-mobile-head"><span className="card-kicker">{goal.status} · {goal.progressMethod}</span><strong>{goal.measure ? "Unknown" : `${Math.round(progress / 100)}%`}</strong></div>}
    {selection && goalSummary}
    {hasMilestoneSelection && milestoneSection}
    {variance && <p className={`goal-variance ${variance.deltaDays < 0 ? "variance-early" : variance.deltaDays > 0 ? "variance-over" : "variance-on-time"}`} aria-label={`Completed ${variance.label}`}>✦ {variance.label} · planned {variance.targetDate}</p>}
    {drift && goal.status === "active" && drift.label !== "On pace" && <p className={`goal-variance ${drift.driftBasis < 0 ? "variance-over" : "variance-early"}`} aria-label={`Goal ${drift.label}`}>↗ {drift.label} · {Math.abs(Math.round(drift.driftBasis / 100))}% gap</p>}
    {goal.status === "active" && <form className="goal-target-form" onSubmit={(event) => { event.preventDefault(); targetMutation.mutate(); }}><FormField label="Target date" control={<Input aria-label={`Target date for ${goal.title}`} type="date" value={targetDate} onChange={(event) => setTargetDate(event.target.value)} />} /><FormField label="Reason for change" required control={<Input aria-label={`Reason for target date change for ${goal.title}`} value={targetDateReason} onChange={(event) => setTargetDateReason(event.target.value)} placeholder="What changed?" />} /><Button type="submit" variant="secondary" disabled={targetMutation.isPending || !targetDateReason.trim()} pending={targetMutation.isPending} pendingLabel="Saving…">Save target</Button></form>}
    <section className="goal-target-history" aria-label={`Target date history for ${goal.title}`}><h3>Target date history</h3>{targetDateHistory.isError && <p role="alert">Target date history is unavailable right now.</p>}{targetDateHistory.data?.length === 0 && <p>No target date changes recorded.</p>}<ol>{targetDateHistory.data?.map((entry) => <li key={`${entry.revision}-${entry.changedAt}`}><strong>{entry.previousTargetDate || "No date"} → {entry.targetDate || "No date"}</strong><span>{entry.reason}</span><time dateTime={entry.changedAt}>{new Date(entry.changedAt).toLocaleString()}</time></li>)}</ol></section>
    {!selection && goalSummary}
    {!hasMilestoneSelection && milestoneSection}
  </article>;
}

function MilestoneRow({ milestone, allMilestones, linkedWorkTitle, headingRef, onComplete }: { milestone: Milestone; allMilestones: Milestone[]; linkedWorkTitle?: string; headingRef?: Ref<HTMLHeadingElement>; onComplete: () => void }) {
  const { t } = useTranslation();
  const prerequisiteIds = milestone.prerequisiteMilestoneIds ?? [];
  const prerequisites = prerequisiteIds.map((id) => allMilestones.find((candidate) => candidate.id === id)?.title ?? id);
  const blocked = prerequisiteIds.some((id) => allMilestones.find((candidate) => candidate.id === id)?.status !== "complete");
  return <div className={`milestone-row ${milestone.status === "complete" ? "is-complete" : ""}`}>
    <div>
      <h4 ref={headingRef} tabIndex={headingRef ? -1 : undefined}>{milestone.title}</h4>
      {milestone.criteria && <span>{milestone.criteria}</span>}
      {milestone.dueDate && <small>Due {milestone.dueDate}</small>}
      {milestone.linkedWorkItemId && <small>{linkedWorkTitle ? t(strings.goalMilestone.linkedWorkTitle, { title: linkedWorkTitle }) : t(strings.goalMilestone.linkedWork)}</small>}
      {prerequisites.length > 0 && <small>After {prerequisites.join(", ")}</small>}
    </div>
    {milestone.status === "complete" ? <span className="milestone-status">Complete</span> : <Button type="button" size="sm" shape="square" onClick={onComplete} disabled={blocked}>{blocked ? "Waiting" : "Mark complete"}</Button>}
  </div>;
}
