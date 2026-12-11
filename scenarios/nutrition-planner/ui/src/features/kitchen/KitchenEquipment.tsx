import { useEffect, useRef, useState } from "react";
import { AirVent, Blend, Check, Coffee, Container, CookingPot, Flame, Gauge, Grid2X2, Heater, Microwave, Plus, Refrigerator, Scale, SlidersHorizontal, Snowflake, Soup, Utensils, Waves, type LucideIcon } from "lucide-react";
import { Link } from "react-router-dom";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import { applyProfile, previewProfile, type ProfileEdit } from "../../api/profile";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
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
type MealCounts = Pick<Awaited<ReturnType<typeof previewProfile>>, "matchingMeals" | "needsReviewMeals" | "excludedMeals">;
type MealCountState = "loading" | "ready" | "unavailable";
function equipmentSelection(profile: Profile | undefined, edit: ProfileEdit | undefined, category: Category) {
  return canonicalEquipmentIds(edit?.[category] ?? profile?.[category] ?? []);
}

function profileEdit(profile: Profile): ProfileEdit {
  return {
    workspaceId: profile.workspaceId, expectedRevision: profile.revision, preset: profile.preset,
    excludedGroups: profile.excludedGroups, allergies: profile.allergies,
    appliances: profile.appliances, cookware: profile.cookware, tools: profile.tools,
    costWeight: profile.costWeight, effortWeight: profile.effortWeight, varietyWeight: profile.varietyWeight,
  };
}

