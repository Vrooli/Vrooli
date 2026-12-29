import { beforeEach, describe, expect, it, vi } from "vitest";
import type { NutritionTarget } from "../../api/nutrition";
import { ensureReferenceTargets, referenceTargets } from "./referenceTargets";

const ensurePlannedTargets = vi.hoisted(() => vi.fn());
vi.mock("../../api/nutrition", () => ({ ensurePlannedTargets }));

const profile = { ageYears: 46, sex: "female", heightCm: 163, weightKg: 64, activityLevel: "low_active" } as const;

describe("daily reference initialization", () => {
  beforeEach(() => vi.clearAllMocks());

  it("submits one complete set including provenance, with no list or individual creates", async () => {
    const defaults = referenceTargets(profile);
    expect(defaults).toHaveLength(30);
    expect(defaults.every((t) => t.provenance.length > 0)).toBe(true);
    await expect(ensureReferenceTargets("home", profile)).resolves.toBe(true);
    expect(ensurePlannedTargets).toHaveBeenCalledTimes(1);
    expect(ensurePlannedTargets).toHaveBeenCalledWith("home", defaults);
  });

  it("keeps energy and fat unset without height and surfaces a rejected write", async () => {
    const withoutHeight = { ageYears: 46, sex: "female", weightKg: 64, activityLevel: "low_active" } as const;
    const defaults = referenceTargets(withoutHeight);
    expect(defaults.some((t) => t.nutrientId === "energy_kcal" || t.nutrientId === "fat")).toBe(false);
    ensurePlannedTargets.mockRejectedValueOnce(new Error("storage error"));
    await expect(ensureReferenceTargets("home", withoutHeight)).rejects.toThrow("storage error");
    expect(ensurePlannedTargets).toHaveBeenCalledTimes(1);
  });

  it("uses an existing complete display snapshot but defers missing rows to the owner", async () => {
    const saved: NutritionTarget[] = referenceTargets(profile).map((t) => ({
      ...t, id: t.nutrientId, revision: 1n, active: true, scope: "planned_day",
      period: "local_day", effectiveFrom: "", effectiveTo: "", provenance: "My edited target",
    }));
    await expect(ensureReferenceTargets("home", profile, saved)).resolves.toBe(false);
    expect(ensurePlannedTargets).not.toHaveBeenCalled();
    const partial = saved.map((t) => t.nutrientId === "protein" ? { ...t, active: false } : t);
    await expect(ensureReferenceTargets("home", profile, partial)).resolves.toBe(true);
    expect(ensurePlannedTargets).toHaveBeenCalledWith("home", referenceTargets(profile));
  });
});
