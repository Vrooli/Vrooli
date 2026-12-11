/**
 * Synchronous skill helpers for backwards compatibility.
 *
 * These use cached data and should only be called after initial fetch.
 * Prefer the async versions in skills.ts for reliable results.
 */

import type { SkillResponse } from "@/lib/api";
import { getSkillsCache } from "./skills";

/**
 * Read the legacy `category` field from a skill. Isolated so the deprecation
 * warning appears once at this helper and not at every call site during the
 * modes-migration transition window.
 */
function readLegacyCategory(skill: SkillResponse): string | undefined {
  return (skill as { category?: string }).category;
}

/**
 * Get a skill by ID synchronously from cache.
 * Returns undefined if cache is empty or skill not found.
 * @deprecated Use async getSkillById instead for reliable results.
 */
export function getSkillByIdSync(id: string): SkillResponse | undefined {
  const cache = getSkillsCache();
  if (!cache) {
    return undefined;
  }
  return cache.find((s) => s.id === id);
}

/**
 * Get skills by IDs synchronously from cache.
 * Returns empty array if cache is empty.
 * @deprecated Use async getSkillsByIds instead for reliable results.
 */
export function getSkillsByIdsSync(ids: string[]): SkillResponse[] {
  const cache = getSkillsCache();
  if (!cache) {
    return [];
  }
  return cache.filter((s) => ids.includes(s.id));
}

/**
 * Search skills synchronously from cache.
 * Returns empty array if cache is empty.
 * @deprecated Use async searchSkills instead for reliable results.
 */
export function searchSkillsSync(query: string): SkillResponse[] {
  const cache = getSkillsCache();
  if (!cache) {
    return [];
  }
  const lowerQuery = query.toLowerCase();
  return cache.filter(
    (s) =>
      s.name.toLowerCase().includes(lowerQuery) ||
      s.description.toLowerCase().includes(lowerQuery) ||
      s.tags?.some((t) => t.toLowerCase().includes(lowerQuery))
  );
}

/**
 * Get all skill categories synchronously from cache.
 * @deprecated Use async getSkillCategories instead for reliable results.
 */
export function getSkillCategoriesSync(): string[] {
  const cache = getSkillsCache();
  if (!cache) {
    return [];
  }
  const categories = new Set<string>();
  for (const skill of cache) {
    const firstMode = skill.modes?.[0];
    if (firstMode) {
      categories.add(firstMode);
    } else {
      const legacyCategory = readLegacyCategory(skill);
      if (legacyCategory) {
        categories.add(legacyCategory);
      }
    }
  }
  return Array.from(categories).sort();
}

/**
 * Get unique mode values at a specific level from cached skills.
 * Used for building dynamic suggestions in the CategoryPathEditor.
 *
 * @param level - The depth level (0-indexed)
 * @param parentPath - The path of parent modes that must match (e.g., ["Architecture"] for level 1)
 * @returns Sorted array of unique mode values at that level
 *
 * Example:
 * - getSkillModesAtLevel(0, []) returns all unique modes[0] values
 * - getSkillModesAtLevel(1, ["Architecture"]) returns all modes[1] values where modes[0] === "Architecture"
 */
export function getSkillModesAtLevel(level: number, parentPath: string[]): string[] {
  const cache = getSkillsCache();
  if (!cache) {
    return [];
  }

  const modesAtLevel = new Set<string>();

  for (const skill of cache) {
    if (!skill.modes || skill.modes.length <= level) {
      continue;
    }

    // Check that all parent levels match
    let matches = true;
    for (let i = 0; i < parentPath.length; i++) {
      if (skill.modes[i] !== parentPath[i]) {
        matches = false;
        break;
      }
    }

    if (matches && skill.modes[level]) {
      modesAtLevel.add(skill.modes[level]);
    }
  }

  return Array.from(modesAtLevel).sort();
}
