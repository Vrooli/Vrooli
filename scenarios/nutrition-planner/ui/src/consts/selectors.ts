import { librarySelectors } from "./selectors.library";
export { librarySelectors };
/** Application selector definitions. Shared behavior lives in @vrooli/ui-selectors.
 * Run selector:manifest after editing these maps; UI builds regenerate the manifest.
 */

import { createSelectorRegistry, defineDynamicSelector, type LiteralSelectorTree, type DynamicSelectorTree } from "@vrooli/ui-selectors";
export { createSelectorRegistry, defineDynamicSelector } from "@vrooli/ui-selectors";

const literalSelectors = {
  app: {
    title: "app-title",
  },
  health: {
    card: "health-card",
    loading: "health-loading",
    error: "health-error",
    statusValue: "health-status-value",
    serviceValue: "health-service-value",
    timestampValue: "health-timestamp-value",
    refreshButton: "health-refresh-button",
    refreshCount: "health-refresh-count",
  },
  notifications: {
    summary: "notifications-summary",
  },
  layout: {
    // The library AppShell derives every part id from the root id it is given.
    shell: "layout-shell",
    navigation: "layout-shell-navigation",
    tabs: "layout-shell-tabs",
    main: "layout-shell-main",
    brand: "layout-shell-brand",
    skip: "layout-shell-skip",
    quickCapture: "layout-quick-capture",
  },
  settingsPage: {
    themeSelect: "page-settings-theme",
    localeSelect: "page-settings-locale",
  },
  pages: {
    settings: "page-settings",
    today: "page-today",
    week: "page-week",
    groceries: "page-groceries",
    recipe: "page-recipe",
    cook: "page-cook",
    transfer: "page-transfer",
  },
  recipeActions: {
    startCooking: "recipe-start-cooking",
  },
  cookActions: {
    exit: "cook-exit-session",
    finish: "cook-finish-session",
    actualYield: "cook-actual-yield",
    saveYield: "cook-save-yield",
    recordBatch: "cook-record-batch",
    batchReceipt: "cook-batch-receipt",
    resume: "cook-resume-session",
  },
  routineCapture: {
    source: "routine-source",
    review: "routine-review",
    reviewRegion: "routine-review-region",
    sourcePreserved: "routine-source-preserved",
    save: "routine-save",
    quantityQuestion: "routine-question-quantity",
    supplementQuestion: "routine-question-supplement",
    supplementDoseUnknown: "routine-supplement-dose-unknown",
    saved: "routine-saved",
    savedDraft: "routine-saved-draft",
  },
  recipeEvidence: {
    notesTab: "recipe-notes-tab",
    originalText: "recipe-original-text",
  },
  weekActions: {
    tools: "week-plan-tools",
    preparedShortfall: "prepared-shortfall",
    preparedRepairButton: "prepared-repair-review",
    preparedRepairChoiceUnresolved: "prepared-repair-choice-unresolved",
    preparedRepairPreview: "prepared-repair-preview",
    preparedRepairDialog: "prepared-repair-dialog",
    preparedRepairError: "prepared-repair-error",
    reviewGroceries: "week-review-groceries",
    replan: "week-replan",
    save: "week-save",
    review: "week-review",
    applied: "week-applied",
  },
  groceriesActions: {
    reviewMode: "groceries-mode-review",
    shopMode: "groceries-mode-shop",
    startShopping: "groceries-start-shopping",
    previewPurchase: "groceries-preview-purchase",
    confirmPurchase: "groceries-confirm-purchase",
    tripConfirmed: "groceries-trip-confirmed",
    purchaseReceipt: "groceries-purchase-receipt",
    pickupQuantity: "groceries-pickup-quantity",
    savePickup: "groceries-save-pickup",
  },
  weekNutrition: {
    summary: "week-nutrition-summary",
  },
  today: {
    fuelCard: "today-fuel-card",
  },
  transfer: {
    importInput: "data-transfer-import-input",
  },
  errorBoundary: {
    root: "error-boundary-root",
    retryButton: "error-boundary-retry",
  },
  mealTiming: {
    blockStatus: "meal-timing-block-status",
    connection: "meal-timing-planner-connection",
    retry: "meal-timing-planner-retry",
    settings: "settings-notifications",
  },
} satisfies LiteralSelectorTree;

const dynamicSelectorDefinitions = {
  layout: {
    navLink: defineDynamicSelector({
      description: "Primary navigation link by canonical nav key; the phone tab derives `-tab` from the same id",
      testIdPattern: "layout-nav-${key}",
      params: {
        key: {
          type: "enum",
          values: [
            "settings",
            "today",
            "week",
            "groceries",
            "meals",
            "kitchen",
            "nutrition",
          ] as const,
        },
      },
    }),
    navTab: defineDynamicSelector({
      description: "Phone tab-bar item by canonical nav key",
      testIdPattern: "layout-nav-${key}-tab",
      params: {
        key: {
          type: "enum",
          values: [
            "settings",
            "today",
            "week",
            "groceries",
            "meals",
            "kitchen",
            "nutrition",
          ] as const,
        },
      },
    }),
  },
  weekMeal: {
    disclosure: defineDynamicSelector({
      description: "Expand a planned meal card by recipe id",
      testIdPattern: "week-meal-disclosure-${recipe}",
      params: { recipe: { type: "string" } },
    }),
    openRecipe: defineDynamicSelector({
      description: "Open a planned recipe by recipe id",
      testIdPattern: "week-meal-recipe-${recipe}",
      params: { recipe: { type: "string" } },
    }),
  },
  groceriesActions: {
    pickupAmountFor: defineDynamicSelector({
      description: "Open the measured pickup editor for a specific shopping ingredient line",
      testIdPattern: "groceries-pickup-amount-${key}",
      params: { key: { type: "string" } },
    }),
    pickupQuantityFor: defineDynamicSelector({
      description: "Enter the measured pickup amount for a specific shopping ingredient line",
      testIdPattern: "groceries-pickup-quantity-${key}",
      params: { key: { type: "string" } },
    }),
    savePickupFor: defineDynamicSelector({
      description: "Save the measured pickup amount for a specific shopping ingredient line",
      testIdPattern: "groceries-save-pickup-${key}",
      params: { key: { type: "string" } },
    }),
  },
} satisfies DynamicSelectorTree;

const registry = createSelectorRegistry(literalSelectors, dynamicSelectorDefinitions, librarySelectors);

export const selectors = registry.selectors;
export type Selectors = typeof selectors;
export const selectorsManifest = registry.manifest;
