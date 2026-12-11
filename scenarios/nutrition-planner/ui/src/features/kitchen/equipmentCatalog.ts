import { strings } from "../../consts/strings";

/** One catalog keeps setup, Kitchen, and recipe requirements on the same IDs. */
export const equipmentCatalog = {
  appliances: [
    { id: "stove", label: strings.kitchen.cooktop },
    { id: "oven", label: strings.kitchen.oven },
    { id: "microwave", label: strings.kitchen.microwave },
    { id: "air_fryer", label: strings.kitchen.airFryer },
    { id: "rice_cooker", label: strings.kitchen.riceCooker },
    { id: "pressure_cooker", label: strings.kitchen.pressureCooker },
    { id: "slow_cooker", label: strings.kitchen.slowCooker },
    { id: "blender", label: strings.kitchen.blender },
    { id: "kettle", label: strings.kitchen.kettle },
    { id: "food_processor", label: strings.kitchen.foodProcessor },
    { id: "immersion_blender", label: strings.kitchen.immersionBlender },
    { id: "refrigerator", label: strings.kitchen.refrigerator },
    { id: "freezer", label: strings.kitchen.freezerAccess },
  ],
  cookware: [
    { id: "frying_pan", label: strings.kitchen.fryingPan },
    { id: "saucepan", label: strings.kitchen.saucepan },
    { id: "stockpot", label: strings.kitchen.stockpot },
    { id: "baking_sheet", label: strings.kitchen.bakingSheet },
    { id: "casserole_dish", label: strings.kitchen.casseroleDish },
    { id: "steamer_basket", label: strings.kitchen.steamerBasket },
  ],
  tools: [
    { id: "chef_knife", label: strings.kitchen.chefsKnife },
    { id: "cutting_board", label: strings.kitchen.cuttingBoard },
    { id: "mixing_bowl", label: strings.kitchen.mixingBowl },
    { id: "spatula", label: strings.kitchen.spatula },
    { id: "kitchen_scale", label: strings.kitchen.kitchenScale },
    { id: "basic_utensils", label: strings.kitchen.basicUtensils },
  ],
} as const;

export type EquipmentCategory = keyof typeof equipmentCatalog;
export type EquipmentChoice = (typeof equipmentCatalog)[EquipmentCategory][number];

const legacyEquipmentIds: Record<string, string> = {
  stock_pot: "stockpot",
  sheet_pan: "baking_sheet",
};

export function canonicalEquipmentId(id: string) {
  return legacyEquipmentIds[id] ?? id;
}

export function canonicalEquipmentIds(ids: readonly string[]) {
  return [...new Set(ids.map(canonicalEquipmentId))];
}
