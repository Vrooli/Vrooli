import { useEffect, useRef, useState } from "react";
import { Check, CookingPot, Flame, Heater, Microwave, Plus, Utensils, type LucideIcon } from "lucide-react";
import { Link } from "react-router-dom";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { applyProfile, previewProfile, type ProfileEdit, type SavedPlanAssessment } from "../../api/profile";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { SavedPlanImpact } from "../onboarding/SavedPlanImpact";
import { EquipmentScene } from "./EquipmentScene";
import { KitchenDevices } from "./KitchenDevices";
import { moveTabFocus } from "./moveTabFocus";
import "./kitchen-equipment.css";

const copy = strings.kitchen;

const applianceChoices = [
  { id: "stove", label: strings.kitchen.cooktop },
  { id: "oven", label: strings.kitchen.oven },
  { id: "microwave", label: strings.kitchen.microwave },
  { id: "blender", label: strings.kitchen.blender },
  { id: "air_fryer", label: strings.kitchen.airFryer },
  { id: "rice_cooker", label: strings.kitchen.riceCooker },
  { id: "slow_cooker", label: strings.kitchen.slowCooker },
] as const;
const cookwareChoices = [
  { id: "frying_pan", label: strings.kitchen.fryingPan }, { id: "saucepan", label: strings.kitchen.saucepan },
  { id: "stockpot", label: strings.kitchen.stockpot }, { id: "baking_sheet", label: strings.kitchen.bakingSheet },
] as const;
const toolChoices = [
  { id: "chef_knife", label: strings.kitchen.chefsKnife }, { id: "cutting_board", label: strings.kitchen.cuttingBoard },
  { id: "mixing_bowl", label: strings.kitchen.mixingBowl }, { id: "spatula", label: strings.kitchen.spatula },
] as const;

const equipment = {
  appliances: { label: copy.appliances, choices: applianceChoices, icon: Flame },
  cookware: { label: copy.cookware, choices: cookwareChoices, icon: CookingPot },
  tools: { label: copy.tools, choices: toolChoices, icon: Utensils },
};

type Category = keyof typeof equipment;
type Choice = (typeof equipment)[Category]["choices"][number];
type Removal = {
  choice: Choice;
  edit: ProfileEdit;
  impact?: SavedPlanAssessment;
};
const categories: Category[] = ["appliances", "cookware", "tools"];
const applianceIcons: Partial<Record<Choice["id"], LucideIcon>> = { stove: Flame, oven: Heater, microwave: Microwave, blender: Utensils };
const standardAppliances = applianceChoices.slice(0, 4);
const otherAppliances = applianceChoices.slice(4);

export function EquipmentApplianceSummary({ profile }: { profile?: Profile }) {
  const { t } = useTranslation();
  const labels = (profile?.appliances ?? []).map((id) => {
    const choice = applianceChoices.find((item) => item.id === id);
    return choice ? t(choice.label) : id.replace(/_/g, " ");
  });
  const formatList = new Intl.ListFormat(getCurrentLocale(), { type: "unit" });
  return <span>{labels.length
    ? t(copy.selectedAppliances, { items: formatList.format(labels) })
    : t(copy.noAppliances)}</span>;
}

