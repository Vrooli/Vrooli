import { expect, it } from "vitest";
import { dctII } from "./mfcc";
import { MEL_FILTER_COUNT, NUM_MFCC_COEFFICIENTS } from "./types";

it.each([
  [MEL_FILTER_COUNT, NUM_MFCC_COEFFICIENTS],
  [MEL_FILTER_COUNT, NUM_MFCC_COEFFICIENTS + 2],
  [19, 4],
])("preserves DCT-II coefficient values for %i bands and %i coefficients", (bandCount, coefficientCount) => {
  const bands = Float64Array.from({ length: bandCount }, (_, i) => (i * 13 % 29) / 7 - 9);
  const expected = Float64Array.from({ length: coefficientCount }, (_, coefficient) => {
    const unscaled = bands.reduce((sum, energy, bin) =>
      sum + energy * Math.cos((Math.PI * coefficient * (2 * bin + 1)) / (2 * bandCount)), 0);
    return unscaled * Math.sqrt(2 / bandCount);
  });
  expect(dctII(bands, coefficientCount)).toEqual(expected);
});
