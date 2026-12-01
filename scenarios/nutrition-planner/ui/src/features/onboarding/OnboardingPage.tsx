import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowRight, Check } from "lucide-react";
import { Link } from "react-router-dom";
import { Code, ConnectError } from "@connectrpc/connect";
import { applyProfile, getProfile, saveProfileDraft } from "../../api/profile";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const steps = [strings.setupWizard.diet, strings.setupWizard.allergies, strings.setupWizard.kitchen, strings.setupWizard.priorities] as const;
const appliances = ["oven", "stove", "microwave", "air_fryer", "blender", "rice_cooker", "slow_cooker", "none"] as const;
const presets = ["everything", "vegan", "vegetarian", "pescatarian", "plant-forward", "my-own-way"] as const;
const mealSlots = ["breakfast", "lunch", "dinner"] as const;
const setupOption = "flex min-h-11 items-center gap-2 rounded border border-app-border px-3 py-2 has-[:checked]:border-app-primary has-[:checked]:bg-app-surface-muted";
type MealCounts = { matching: bigint; needsReview: bigint; excluded: bigint };

function SetupReady({ workspaceId, counts, onEdit }: { workspaceId: string; counts?: MealCounts; onEdit: () => void }) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus(); }, []);
  const workspace = new URLSearchParams({ workspace: workspaceId });
  const copy = strings.setupReady;
  return <section aria-labelledby="setup-heading" className="max-w-3xl rounded-xl border border-app-border bg-app-surface p-5 text-app-foreground shadow-subtle sm:p-8">
    <div className="mb-4 grid size-12 place-items-center rounded-full bg-app-surface-muted text-app-success"><Check aria-hidden="true" size={24} /></div>
    <h1 id="setup-heading" ref={heading} tabIndex={-1} className="text-3xl font-semibold">{t(copy.title)}</h1>
    <div role="status" className="mt-2 space-y-4">
      <p className="text-app-muted-foreground">{t(copy.applied)}</p>
      {counts && <dl className="grid grid-cols-3 gap-2 rounded-lg border border-app-border bg-app-surface-muted p-3 text-sm sm:gap-4">
        <div><dt className="text-app-muted-foreground">{t(copy.fits)}:</dt><dd className="font-semibold">{counts.matching.toString()}</dd></div>
        <div><dt className="text-app-muted-foreground">{t(copy.needsReview)}:</dt><dd className="font-semibold">{counts.needsReview.toString()}</dd></div>
        <div><dt className="text-app-muted-foreground">{t(copy.excluded)}:</dt><dd className="font-semibold">{counts.excluded.toString()}</dd></div>
      </dl>}
      {counts?.matching === 0n && <p className="text-sm leading-relaxed text-app-muted-foreground">{t(copy.noMatches)}</p>}
    </div>
    <div className="mt-5 flex flex-wrap gap-2">
      <Link to={`/meals?${workspace}#meal-name`} className="inline-flex min-h-11 items-center gap-2 rounded-md bg-app-primary px-4 font-semibold text-app-primary-foreground">
        {t(copy.addMeal)} <ArrowRight aria-hidden="true" size={17} />
      </Link>
      <Link to={`/meals/explore?${workspace}`} className="inline-flex min-h-11 items-center rounded-md border border-app-border px-4 font-medium">{t(copy.explore)}</Link>
      <Link to={`/?${workspace}`} className="inline-flex min-h-11 items-center rounded-md border border-app-border px-4 font-medium">{t(copy.today)}</Link>
    </div>
    <button type="button" className="mt-3 min-h-11 text-sm font-medium text-app-primary underline" onClick={onEdit}>{t(copy.edit)}</button>
  </section>;
}