export function KitchenEquipment({ profile, onSaved }: { profile?: Profile; onSaved: (profile: Profile) => void }) {
  const { t } = useTranslation();
  const [category, setCategory] = useState<Category>("appliances");
  const [pendingEdit, setPendingEdit] = useState<ProfileEdit>();
  const [failedEdit, setFailedEdit] = useState<{ choice: Choice; edit: ProfileEdit }>();
  const [devicePending, setDevicePending] = useState(false);
  const [mealCounts, setMealCounts] = useState<MealCounts>();
  const [mealCountState, setMealCountState] = useState<MealCountState>("loading");
  const [error, setError] = useState("");
  const countedRevision = useRef<bigint>();
  const previewRequest = useRef(0);

  const activeEdit = pendingEdit ?? failedEdit?.edit;
  const applianceSelection = equipmentSelection(profile, activeEdit, "appliances");
  const applianceConfig = canonicalEquipmentIds(activeEdit?.appliances ?? profile?.appliances ?? []);
  const fullKitchenAssumed = applianceConfig.length === 0;
  const busy = Boolean(pendingEdit || devicePending);
  const locked = !profile || busy;

  useEffect(() => {
    const request = ++previewRequest.current;
    if (!profile) {
      setMealCounts(undefined);
      setMealCountState("unavailable");
      return;
    }
    if (countedRevision.current === profile.revision) return;
    let active = true;
    setMealCountState("loading");
    void previewProfile(profileEdit(profile)).then((counts) => {
      if (active && request === previewRequest.current) {
        setMealCounts(counts);
        setMealCountState("ready");
        countedRevision.current = profile.revision;
      }
    }).catch(() => {
      if (active && request === previewRequest.current) {
        setMealCounts(undefined);
        setMealCountState("unavailable");
      }
    });
    return () => {
      active = false;
      if (request === previewRequest.current) previewRequest.current += 1;
    };
  }, [profile]);

  async function save(choice: Choice, edit: ProfileEdit) {
    setPendingEdit(edit);
    setMealCountState("loading");
    setError("");
    const request = ++previewRequest.current;
    void previewProfile(edit).then((counts) => {
      if (request === previewRequest.current) {
        setMealCounts(counts);
        setMealCountState("ready");
      }
    }).catch(() => {
      if (request === previewRequest.current) setMealCountState("unavailable");
    });
    try {
      const result = await applyProfile(edit);
      previewRequest.current += 1;
      countedRevision.current = result.profile.revision;
      onSaved(result.profile);
      setMealCounts({ matchingMeals: result.matchingMeals, needsReviewMeals: result.needsReviewMeals, excludedMeals: result.excludedMeals });
      setMealCountState("ready");
      setFailedEdit(undefined);
    } catch (reason: unknown) {
      setFailedEdit({ choice, edit });
      setMealCountState(mealCounts ? "ready" : "unavailable");
      setError(reason instanceof Error ? reason.message : t(copy.equipmentSaveError));
    } finally {
      setPendingEdit(undefined);
    }
  }

  async function toggle(group: Category, choice: Choice) {
    if (!profile || locked) return;
    const source = failedEdit?.edit;
    const current = equipmentSelection(profile, source, group);
    const removing = current.includes(choice.id);
    const next = removing ? current.filter((id) => id !== choice.id) : [...current, choice.id];
    const edit: ProfileEdit = {
      workspaceId: profile.workspaceId, expectedRevision: profile.revision, preset: source?.preset ?? profile.preset,
      excludedGroups: source?.excludedGroups ?? profile.excludedGroups, allergies: source?.allergies ?? profile.allergies,
      appliances: source?.appliances ?? profile.appliances, cookware: source?.cookware ?? profile.cookware, tools: source?.tools ?? profile.tools,
      costWeight: source?.costWeight ?? profile.costWeight, effortWeight: source?.effortWeight ?? profile.effortWeight, varietyWeight: source?.varietyWeight ?? profile.varietyWeight,
      [group]: next,
    };
    await save(choice, edit);
  }

  function renderTiles(group: Category, choices: readonly Choice[]) {
    const groupSelected = equipmentSelection(profile, activeEdit, group);
    return <div className="kitchen-equipment-tiles" data-testid="kitchen-equipment-tiles">{choices.map((choice) => {
      const picked = groupSelected.includes(choice.id);
      const Icon = equipmentIcons[choice.id] ?? categoryFallbackIcons[category];
      const Indicator = picked ? Check : Plus;
      return <button key={choice.id} data-testid="kitchen-equipment-tile" type="button"
        aria-pressed={picked}
        aria-label={t(picked ? copy.removeEquipment : copy.selectEquipment, { equipment: t(choice.label) })}
        disabled={locked}
        onClick={() => void toggle(group, choice)}>
        <Icon size={20} aria-hidden="true" />
        <span><strong>{t(choice.label)}</strong></span>
        <Indicator className="kitchen-equipment-indicator" size={16} aria-hidden="true" />
      </button>;
    })}</div>;
  }

  return <>
    <section className="kitchen-equipment-intro" aria-labelledby="kitchen-equipment-question">
      <h2 id="kitchen-equipment-question">{t(copy.equipmentQuestion)}</h2>
      <p>{t(copy.equipmentHelp)}</p>
    </section>
    <div className="kitchen-equipment-layout">
    <div className="kitchen-equipment-context" aria-label={t(copy.appliances)}>
      <div className="kitchen-equipment-summary" aria-label={t(copy.appliances)}>
        <div><strong>{t(copy.appliances)}</strong><p data-testid="kitchen-appliance-count">{fullKitchenAssumed
          ? t(copy.fullKitchenShort)
          : t(copy.selectedEquipmentCount, { displayCount: formatNumber(applianceSelection.length) })}</p></div>
      </div>
      <p className="kitchen-equipment-meal-fit" data-testid="kitchen-equipment-meal-fit-count" role="status" aria-live="polite">
        {mealCounts && mealCountState === "ready" ? t(copy.mealFitCounts, {
          matching: formatNumber(mealCounts.matchingMeals),
          review: formatNumber(mealCounts.needsReviewMeals),
          excluded: formatNumber(mealCounts.excludedMeals),
        }) : t(mealCountState === "loading" ? copy.mealFitLoading : copy.mealFitUnavailable)}
      </p>
      {mealCounts && mealCountState === "ready" && <Link className="kitchen-equipment-fit-link" data-testid="kitchen-equipment-fit-link" to="/meals/explore">{t(copy.exploreMealFit)}</Link>}
    </div>
    <div className="kitchen-equipment-panel">
      <div className="kitchen-category-tabs" data-testid="kitchen-equipment-categories" aria-label={t(copy.equipmentCategories)} role="tablist">
        {categories.map((item) => <button key={item} id={`equipment-tab-${item}`} type="button" role="tab"
          tabIndex={category === item ? 0 : -1} aria-selected={category === item} aria-controls="equipment-category-panel"
          onKeyDown={(event) => moveTabFocus(event, categories, category, setCategory, "equipment-tab-")}
          onClick={() => setCategory(item)}>{t(categoryLabels[item])}</button>)}
      </div>
      {pendingEdit && <p className="sr-only" role="status">{t(copy.saving)}</p>}
      {error && <p role="alert" className="kitchen-inline-error">{error}</p>}
      {failedEdit && <section className="kitchen-equipment-recovery" aria-label={t(copy.unsavedEquipmentChoice)}>
        <p role="status">{t(copy.unsavedEquipmentChoice, { equipment: t(failedEdit.choice.label) })}</p>
        <div>
          <button type="button" className="kitchen-stock-secondary" disabled={busy} onClick={() => void save(failedEdit.choice, { ...failedEdit.edit, expectedRevision: profile?.revision ?? failedEdit.edit.expectedRevision })}>{t(copy.retryEquipmentSave)}</button>
          <button type="button" className="kitchen-stock-secondary" disabled={busy} onClick={() => { setFailedEdit(undefined); setError(""); }}>{t(copy.discardEquipmentChoice)}</button>
        </div>
      </section>}
      <div id="equipment-category-panel" role="tabpanel" aria-labelledby={`equipment-tab-${category}`}>
        {renderTiles(category, equipmentCatalog[category])}
      </div>
      {profile ? <div className="kitchen-equipment-next">
        <Link to="/setup">{t(copy.setup)}</Link>
      </div> : <p className="kitchen-section-note">{t(copy.needProfile)} <Link to="/setup">{t(copy.setup)}</Link></p>}
      <KitchenDevices profile={profile} disabled={Boolean(pendingEdit)} pending={devicePending}
        setPending={setDevicePending} onSaved={onSaved} setError={setError} />
    </div>
    </div>
  </>;
}
