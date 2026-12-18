/**
 * Template management for the agent-inbox message composer.
 *
 * Templates help construct the "what to do" instruction with variable placeholders.
 * Templates are stored as JSON files on the backend and managed via API.
 *
 * Migration Note: This file was rewritten to use the backend API instead of localStorage.
 * The localStorage-based storage has been migrated to file-based storage on the backend.
 */

import type { Template, TemplateWithSource } from "@/lib/types/templates";
import {
  fetchTemplates as apiFetchTemplates,
  createTemplate as apiCreateTemplate,
  updateTemplate as apiUpdateTemplate,
  updateDefaultTemplate as apiUpdateDefaultTemplate,
  deleteTemplate as apiDeleteTemplate,
  resetTemplate as apiResetTemplate,
  type TemplateListResponse,
  type CreateTemplateInput,
  type UpdateTemplateInput,
} from "@/lib/api";
import { getTemplateModesAtLevel as getModesAtLevelImpl } from "./templatesLegacy";

// Re-export legacy/utility functions for consumers
export {
  hasLegacyData,
  getLegacyUserTemplates,
  clearLegacyData,
  migrateLegacyTemplates,
  fillTemplateContent,
  validateTemplateVariables,
} from "./templatesLegacy";

// Cache for templates to avoid repeated API calls
let templatesCache: TemplateListResponse | null = null;
let cacheTime = 0;
const CACHE_TTL = 5000; // 5 seconds

/**
 * Invalidate the templates cache.
 */
export function invalidateTemplatesCache(): void {
  templatesCache = null;
  cacheTime = 0;
}

/**
 * Fetch all templates from the API (with caching).
 */
export async function getAllTemplates(): Promise<TemplateWithSource[]> {
  const now = Date.now();
  if (templatesCache && now - cacheTime < CACHE_TTL) {
    return templatesCache.templates;
  }

  try {
    const response = await apiFetchTemplates();
    templatesCache = response;
    cacheTime = now;
    return response.templates;
  } catch (error) {
    console.error("Failed to fetch templates:", error);
    return [];
  }
}

/**
 * Get a template by ID.
 */
export async function getTemplateById(id: string): Promise<TemplateWithSource | undefined> {
  const templates = await getAllTemplates();
  return templates.find((t) => t.id === id);
}

/**
 * Create a new user template.
 */
export async function createTemplate(
  template: CreateTemplateInput
): Promise<TemplateWithSource> {
  const result = await apiCreateTemplate(template);
  invalidateTemplatesCache();
  return result;
}

/**
 * Update an existing template.
 */
export async function updateTemplate(
  id: string,
  updates: UpdateTemplateInput
): Promise<TemplateWithSource> {
  const result = await apiUpdateTemplate(id, updates);
  invalidateTemplatesCache();
  return result;
}

/**
 * Update the actual default template (not a user override).
 */
export async function updateDefaultTemplate(
  id: string,
  updates: UpdateTemplateInput
): Promise<TemplateWithSource> {
  const result = await apiUpdateDefaultTemplate(id, updates);
  invalidateTemplatesCache();
  return result;
}

/**
 * Delete a user template or user override.
 */
export async function deleteTemplate(id: string): Promise<boolean> {
  try {
    await apiDeleteTemplate(id);
    invalidateTemplatesCache();
    return true;
  } catch {
    return false;
  }
}

/**
 * Reset a modified default template to its original state.
 */
export async function resetTemplate(id: string): Promise<TemplateWithSource | null> {
  try {
    const result = await apiResetTemplate(id);
    invalidateTemplatesCache();
    return result;
  } catch {
    return null;
  }
}

interface SaveOptions {
  applyToDefault?: boolean;
}

/**
 * Batch update multiple templates.
 */
export async function updateTemplates(
  updates: Array<{ id: string; data: UpdateTemplateInput; options?: SaveOptions }>
): Promise<TemplateWithSource[]> {
  const results: TemplateWithSource[] = [];

  for (const { id, data, options } of updates) {
    try {
      const result = options?.applyToDefault
        ? await apiUpdateDefaultTemplate(id, data)
        : await apiUpdateTemplate(id, data);
      results.push(result);
    } catch (error) {
      console.error(`Failed to update template ${id}:`, error);
      throw error;
    }
  }

  invalidateTemplatesCache();
  return results;
}

/**
 * Legacy export for compatibility - returns templates synchronously.
 * @deprecated Use getAllTemplates() instead
 */
export const TEMPLATES: Template[] = [];

/**
 * Get unique mode values at a specific level from cached templates.
 */
export function getTemplateModesAtLevel(level: number, parentPath: string[]): string[] {
  return getModesAtLevelImpl(level, parentPath, templatesCache?.templates ?? null);
}
