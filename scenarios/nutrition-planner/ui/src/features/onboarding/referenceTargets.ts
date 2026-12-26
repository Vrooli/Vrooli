import { createTarget, listTargets } from "../../api/nutrition";
import type { PersonalNutritionProfile } from "../../lib/energyRequirement";
import { estimateEnergyRequirement } from "../../lib/energyRequirement";
import { localDateString } from "../../lib/dates";

type ReferenceTarget = { nutrientId: string; lower: string; upper: string; enforcement: "preferred" | "informational"; provenance: string };

/** Adult DRI reference values for the currently tracked daily nutrients. */
export function referenceTargets(profile: PersonalNutritionProfile): ReferenceTarget[] {
  const { sex, ageYears, weightKg } = profile;
  const energy = profile.heightCm === undefined ? undefined : estimateEnergyRequirement({ ...profile, heightCm: profile.heightCm });
  const male = sex === "male";
  const fatLow = energy === undefined ? 0 : Math.round(energy * 0.2 / 9);
  const fatHigh = energy === undefined ? 0 : Math.round(energy * 0.35 / 9);
  const magnesium = male ? (ageYears <= 30 ? 400 : 420) : (ageYears <= 30 ? 310 : 320);
  const fiber = male ? (ageYears < 51 ? 38 : 30) : (ageYears < 51 ? 25 : 21);
  const calcium = (male ? ageYears > 70 : ageYears > 50) ? 1200 : 1000;
  return [
    ...(energy === undefined ? [] : [
      { nutrientId: "energy_kcal", lower: String(energy), upper: String(energy), enforcement: "preferred" as const, provenance: "NASEM Dietary Reference Intakes for Energy (2023), Table 5-16" },
    ]),
    { nutrientId: "protein", lower: (weightKg * 1.2).toFixed(1), upper: (weightKg * 1.6).toFixed(1), enforcement: "preferred", provenance: "Dietary Guidelines for Americans 2025–2030, 1.2–1.6 g/kg/day" },
    { nutrientId: "carbohydrate", lower: "130", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; 19+ years" },
    ...(energy === undefined ? [] : [
      { nutrientId: "fat", lower: String(fatLow), upper: String(fatHigh), enforcement: "preferred" as const, provenance: "NASEM adult AMDR; 20–35% of estimated energy" },
    ]),
    { nutrientId: "fiber", lower: String(fiber), upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "calcium", lower: String(calcium), upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "iron", lower: male || ageYears >= 51 ? "8" : "18", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "magnesium", lower: String(magnesium), upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "potassium", lower: male ? "3400" : "2600", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake; age and sex specific" },
    { nutrientId: "sodium", lower: "unknown", upper: "2300", enforcement: "informational", provenance: "NASEM chronic disease risk reduction level for adults" },
    { nutrientId: "vitamin_a", lower: male ? "900" : "700", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "vitamin_c", lower: male ? "90" : "75", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific" },
    { nutrientId: "vitamin_d", lower: ageYears >= 71 ? "20" : "15", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age specific" },
    { nutrientId: "vitamin_b12", lower: "2.4", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI" },
    { nutrientId: "folate_equivalents", lower: "400", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI as dietary folate equivalents" },
    { nutrientId: "vitamin_e", lower: "15", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; alpha-tocopherol; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "vitamin_k", lower: male ? "120" : "90", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake; sex specific; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "thiamin", lower: male ? "1.2" : "1.1", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; sex specific; https://ods.od.nih.gov/factsheets/thiamin-HealthProfessional/" },
    { nutrientId: "riboflavin", lower: male ? "1.3" : "1.1", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; sex specific; https://ods.od.nih.gov/factsheets/Riboflavin-HealthProfessional/" },
    { nutrientId: "niacin_equivalents", lower: male ? "16" : "14", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult RDA as niacin equivalents; USDA food values combine reported niacin and tryptophan only when both are available (1 mg NE = 1 mg niacin or 60 mg tryptophan); https://ods.od.nih.gov/factsheets/Niacin-HealthProfessional/" },
    { nutrientId: "vitamin_b6", lower: ageYears >= 51 ? (male ? "1.7" : "1.5") : "1.3", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; age and sex specific; https://ods.od.nih.gov/factsheets/VitaminB6-HealthProfessional/" },
    { nutrientId: "choline", lower: male ? "550" : "425", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake; sex specific; https://ods.od.nih.gov/factsheets/Choline-HealthProfessional/" },
    { nutrientId: "iodine", lower: "150", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; https://ods.od.nih.gov/factsheets/Iodine-HealthProfessional/" },
    { nutrientId: "phosphorus", lower: "700", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "zinc", lower: male ? "11" : "8", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; vegan high-phytate bioavailability may differ; https://ods.od.nih.gov/factsheets/Zinc-HealthProfessional/" },
    { nutrientId: "selenium", lower: "55", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; https://ods.od.nih.gov/factsheets/Selenium-HealthProfessional/" },
    { nutrientId: "copper", lower: "0.9", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult DRI; 900 µg converted to mg; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "manganese", lower: male ? "2.3" : "1.8", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake; sex specific; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "omega3_ala", lower: male ? "1.6" : "1.1", upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake for alpha-linolenic acid; sex specific; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
    { nutrientId: "omega6_la", lower: male ? (ageYears < 51 ? "17" : "14") : (ageYears < 51 ? "12" : "11"), upper: "unknown", enforcement: "preferred", provenance: "NASEM adult Adequate Intake for linoleic acid; age and sex specific; https://www.ncbi.nlm.nih.gov/books/NBK222881/" },
  ];
}

export async function ensureReferenceTargets(workspaceId: string, profile: PersonalNutritionProfile) {
  const existing = await listTargets(workspaceId);
  const current = new Set(existing.filter((target) => target.active && target.scope === "planned_day").map((target) => target.nutrientId));
  const effectiveFrom = `${localDateString()}T00:00:00Z`;
  const additions = referenceTargets(profile).filter((target) => !current.has(target.nutrientId));
  const results = await Promise.allSettled(additions.map((target) => createTarget({
    workspaceId, ...target, period: "local_day", scope: "planned_day",
    provenance: target.provenance,
    effectiveFrom,
  })));
  const failures = results.filter((result) => result.status === "rejected");
  if (failures.length) throw new Error(`${failures.length} nutrition reference targets could not be saved.`);
}
