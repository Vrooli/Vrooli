import type { CSSProperties } from "react";
import materialData from "./workbench-materials.json";

type MaterialId = keyof typeof materialData.materials;
type MaterialStyle = CSSProperties & {
  [K in MaterialId as `--wb-${K}`]: (typeof materialData.materials)[K];
};

/** Exact device, illustration and effect values shared by workbench CSS. */
export const workbenchMaterialStyle = Object.fromEntries(
  Object.entries(materialData.materials).map(([id, value]) => [`--wb-${id}`, value]),
) as MaterialStyle;