export function KitchenEquipment({ profile, onSaved }: { profile?: Profile; onSaved: (profile: Profile) => void }) {
  const { t } = useTranslation();
  const [category, setCategory] = useState<Category>("appliances");
  const [pending, setPending] = useState<{ id: string; edit?: ProfileEdit }>();
  const [devicePending, setDevicePending] = useState(false);
  const [removal, setRemoval] = useState<Removal>();
  const [receipt, setReceipt] = useState<Removal>();
  const [error, setError] = useState("");
  const cooktop = useRef<HTMLButtonElement>(null);
  const returnTo = useRef<HTMLButtonElement>();
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  const receiptHeading = useRef<HTMLHeadingElement>(null);
  const focusCooktop = useRef(false);

  const selected = pending?.edit?.[category] ?? profile?.[category] ?? [];
  const busy = Boolean(pending || devicePending);
  const locked = !profile || busy || Boolean(removal);

  useEffect(() => {
    const heading = removal ? reviewHeading.current : receipt ? receiptHeading.current : null;
    if (!heading) return;
    heading.focus({ preventScroll: true });
    heading.scrollIntoView({ block: "start" });
  }, [removal, receipt]);

  useEffect(() => {
    if (category === "appliances" && focusCooktop.current) {
      cooktop.current?.focus();
      focusCooktop.current = false;
    }
  }, [category]);

  function showCooktop() {
    if (category === "appliances") {
      cooktop.current?.focus();
    } else {
      focusCooktop.current = true;
      setCategory("appliances");
    }
  }

  async function save(choice: Choice, edit: ProfileEdit, review?: Removal) {
    setPending({ id: choice.id, edit });
    setError("");
    try {
      const result = await applyProfile(edit);
      onSaved(result.profile);
      setRemoval(undefined);
      setReceipt(review);
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : t(copy.equipmentSaveError));
    } finally {
      setPending(undefined);
    }
  }

  async function toggle(choice: Choice, trigger: HTMLButtonElement) {
    if (!profile || locked) return;
    const removing = selected.includes(choice.id);
    const next = removing ? selected.filter((id) => id !== choice.id) : [...selected, choice.id];
    const edit: ProfileEdit = {
      workspaceId: profile.workspaceId, expectedRevision: profile.revision, preset: profile.preset,
      excludedGroups: profile.excludedGroups, allergies: profile.allergies,
      appliances: profile.appliances, cookware: profile.cookware, tools: profile.tools,
      costWeight: profile.costWeight, effortWeight: profile.effortWeight, varietyWeight: profile.varietyWeight,
      [category]: next,
    };
    setReceipt(undefined);
    if (!removing) {
      await save(choice, edit);
      return;
    }

    returnTo.current = trigger;
    setPending({ id: choice.id });
    setError("");
    try {
      const result = await previewProfile(edit);
      const impact = result.savedPlanEligibility;
      setRemoval({
        choice, edit,
        impact: impact && {
          ...impact,
          findings: impact.findings.filter((finding) => finding.previousStatus !== finding.status),
        },
      });
    } catch {
      setError(t(copy.removalReviewError));
    } finally {
      setPending(undefined);
    }
  }

  function cancelRemoval() {
    setRemoval(undefined);
    setError("");
    const trigger = returnTo.current;
    (trigger?.isConnected ? trigger : document.getElementById(`equipment-tab-${category}`))?.focus();
  }

  function renderTiles(choices: readonly Choice[]) {
    return <div className="kitchen-equipment-tiles">{choices.map((choice) => {
      const picked = selected.includes(choice.id);
      const Icon = applianceIcons[choice.id] ?? equipment[category].icon;
      const Indicator = picked ? Check : Plus;
      return <button key={choice.id} ref={choice.id === "stove" ? cooktop : undefined} type="button"
        aria-pressed={picked} aria-disabled={locked || undefined}
        aria-label={t(picked ? copy.removeEquipment : copy.selectEquipment, { equipment: t(choice.label) })}
        disabled={!profile}
        onClick={(event) => void toggle(choice, event.currentTarget)}>
        <Icon size={20} aria-hidden="true" />
        <span><strong>{t(choice.label)}</strong><small>{t(pending?.id === choice.id ? pending.edit ? copy.saving : copy.reviewingRemoval : picked ? copy.selected : copy.notSelected)}</small></span>
        <Indicator className="kitchen-equipment-indicator" size={16} aria-hidden="true" />
      </button>;
    })}</div>;
  }

  const reviewed = removal ?? receipt;
  const affected = reviewed?.impact?.findings.length;
  const missingEvidence = !reviewed?.impact || reviewed.impact.unavailable;
  return <div className="kitchen-equipment-layout">
    <EquipmentScene selected={(pending?.edit?.appliances ?? profile?.appliances)?.includes("stove") ?? false}
      disabled={locked} showCooktop={showCooktop} />
    <div className="kitchen-equipment-panel">
      <div className="kitchen-category-tabs" aria-label={t(copy.equipmentCategories)} role="tablist">
        {categories.map((item) => <button key={item} id={`equipment-tab-${item}`} type="button" role="tab"
          tabIndex={category === item ? 0 : -1} aria-selected={category === item} aria-controls="equipment-category-panel"
          onKeyDown={(event) => moveTabFocus(event, categories, category, setCategory, "equipment-tab-")}
          onClick={() => setCategory(item)}>{t(equipment[item].label)}</button>)}
      </div>
      {pending && <p className="sr-only" role="status">{t(pending.edit ? copy.saving : copy.reviewingRemoval)}</p>}
      {error && <p role="alert" className="kitchen-inline-error">{error}</p>}
      <div id="equipment-category-panel" role="tabpanel" aria-labelledby={`equipment-tab-${category}`}>
        {renderTiles(category === "appliances" ? standardAppliances : equipment[category].choices)}
        {category === "appliances" && <details className="kitchen-equipment-more">
          <summary>{t(copy.moreEquipment)}</summary>
          {renderTiles(otherAppliances)}
        </details>}
      </div>
      {reviewed && <section className="kitchen-equipment-review" aria-labelledby="equipment-removal-heading">
        <h2 id="equipment-removal-heading" tabIndex={-1} ref={removal ? reviewHeading : receiptHeading}>
          {t(removal ? copy.reviewRemoval : copy.equipmentRemoved, { equipment: t(reviewed.choice.label) })}
        </h2>
        {affected && reviewed.impact && !missingEvidence
          ? <SavedPlanImpact impact={reviewed.impact} workspaceId={profile?.workspaceId} />
          : <p>{t(missingEvidence ? copy.removalEvidenceUnavailable : copy.noAffectedMeals)}</p>}
        {removal && <div className="kitchen-equipment-actions">
          <Button type="button" disabled={busy} onClick={() => void save(removal.choice, removal.edit, removal)}>{t(copy.confirmRemoval)}</Button>
          <Button type="button" variant="outline" disabled={busy} onClick={cancelRemoval}>{t(strings.actions.cancel)}</Button>
        </div>}
      </section>}
      {profile ? <div className="kitchen-equipment-next">
        <Link to="/meals/explore">{t(copy.exploreMealFit)}</Link>
        <Link to="/setup">{t(copy.setup)}</Link>
      </div> : <p className="kitchen-section-note">{t(copy.needProfile)} <Link to="/setup">{t(copy.setup)}</Link></p>}
      <KitchenDevices profile={profile} disabled={Boolean(pending || removal)} pending={devicePending}
        setPending={setDevicePending} onSaved={onSaved} setError={setError} />
    </div>
  </div>;
}