export function OnboardingPage() {
  const { t } = useTranslation();
  const [step, setStep] = useState(0);
  const [workspaceId, setWorkspaceId] = useState("");
  const [revision, setRevision] = useState(0n);
  const [stale, setStale] = useState(false);
  const [preset, setPreset] = useState("everything");
  const [allergies, setAllergies] = useState("");
  const [selectedAppliances, setSelectedAppliances] = useState<string[]>([]);
  const [cost, setCost] = useState(0.34);
  const [effort, setEffort] = useState(0.33);
  const [variety, setVariety] = useState(0.33);
  const [selectedMealSlots, setSelectedMealSlots] = useState<string[]>([]);
  const [status, setStatus] = useState<"loading" | "ready" | "saving" | "saved" | "error">("loading");
  const [error, setError] = useState("");
  const [mealCounts, setMealCounts] = useState<MealCounts>();

  const draft = useMemo(() => JSON.stringify({ step, preset, allergies, appliances: selectedAppliances, cost, effort, variety, mealSlots: selectedMealSlots }), [step, preset, allergies, selectedAppliances, cost, effort, variety, selectedMealSlots]);
  useEffect(() => {
    let mounted = true;
    void ensureWorkspace().then(async (workspace) => {
      const existing = await getProfile(workspace.id).catch((reason: unknown) => {
        if (reason instanceof ConnectError && reason.code === Code.NotFound) return undefined;
        throw reason;
      });
      if (!mounted) return;
      setWorkspaceId(workspace.id);
      setRevision(existing?.revision ?? 0n);
      if (existing) {
        if (existing.preset) setPreset(existing.preset);
        setAllergies(existing.allergies.join(", "));
        setSelectedAppliances(existing.appliances);
        setCost(existing.costWeight);
        setEffort(existing.effortWeight);
        setVariety(existing.varietyWeight);
      }
      let setupCompleted = false;
      if (existing?.draftJson) {
        try {
          const saved = JSON.parse(existing.draftJson) as { step?: number; preset?: string; allergies?: string; appliances?: string[]; cost?: number; effort?: number; variety?: number; mealSlots?: string[]; setupCompleted?: boolean };
          setupCompleted = saved.setupCompleted === true;
          if (typeof saved.step === "number") setStep(Math.min(3, Math.max(0, saved.step)));
          if (saved.step !== steps.length - 1) {
            if (saved.preset) setPreset(saved.preset);
            if (typeof saved.allergies === "string") {
              setAllergies([...new Set([...existing.allergies, ...enteredAllergies(saved.allergies)])].join(", "));
            }
            if (saved.appliances) setSelectedAppliances(saved.appliances);
            if (typeof saved.cost === "number") setCost(saved.cost);
            if (typeof saved.effort === "number") setEffort(saved.effort);
            if (typeof saved.variety === "number") setVariety(saved.variety);
          }
          if (Array.isArray(saved.mealSlots)) setSelectedMealSlots(saved.mealSlots.filter((slot) => mealSlots.includes(slot as typeof mealSlots[number])));
        } catch { setError("Your saved setup draft could not be read; starting with a blank draft."); }
      }
      setStatus(setupCompleted ? "saved" : "ready");
    }).catch((err: unknown) => { if (mounted) { setError(err instanceof Error ? err.message : "Unable to load setup."); setStatus("error"); } });
    return () => { mounted = false; };
  }, []);

  async function next() {
    if (!workspaceId || stale) return;
    setStatus("saving"); setError("");
    try {
      const saved = await saveProfileDraft(workspaceId, draft);
      if (saved.revision !== revision + 1n) {
        throw new ConnectError("The workspace profile changed during setup.", Code.Aborted);
      }
      setRevision(saved.revision);
      if (step < steps.length - 1) {
        setStep((current) => current + 1);
        setStatus("ready");
        return;
      }
      const result = await applyProfile({
        workspaceId, expectedRevision: saved.revision, completeSetup: true, preset,
        excludedGroups: saved.excludedGroups, allergies: enteredAllergies(allergies),
        appliances: selectedAppliances.filter((value) => value !== "none"), cookware: saved.cookware, tools: saved.tools,
        costWeight: cost, effortWeight: effort, varietyWeight: variety,
      });
      setRevision(result.profile.revision);
      setMealCounts({ matching: result.matchingMeals, needsReview: result.needsReviewMeals, excluded: result.excludedMeals });
      setStatus("saved");
    } catch (err: unknown) {
      if (err instanceof ConnectError && err.code === Code.Aborted) {
        setStale(true);
        setError(t(strings.kitchenPreferences.profileChanged));
      } else {
        setError(err instanceof Error ? err.message : "Setup was not saved. Your answers are still here.");
      }
      setStatus("error");
    }
  }

  function toggleAppliance(value: string) { setSelectedAppliances((current) => value === "none" ? (current.includes("none") ? [] : ["none"]) : current.filter((item) => item !== "none").includes(value) ? current.filter((item) => item !== value) : [...current.filter((item) => item !== "none"), value]); }

  if (status === "saved") {
    return <SetupReady workspaceId={workspaceId} counts={mealCounts} onEdit={() => {
      setStep(0);
      setMealCounts(undefined);
      setStatus("ready");
    }} />;
  }

  const copy = strings.setupWizard;
  const weights = [
    { label: copy.cost, value: cost, update: setCost },
    { label: copy.effort, value: effort, update: setEffort },
    { label: copy.variety, value: variety, update: setVariety },
  ];
  return <section aria-labelledby="setup-heading" className="flex max-w-3xl flex-col gap-5 text-app-foreground sm:gap-6">
    <header>
      <p className="text-sm font-medium uppercase tracking-wide text-app-muted-foreground">{t(copy.eyebrow)}</p>
      <h1 id="setup-heading" className="text-3xl font-semibold">{t(copy.title)}</h1>
      <p className="mt-2 text-app-muted-foreground">{t(copy.draft)}</p>
    </header>
    <ol aria-label={t(copy.steps)} className="grid grid-cols-4 gap-2">{steps.map((label, index) => (
      <li key={label} aria-current={index === step ? "step" : undefined} className={`rounded border p-2 text-center text-sm ${index === step ? "border-app-primary bg-app-surface-muted font-semibold" : "border-app-border"}`}>
        {index + 1}. {t(label)}
      </li>
    ))}</ol>
    <div className="rounded-lg border border-app-border bg-app-surface p-4 shadow-subtle sm:p-5">
      {step === 0 && <fieldset>
        <legend className="text-lg font-semibold">{t(copy.patternQuestion)}</legend>
        <div className="mt-4 grid gap-2 sm:grid-cols-2">{presets.map((value) => (
          <label key={value} className={setupOption}><input type="radio" className="accent-app-primary" name="preset" value={value} checked={preset === value} onChange={() => setPreset(value)} />{value}</label>
        ))}</div>
      </fieldset>}
      {step === 1 && <div>
        <label className="text-lg font-semibold" htmlFor="allergies">{t(copy.allergyQuestion)}</label>
        <input id="allergies" value={allergies} onChange={(event) => setAllergies(event.target.value)} className="mt-4 min-h-11 w-full rounded border border-app-border bg-app-background px-3 text-app-foreground placeholder:text-app-muted-foreground" placeholder={t(copy.allergyExample)} />
        <p className="mt-2 text-sm text-app-muted-foreground">{t(copy.allergyHelp)}</p>
      </div>}
      {step === 2 && <fieldset>
        <legend className="text-lg font-semibold">{t(copy.kitchenQuestion)}</legend>
        <div className="mt-4 grid gap-2 sm:grid-cols-2">{appliances.map((value) => (
          <label key={value} className={setupOption}>
            <input type="checkbox" className="accent-app-primary" checked={selectedAppliances.includes(value)} onChange={() => toggleAppliance(value)} />
            {value === "none" ? t(copy.noAppliances) : value.replace("_", " ")}
          </label>
        ))}</div>
      </fieldset>}
      {step === 3 && <>
        <fieldset>
          <legend className="text-lg font-semibold">{t(copy.mealQuestion)}</legend>
          <p className="mt-1 text-sm text-app-muted-foreground">{t(copy.mealHelp)}</p>
          <div className="mt-3 grid gap-2 sm:grid-cols-3">{mealSlots.map((value) => (
            <label key={value} className={`${setupOption} capitalize`}>
              <input type="checkbox" className="accent-app-primary" checked={selectedMealSlots.includes(value)} onChange={() => setSelectedMealSlots((current) =>
                current.includes(value) ? current.filter((item) => item !== value) : [...current, value],
              )} />{value}
            </label>
          ))}</div>
        </fieldset>
        <fieldset className="mt-5">
          <legend className="text-lg font-semibold">{t(copy.priorityQuestion)}</legend>
          <div className="mt-4 grid gap-4">{weights.map(({ label, value, update }) => (
            <label key={label} className="grid gap-1 text-sm">{t(label)}: {value.toFixed(2)}
              <input type="range" className="accent-app-primary" min="0" max="1" step="0.01" value={value} onChange={(event) => update(Number(event.target.value))} />
            </label>
          ))}</div>
          <p className="mt-3 text-sm text-app-muted-foreground">{t(copy.priorityHelp)}</p>
        </fieldset>
      </>}
      {error && <p role="alert" className="mt-5 rounded border border-app-danger bg-app-surface-muted p-3 text-sm">
        {error}{stale && <button type="button" className="ms-2 min-h-11 underline" onClick={() => window.location.reload()}>{t(strings.kitchenPreferences.reload)}</button>}
      </p>}
      <div className="mt-6 flex justify-between">
        <button type="button" className="min-h-11 rounded border border-app-border px-4 hover:bg-app-surface-muted disabled:opacity-60" disabled={step === 0 || status === "saving"} onClick={() => setStep((current) => current - 1)}>{t(copy.back)}</button>
        <button type="button" className="min-h-11 rounded bg-app-primary px-4 font-medium text-app-primary-foreground disabled:opacity-60" disabled={!workspaceId || stale || status === "saving"} onClick={() => void next()}>
          {t(step === steps.length - 1 ? (status === "saving" ? copy.applying : copy.apply) : (status === "saving" ? copy.saving : copy.next))}
        </button>
      </div>
    </div>
  </section>;
}

function enteredAllergies(value: string) {
  return value.split(",").map((item) => item.trim()).filter(Boolean);
}
