import { useEffect, useRef, useState } from "react";
import { AirVent, Blend, Check, Coffee, Container, CookingPot, Flame, Gauge, Grid2X2, Heater, Microwave, Plus, Refrigerator, Scale, SlidersHorizontal, Snowflake, Soup, Utensils, Waves, type LucideIcon } from "lucide-react";
import { Link } from "react-router-dom";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { applyProfile, previewProfile, type ProfileEdit, type SavedPlanAssessment } from "../../api/profile";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { SavedPlanImpact } from "../onboarding/SavedPlanImpact";
import { EquipmentScene } from "./EquipmentScene";
import { KitchenDevices } from "./KitchenDevices";
import { canonicalEquipmentIds, equipmentCatalog, type EquipmentCategory, type EquipmentChoice } from "./equipmentCatalog";
import { moveTabFocus } from "./moveTabFocus";
import "./kitchen-equipment.css";

const copy = strings.kitchen;

const categoryLabels = {
  appliances: copy.appliances,
  cookware: copy.cookware,
  tools: copy.tools,
} as const satisfies Record<EquipmentCategory, string>;
const categoryFallbackIcons: Record<EquipmentCategory, LucideIcon> = {
  appliances: Flame,
  cookware: CookingPot,
  tools: Utensils,
};

type Category = EquipmentCategory;
type Choice = EquipmentChoice;
type Removal = {
  choice: Choice;
  edit: ProfileEdit;
  impact?: SavedPlanAssessment;
};
const categories: Category[] = ["appliances", "cookware", "tools"];
const equipmentIcons: Partial<Record<Choice["id"], LucideIcon>> = {
  stove: Flame, oven: Heater, microwave: Microwave, air_fryer: AirVent, rice_cooker: Container,
  pressure_cooker: Gauge, slow_cooker: CookingPot, blender: Blend, kettle: Coffee,
  food_processor: SlidersHorizontal, immersion_blender: Blend, refrigerator: Refrigerator, freezer: Snowflake,
  frying_pan: CookingPot,
  saucepan: CookingPot, stockpot: Container, baking_sheet: Grid2X2, casserole_dish: Soup,
  steamer_basket: Waves, chef_knife: Utensils, cutting_board: Grid2X2, mixing_bowl: Soup,
  spatula: CookingPot, kitchen_scale: Scale, basic_utensils: Utensils,
};
const standardAppliances = equipmentCatalog.appliances.slice(0, 4);
const otherAppliances = equipmentCatalog.appliances.slice(4);

export function EquipmentApplianceSummary({ profile }: { profile?: Profile }) {
  const { t } = useTranslation();
  const labels = canonicalEquipmentIds(profile?.appliances ?? []).map((id) => {
    const choice = equipmentCatalog.appliances.find((item) => item.id === id);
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
  const [failedEdit, setFailedEdit] = useState<{ choice: Choice; edit: ProfileEdit }>();
  const [devicePending, setDevicePending] = useState(false);
  const [removal, setRemoval] = useState<Removal>();
  const [receipt, setReceipt] = useState<Removal>();
  const [error, setError] = useState("");
  const cooktop = useRef<HTMLButtonElement>(null);
  const returnTo = useRef<HTMLButtonElement>();
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  const receiptHeading = useRef<HTMLHeadingElement>(null);
  const focusCooktop = useRef(false);

  const selected = canonicalEquipmentIds(pending?.edit?.[category] ?? failedEdit?.edit[category] ?? profile?.[category] ?? []);
  const selectedCount = categories.reduce((count, group) => count + canonicalEquipmentIds(
    pending?.edit?.[group] ?? failedEdit?.edit[group] ?? profile?.[group] ?? [],
  ).length, 0);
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
      setFailedEdit(undefined);
      setRemoval(undefined);
      setReceipt(review);
    } catch (reason: unknown) {
      if (!review) setFailedEdit({ choice, edit });
      setError(reason instanceof Error ? reason.message : t(copy.equipmentSaveError));
    } finally {
      setPending(undefined);
    }
  }

  async function toggle(choice: Choice, trigger: HTMLButtonElement) {
    if (!profile || locked) return;
    const removing = selected.includes(choice.id);
    const next = removing ? selected.filter((id) => id !== choice.id) : [...selected, choice.id];
    const source = failedEdit?.edit;
    const edit: ProfileEdit = {
      workspaceId: profile.workspaceId, expectedRevision: profile.revision, preset: source?.preset ?? profile.preset,
      excludedGroups: source?.excludedGroups ?? profile.excludedGroups, allergies: source?.allergies ?? profile.allergies,
      appliances: source?.appliances ?? profile.appliances, cookware: source?.cookware ?? profile.cookware, tools: source?.tools ?? profile.tools,
      costWeight: source?.costWeight ?? profile.costWeight, effortWeight: source?.effortWeight ?? profile.effortWeight, varietyWeight: source?.varietyWeight ?? profile.varietyWeight,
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
      const Icon = equipmentIcons[choice.id] ?? categoryFallbackIcons[category];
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
  return <>
    <section className="kitchen-equipment-intro" aria-labelledby="kitchen-equipment-question">
      <h2 id="kitchen-equipment-question">{t(copy.equipmentQuestion)}</h2>
      <p>{t(copy.equipmentHelp)}</p>
    </section>
    <div className="kitchen-equipment-layout">
    <div className="kitchen-equipment-context">
      <EquipmentScene selected={(pending?.edit?.appliances ?? failedEdit?.edit.appliances ?? profile?.appliances)?.includes("stove") ?? false}
        disabled={locked} showCooktop={showCooktop} />
      <p className="kitchen-equipment-selected-count" data-testid="kitchen-selected-count" role="status">
        {t(copy.selectedEquipmentCount, { count: selectedCount })}
      </p>
    </div>
    <div className="kitchen-equipment-panel">
      <div className="kitchen-category-tabs" aria-label={t(copy.equipmentCategories)} role="tablist">
        {categories.map((item) => <button key={item} id={`equipment-tab-${item}`} type="button" role="tab"
          tabIndex={category === item ? 0 : -1} aria-selected={category === item} aria-controls="equipment-category-panel"
          onKeyDown={(event) => moveTabFocus(event, categories, category, setCategory, "equipment-tab-")}
          onClick={() => setCategory(item)}>{t(categoryLabels[item])}</button>)}
      </div>
      {pending && <p className="sr-only" role="status">{t(pending.edit ? copy.saving : copy.reviewingRemoval)}</p>}
      {error && <p role="alert" className="kitchen-inline-error">{error}</p>}
      {failedEdit && <section className="kitchen-equipment-recovery" aria-label={t(copy.unsavedEquipmentChoice)}>
        <p role="status">{t(copy.unsavedEquipmentChoice, { equipment: t(failedEdit.choice.label) })}</p>
        <div>
          <button type="button" className="kitchen-stock-secondary" disabled={busy} onClick={() => void save(failedEdit.choice, { ...failedEdit.edit, expectedRevision: profile?.revision ?? failedEdit.edit.expectedRevision })}>{t(copy.retryEquipmentSave)}</button>
          <button type="button" className="kitchen-stock-secondary" disabled={busy} onClick={() => { setFailedEdit(undefined); setError(""); }}>{t(copy.discardEquipmentChoice)}</button>
        </div>
      </section>}
      <div id="equipment-category-panel" role="tabpanel" aria-labelledby={`equipment-tab-${category}`}>
        {renderTiles(category === "appliances" ? standardAppliances : equipmentCatalog[category])}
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
    </div>
  </>;
}
