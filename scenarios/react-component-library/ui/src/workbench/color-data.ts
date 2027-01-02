import colorData from "./color-data.json";

type ColorDataId = keyof typeof colorData.values;

/** Read exact runtime and test colors from the workbench's JSON owner. */
export const workbenchColor = <K extends ColorDataId>(id: K): (typeof colorData.values)[K] =>
  colorData.values[id];
