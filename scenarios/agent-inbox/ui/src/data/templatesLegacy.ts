/**
 * Legacy localStorage migration and template utility functions.
 *
 * Extracted from templates.ts to keep the main file focused on
 * API-backed CRUD operations.
 */

import type { Template } from "@/lib/types/templates";
import { importTemplates as apiImportTemplates } from "@/lib/api";

// Legacy localStorage keys (for migration)
const USER_TEMPLATES_KEY = "agent-inbox:user-templates";
const HIDDEN_BUILTINS_KEY = "agent-inbox:hidden-builtins";

/**
 * Check if there's legacy localStorage data that needs migration.
 */
export function hasLegacyData(): boolean {
  try {
    const userTemplates = localStorage.getItem(USER_TEMPLATES_KEY);
    const hiddenBuiltins = localStorage.getItem(HIDDEN_BUILTINS_KEY);
    return !!(userTemplates || hiddenBuiltins);
  } catch {
    return false;
  }
}

/**
 * Get legacy user templates from localStorage for migration.
 */
export function getLegacyUserTemplates(): Template[] {
  try {
    const stored = localStorage.getItem(USER_TEMPLATES_KEY);
    if (!stored) return [];
    const parsed: unknown = JSON.parse(stored);
    if (!Array.isArray(parsed)) return [];
    return parsed as Template[];
  } catch {
    return [];
  }
}

/**
 * Clear legacy localStorage data after migration.
 */
export function clearLegacyData(): void {
  try {
    localStorage.removeItem(USER_TEMPLATES_KEY);
    localStorage.removeItem(HIDDEN_BUILTINS_KEY);
  } catch {
    // Silently fail if localStorage unavailable
  }
}

/**
 * Migrate legacy localStorage templates to the backend.
 * Returns the number of templates successfully imported.
 */
export async function migrateLegacyTemplates(): Promise<number> {
  if (!hasLegacyData()) {
    return 0;
  }

  const legacyTemplates = getLegacyUserTemplates();
  if (legacyTemplates.length === 0) {
    clearLegacyData();
    return 0;
  }

  try {
    const result = await apiImportTemplates(legacyTemplates);
    clearLegacyData();
    return result.imported;
  } catch (error) {
    console.error("Failed to migrate legacy templates:", error);
    return 0;
  }
}

/**
 * Fill template content with variable values.
 * Replaces {{variable_name}} placeholders with actual values.
 */
export function fillTemplateContent(
  template: Template,
  values: Record<string, string>
): string {
  let content = template.content;

  for (const variable of template.variables) {
    const value = values[variable.name] || "";
    const placeholder = `{{${variable.name}}}`;
    content = content.replace(new RegExp(placeholder, "g"), value);
  }

  // Clean up empty lines from unfilled optional variables
  content = content.replace(/\n\n\n+/g, "\n\n").trim();

  return content;
}

/**
 * Check if all required variables have values.
 */
export function validateTemplateVariables(
  template: Template,
  values: Record<string, string>
): { valid: boolean; missingFields: string[] } {
  const missingFields: string[] = [];

  for (const variable of template.variables) {
    if (variable.required && !values[variable.name]?.trim()) {
      missingFields.push(variable.label);
    }
  }

  return {
    valid: missingFields.length === 0,
    missingFields,
  };
}

/**
 * Get unique mode values at a specific level from cached templates.
 * Used for building dynamic suggestions in the CategoryPathEditor.
 *
 * @param level - The depth level (0-indexed)
 * @param parentPath - The path of parent modes that must match (e.g., ["Research"] for level 1)
 * @returns Sorted array of unique mode values at that level
 */
export function getTemplateModesAtLevel(
  level: number,
  parentPath: string[],
  templates: Array<{ modes?: string[] }> | null,
): string[] {
  if (!templates) {
    return [];
  }

  const modesAtLevel = new Set<string>();

  for (const template of templates) {
    if (!template.modes || template.modes.length <= level) {
      continue;
    }

    // Check that all parent levels match
    let matches = true;
    for (let i = 0; i < parentPath.length; i++) {
      if (template.modes[i] !== parentPath[i]) {
        matches = false;
        break;
      }
    }

    if (matches && template.modes[level]) {
      modesAtLevel.add(template.modes[level]);
    }
  }

  return Array.from(modesAtLevel).sort();
}
