/**
 * API-backed skills data layer for the agent-inbox message composer.
 *
 * Skills are knowledge modules that get injected into the agent's context
 * to provide methodology and expertise for specific tasks.
 *
 * This module provides caching and helper functions for skill access.
 */

import {
  fetchSkills,
  createSkill as apiCreateSkill,
  updateSkill as apiUpdateSkill,
  deleteSkill as apiDeleteSkill,
  syncSkills as apiSyncSkills,
  type SkillResponse,
  type CreateSkillInput,
  type UpdateSkillInput,
  type SyncStatus,
} from "@/lib/api";

// Re-export sync helpers for consumers
export {
  getSkillModesAtLevel,
} from "./skillsSync";

/**
 * Read the legacy `category` field from a skill. Isolated so the deprecation
 * warning appears once at this helper and not at every call site during the
 * modes-migration transition window.
 */
function readLegacyCategory(skill: SkillResponse): string | undefined {
  return (skill as { category?: string }).category;
}

// Cache configuration
const CACHE_TTL_MS = 5000; // 5 seconds

interface SkillsCache {
  data: SkillResponse[] | null;
  timestamp: number;
}

let skillsCache: SkillsCache = {
  data: null,
  timestamp: 0,
};

/**
 * Get the raw cache data (used by sync helpers).
 */
export function getSkillsCache(): SkillResponse[] | null {
  return skillsCache.data;
}

/**
 * Check if the cache is still valid.
 */
function isCacheValid(): boolean {
  return (
    skillsCache.data !== null &&
    Date.now() - skillsCache.timestamp < CACHE_TTL_MS
  );
}

/**
 * Invalidate the skills cache to force a refresh on next access.
 */
export function invalidateSkillsCache(): void {
  skillsCache = { data: null, timestamp: 0 };
}

/**
 * Get all skills from the API (with caching).
 */
export async function getAllSkills(): Promise<SkillResponse[]> {
  if (isCacheValid() && skillsCache.data) {
    return skillsCache.data;
  }

  try {
    const response = await fetchSkills();
    skillsCache = {
      data: response.skills,
      timestamp: Date.now(),
    };
    return response.skills;
  } catch (error) {
    console.error("Failed to fetch skills:", error);
    if (skillsCache.data) {
      return skillsCache.data;
    }
    return [];
  }
}

/**
 * Get a skill by ID.
 */
export async function getSkillById(id: string): Promise<SkillResponse | undefined> {
  const skills = await getAllSkills();
  return skills.find((s) => s.id === id);
}

/**
 * Get skills by IDs.
 */
export async function getSkillsByIds(ids: string[]): Promise<SkillResponse[]> {
  const skills = await getAllSkills();
  return skills.filter((s) => ids.includes(s.id));
}

/**
 * Get skills by category (first mode).
 * @deprecated Use getSkillsByMode instead for hierarchical modes.
 */
export async function getSkillsByCategory(category: string): Promise<SkillResponse[]> {
  const skills = await getAllSkills();
  return skills.filter((s) => {
    if (s.modes && s.modes.length > 0) {
      return s.modes[0] === category;
    }
    return readLegacyCategory(s) === category;
  });
}

/**
 * Get skills by mode path.
 * @param modes - Full mode path to match (e.g., ["Architecture", "Audits"])
 */
export async function getSkillsByMode(modes: string[]): Promise<SkillResponse[]> {
  const skills = await getAllSkills();
  return skills.filter((s) => {
    const skillModes = s.modes;
    if (!skillModes || skillModes.length < modes.length) {
      return false;
    }
    return modes.every((mode, i) => skillModes[i] === mode);
  });
}

/**
 * Get all unique categories from skills.
 */
export async function getSkillCategories(): Promise<string[]> {
  const skills = await getAllSkills();
  const categories = new Set<string>();
  for (const skill of skills) {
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
 * Search skills by name, description, or tags.
 */
export async function searchSkills(query: string): Promise<SkillResponse[]> {
  const skills = await getAllSkills();
  const lowerQuery = query.toLowerCase();
  return skills.filter(
    (s) =>
      s.name.toLowerCase().includes(lowerQuery) ||
      s.description.toLowerCase().includes(lowerQuery) ||
      s.tags?.some((t) => t.toLowerCase().includes(lowerQuery))
  );
}

/**
 * Create a new skill.
 */
export async function createSkill(skill: CreateSkillInput): Promise<SkillResponse> {
  const result = await apiCreateSkill(skill);
  invalidateSkillsCache();
  return result;
}

/**
 * Update an existing skill.
 */
export async function updateSkill(id: string, updates: UpdateSkillInput): Promise<SkillResponse> {
  const result = await apiUpdateSkill(id, updates);
  invalidateSkillsCache();
  return result;
}

/**
 * Delete a skill.
 */
export async function deleteSkill(id: string): Promise<void> {
  await apiDeleteSkill(id);
  invalidateSkillsCache();
}

/**
 * Trigger an immediate sync from prompt-manager.
 */
export async function syncSkills(): Promise<SyncStatus> {
  const result = await apiSyncSkills();
  invalidateSkillsCache();
  return result;
}

/**
 * Batch update multiple skills.
 */
export async function updateSkills(
  updates: Array<{ id: string; data: UpdateSkillInput }>
): Promise<SkillResponse[]> {
  const results: SkillResponse[] = [];

  for (const { id, data } of updates) {
    try {
      const result = await apiUpdateSkill(id, data);
      results.push(result);
    } catch (error) {
      console.error(`Failed to update skill ${id}:`, error);
      throw error;
    }
  }

  invalidateSkillsCache();
  return results;
}
