import { useState } from "react";
import { useLocation, useSearchParams } from "react-router-dom";
import { Target } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { AdaptivePageHeader } from "../components/AdaptivePageHeader";
import { Select } from "@vrooli/react-component-library/Select/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { createGoal, fetchGoals, updateGoalProgress } from "../api/goals";
import { GoalCard } from "../components/GoalCard";
import { selectors } from "../consts/selectors";
import { ObservatoryScene } from "../components/ObservatoryScene";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { fetchGoalDrifts, fetchGoalVariances } from "../api/review";
import { PlannerDialog as Dialog } from "../components/PlannerDialog";
import { overlayActions, submitForm } from "../lib/overlayActions";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";

export function GoalsPage() {
  const { t } = useTranslation();
  const { key: locationKey } = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const goalId = searchParams.get("goal");
  const milestoneId = searchParams.get("milestone");
  const hasSelection = goalId !== null || milestoneId !== null;
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 42rem)");
  const goals = useQuery({ queryKey: ["goals"], queryFn: fetchGoals });
  const variances = useQuery({ queryKey: ["goal-variances"], queryFn: fetchGoalVariances });
  const drifts = useQuery({ queryKey: ["goal-drifts"], queryFn: () => fetchGoalDrifts() });
  const [title, setTitle] = useState("");
  const [purpose, setPurpose] = useState("");
  const [progressMethod, setProgressMethod] = useState("manual");
  const [measureKind, setMeasureKind] = useState("none");
  const [targetAmount, setTargetAmount] = useState("");
  const [targetDate, setTargetDate] = useState("");
  const [filter, setFilter] = useState<"active" | "all" | "completed">("active");
  const [createOpen, setCreateOpen] = useState(false);
  const mutation = useMutation({ mutationFn: createGoal, onSuccess: async () => { setTitle(""); setPurpose(""); setProgressMethod("manual"); setMeasureKind("none"); setTargetAmount(""); setTargetDate(""); setCreateOpen(false); await queryClient.invalidateQueries({ queryKey: ["goals"] }); } });
  const progressMutation = useMutation({ mutationFn: ({ goal, progress }: { goal: Parameters<typeof updateGoalProgress>[0]; progress: bigint }) => updateGoalProgress(goal, progress), onSuccess: async () => { await queryClient.invalidateQueries({ queryKey: ["goals"] }); } });
  const activeGoals = goals.data?.filter((goal) => goal.status === "active").length ?? 0;
  const completedGoals = goals.data?.filter((goal) => goal.status === "complete").length ?? 0;
  const milestoneDrivenGoals = goals.data?.filter((goal) => goal.progressMethod === "milestones").length ?? 0;
  const selectedGoal = goals.data?.find((goal) => goal.id === goalId);
  const filteredGoals = goals.data?.filter((goal) => goal !== selectedGoal && (filter === "all" || (filter === "completed" ? goal.status === "complete" : goal.status !== "complete"))) ?? [];
  const visibleGoals = selectedGoal ? [selectedGoal, ...filteredGoals] : filteredGoals;

  function selectFilter(next: typeof filter) {
    setFilter(next);
    if (hasSelection) {
      setSearchParams((current) => {
        const params = new URLSearchParams(current);
        params.delete("goal");
        params.delete("milestone");
        return params;
      });
    }
  }

  return <ObservatoryScene kind="goals"><section className="planner-surface goals-surface" data-testid={selectors.pages.goals} aria-labelledby="goals-heading">
    <AdaptivePageHeader className="planner-page-header" headingId="goals-heading" eyebrow="Outcomes" title="Goals" description="Name the outcome. Record progress explicitly; time spent is evidence, not achievement." leading={<span className="planner-page-mark" aria-hidden="true"><Target size={21} /></span>} />
    {goals.isError && <p role="alert">Goals are unavailable right now.</p>}
    <div className="goal-overview" aria-label="Goal overview">
      <div className="goal-overview-copy"><span className="card-kicker">A SMALL SET OF TRUE NORTHS</span><h2>Give the week a direction.</h2><p>Goals hold the result you care about. Milestones make the next proof visible; neither turns hours into a promise of achievement.</p></div>
      <dl className="goal-overview-stats"><div><dt>Active</dt><dd>{activeGoals}</dd></div><div><dt>Complete</dt><dd>{completedGoals}</dd></div><div><dt>Milestone-led</dt><dd>{milestoneDrivenGoals}</dd></div></dl>
    </div>
    <div className="goal-toolbar"><div className="goal-filter" role="tablist" aria-label="Goal status"><Button type="button" variant={filter === "active" ? "primary" : "secondary"} role="tab" aria-selected={filter === "active"} onClick={() => selectFilter("active")}>Active</Button><Button type="button" variant={filter === "all" ? "primary" : "secondary"} role="tab" aria-selected={filter === "all"} onClick={() => selectFilter("all")}>All</Button><Button type="button" variant={filter === "completed" ? "primary" : "secondary"} role="tab" aria-selected={filter === "completed"} onClick={() => selectFilter("completed")}>Completed</Button></div><Button type="button" className="goal-new-action primary-action" onClick={() => setCreateOpen(true)}>+ New goal</Button></div>
    <Dialog open={createOpen} title="Chart a new goal" description="Name the result first. Purpose and progress method can stay simple." onClose={() => setCreateOpen(false)} closeLabel="Close new goal" contentClassName="goal-create-dialog" actions={overlayActions({ id: "create-goal", label: mutation.isPending ? t(strings.overlay.creating) : t(strings.overlay.createGoal), onSelect: submitForm("goal-create-form"), primary: true, disabled: mutation.isPending || title.trim() === "", testId: "goal-create-submit" })}>
      <form id="goal-create-form" className="goal-create-card" onSubmit={(event) => { event.preventDefault(); mutation.mutate({ title, purpose, progressMethod, targetBasisPoints: 10000n, targetDate, measure: measureKind === "none" ? undefined : { unit: "currency", targetAmountMinor: Math.round(Number(targetAmount) * 100), currencyCode: "USD", basis: "after_costs_before_tax", recurrence: measureKind === "monthly" ? "recurring" : "one_time", period: measureKind === "monthly" ? "month" : "once" } }); }}>
        <div className="goal-create-heading"><div><span className="card-kicker">NEW OUTCOME</span><h2>What should become true?</h2></div><span className="goal-create-note">Start with a name. Detail can come later.</span></div>
        <FormField label="Goal title" required control={<Input aria-label="Goal title" value={title} onChange={(event) => setTitle(event.target.value)} placeholder="A result worth making room for" />} />
        <FormField label="Purpose" control={<Textarea aria-label="Purpose" value={purpose} onChange={(event) => setPurpose(event.target.value)} placeholder="Why does it matter?" rows={3} />} />
        <FormField label="Outcome measure" control={<Select aria-label="Outcome measure" value={measureKind} onChange={(event) => setMeasureKind(event.target.value)} options={[{ value: "none", label: "No measured target" }, { value: "one-time", label: "One-time currency target" }, { value: "monthly", label: "Recurring monthly currency target" }]} />} />
        {measureKind !== "none" && <div className="goal-measure-fields"><FormField label="Target amount (USD)" required control={<Input aria-label="Target amount in USD" type="number" min="0.01" step="0.01" value={targetAmount} onChange={(event) => setTargetAmount(event.target.value)} placeholder="1000.00" />} /><FormField label="Target date" required control={<Input aria-label="Measured goal target date" type="date" value={targetDate} onChange={(event) => setTargetDate(event.target.value)} />} /><p>Measure earnings after direct costs and platform fees, before personal taxes. Progress stays unknown until supported observations are recorded.</p></div>}
        <div className="goal-create-progress"><FormField label="Progress" control={<Select aria-label="Progress" value={progressMethod} onChange={(event) => setProgressMethod(event.target.value)} options={[{ value: "manual", label: "I will record progress" }, { value: "milestones", label: "Derive from milestones" }]} />} /><button type="submit" hidden aria-hidden="true" /></div>
        {mutation.isError && <p className="goal-form-message" role="alert">That goal could not be saved. Your draft is still here.</p>}
      </form>
    </Dialog>
    {goals.isLoading && <p role="status">Loading goals…</p>}
    {hasSelection && goals.isSuccess && !selectedGoal && <p role="alert">{t(milestoneId === null ? strings.goalMilestone.goalUnavailable : strings.goalMilestone.milestoneUnavailable)}</p>}
    <div className="goal-list">{visibleGoals.map((goal) => <GoalCard
      key={goal.id}
      goal={goal}
      variance={variances.data?.find((item) => item.goalId === goal.id)}
      drift={drifts.data?.find((item) => item.goalId === goal.id)}
      mobile={isMobile}
      progressMutation={progressMutation}
      selection={goal === selectedGoal ? { locationKey, milestoneId } : undefined}
    />)}</div>
    {!goals.isLoading && !goals.isError && visibleGoals.length === 0 && <EmptyState title={filter === "completed" ? "No completed goals yet" : "No goals yet"} description="Create one outcome to give your work a direction." />}
  </section></ObservatoryScene>;
}
