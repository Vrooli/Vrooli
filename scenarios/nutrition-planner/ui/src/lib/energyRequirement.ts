export type PersonalNutritionProfile = {
  ageYears: number;
  sex: "male" | "female";
  weightKg: number;
  activityLevel: "inactive" | "low_active" | "active" | "very_active";
  heightCm?: number;
};
export type EnergyProfile = PersonalNutritionProfile & { heightCm: number };

/** 2023 National Academies adult Estimated Energy Requirement equations (Table 5-16). */
export function estimateEnergyRequirement(profile: EnergyProfile) {
  const { ageYears: age, sex, heightCm: height, weightKg: weight, activityLevel } = profile;
  const equations = sex === "male"
    ? {
      inactive: 753.07 - 10.83 * age + 6.5 * height + 14.1 * weight,
      low_active: 581.47 - 10.83 * age + 8.3 * height + 14.94 * weight,
      active: 1004.82 - 10.83 * age + 6.52 * height + 15.91 * weight,
      very_active: -517.88 - 10.83 * age + 15.61 * height + 19.11 * weight,
    }
    : {
      inactive: 584.9 - 7.01 * age + 5.72 * height + 11.71 * weight,
      low_active: 575.77 - 7.01 * age + 6.6 * height + 12.14 * weight,
      active: 710.25 - 7.01 * age + 6.54 * height + 12.34 * weight,
      very_active: 511.83 - 7.01 * age + 9.07 * height + 12.56 * weight,
    };
  return Math.round(equations[activityLevel]);
}

export function parseEnergyProfile(value: {
  ageYears: string; energySex: string; heightCm: string; weightKg: string; activityLevel: string;
}): EnergyProfile | undefined {
  const profile = parsePersonalNutritionProfile(value);
  if (!profile || profile.heightCm === undefined) return undefined;
  return { ...profile, heightCm: profile.heightCm };
}

export function parsePersonalNutritionProfile(value: {
  ageYears: string; energySex: string; heightCm: string; weightKg: string; activityLevel: string;
}): PersonalNutritionProfile | undefined {
  const ageYears = Number(value.ageYears);
  const heightCm = value.heightCm.trim() === "" ? undefined : Number(value.heightCm);
  const weightKg = Number(value.weightKg);
  const sex = value.energySex;
  const activityLevel = value.activityLevel;
  if (!Number.isFinite(ageYears) || ageYears < 19 || ageYears > 100 ||
    (heightCm !== undefined && (!Number.isFinite(heightCm) || heightCm < 120 || heightCm > 240)) ||
    !Number.isFinite(weightKg) || weightKg < 35 || weightKg > 300 ||
    (sex !== "male" && sex !== "female") ||
    !["inactive", "low_active", "active", "very_active"].includes(activityLevel)) return undefined;
  return { ageYears, sex, ...(heightCm !== undefined && { heightCm }), weightKg, activityLevel: activityLevel as PersonalNutritionProfile["activityLevel"] };
}
